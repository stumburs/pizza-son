package fluxer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"pizza-son/internal/bot"
	"pizza-son/internal/config"
	"pizza-son/internal/models"
	"strings"
	"sync"
	"time"

	fluxerlib "github.com/invaliduser231/fluxer-go"
	"github.com/invaliduser231/fluxer-go/state"
)

// retryDelay is how long to wait before trying to discover and connect an
// instance again after a fatal gateway or discovery error.
const retryDelay = 30 * time.Second

type instance struct {
	origin   string
	token    string
	channels map[string]struct{}
}

// Bot runs one gateway session per configured Fluxer instance. Fluxer can be
// self-hosted, so the bot does not hardcode the public API or gateway: each
// origin is discovered through /.well-known/fluxer and every instance keeps its
// own client, cache and channel allow-list.
type Bot struct {
	instances *fluxerlib.Instances
	registry  *bot.Registry
	configs   []instance

	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopOnce sync.Once
}

// Sender sends messages through the Fluxer REST client of one instance.
type Sender struct {
	client *fluxerlib.Client
}

func (s *Sender) Say(channel, message string) {
	go func() {
		if _, err := s.client.SendText(context.Background(), channel, message); err != nil {
			log.Printf("[Fluxer] Failed to send message to %s: %v", channel, err)
		}
	}()
}

func (s *Sender) Reply(channel, msgID, message string) {
	go func() {
		_, err := s.client.SendMessage(context.Background(), channel, fluxerlib.MessageSend{
			Content: message,
			MessageReference: &fluxerlib.MessageReference{
				MessageID: msgID,
				ChannelID: channel,
			},
		})
		if err != nil {
			log.Printf("[Fluxer] Failed to reply in %s: %v", channel, err)
		}
	}()
}

// New validates the configured instances and prepares a bot for them. An empty
// origin defaults to the public fluxer.app instance. It is fine to call New with
// no instances; Start then simply does nothing.
func New(instances []config.FluxerInstance, registry *bot.Registry) (*Bot, error) {
	b := &Bot{
		instances: fluxerlib.NewInstances(),
		registry:  registry,
		configs:   make([]instance, 0, len(instances)),
	}

	seen := make(map[string]struct{}, len(instances))
	for i, cfg := range instances {
		// NewClient strips a "Bot " prefix for REST, but the gateway session
		// does not, so normalize once here for both.
		token := strings.TrimPrefix(strings.TrimSpace(cfg.Token), "Bot ")
		token = strings.TrimSpace(token)
		if token == "" {
			return nil, fmt.Errorf("instance %d has no bot token", i+1)
		}

		rawOrigin := strings.TrimSpace(cfg.Origin)
		if rawOrigin == "" {
			rawOrigin = fluxerlib.DefaultInstance
		}
		origin, err := fluxerlib.NormalizeOrigin(rawOrigin)
		if err != nil {
			return nil, fmt.Errorf("instance %q: %w", rawOrigin, err)
		}
		if _, ok := seen[origin]; ok {
			return nil, fmt.Errorf("instance %q is configured more than once", origin)
		}
		seen[origin] = struct{}{}

		channels := make(map[string]struct{}, len(cfg.Channels))
		for _, channel := range cfg.Channels {
			if channel = strings.TrimSpace(channel); channel != "" {
				channels[channel] = struct{}{}
			}
		}

		b.configs = append(b.configs, instance{
			origin:   origin,
			token:    token,
			channels: channels,
		})
	}

	b.ctx, b.cancel = context.WithCancel(context.Background())
	return b, nil
}

// Start connects every configured instance in the background.
func (b *Bot) Start() {
	if len(b.configs) == 0 {
		log.Println("[Fluxer] No instances configured")
		return
	}

	for _, cfg := range b.configs {
		b.wg.Add(1)
		go func(cfg instance) {
			defer b.wg.Done()
			b.run(cfg)
		}(cfg)
	}
}

// Stop closes every gateway session and waits for the instance goroutines.
func (b *Bot) Stop() {
	b.stopOnce.Do(b.cancel)
	b.wg.Wait()
}

func (b *Bot) run(cfg instance) {
	for {
		err := b.runInstance(cfg)
		if b.ctx.Err() != nil {
			return
		}

		// A bad token will not fix itself, so stop this instance instead of
		// spamming the gateway. Other instances keep running.
		if errors.Is(err, fluxerlib.ErrInvalidToken) {
			log.Printf("[Fluxer] %s rejected the bot token, stopping this instance", cfg.origin)
			return
		}

		log.Printf("[Fluxer] %s: %v (retrying in %s)", cfg.origin, err, retryDelay)
		select {
		case <-b.ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

func (b *Bot) runInstance(cfg instance) error {
	inst, err := b.instances.Get(b.ctx, cfg.origin)
	if err != nil {
		return fmt.Errorf("discovery failed: %w", err)
	}

	client := inst.NewClient(cfg.token)
	// Only guilds, channels, roles and members are needed to resolve
	// moderator permissions. Skipping the rest keeps memory down on busy
	// instances.
	cache := state.New(state.WithoutFlags(
		state.FlagPresences |
			state.FlagVoiceStates |
			state.FlagEmojis |
			state.FlagStickers |
			state.FlagMessages,
	))
	session := inst.NewSession(cfg.token)
	session.Pacer = b.instances.Pacer(inst.Origin)
	session.Handler = func(event string, data json.RawMessage) {
		cache.Handle(event, data)

		switch event {
		case "READY":
			var ready fluxerlib.Ready
			if err := json.Unmarshal(data, &ready); err == nil {
				log.Printf("[Fluxer] %s connected as %s", inst.Origin, ready.User.Tag())
			} else {
				log.Printf("[Fluxer] %s connected", inst.Origin)
			}
		case "MESSAGE_CREATE":
			var m fluxerlib.MessageCreate
			if err := json.Unmarshal(data, &m); err != nil {
				log.Printf("[Fluxer] %s: failed to decode message: %v", inst.Origin, err)
				return
			}
			b.onMessage(client, cache, cfg, &m)
		}
	}

	log.Printf("[Fluxer] Connecting to %s (%d channel(s))", inst.Origin, len(cfg.channels))
	return session.Run(b.ctx)
}

func (b *Bot) onMessage(client *fluxerlib.Client, cache *state.Cache, cfg instance, m *fluxerlib.MessageCreate) {
	if m.Author.Bot || m.WebhookID != "" {
		return
	}
	if _, ok := cfg.channels[m.ChannelID]; !ok {
		return
	}

	msg := messageToMessage(cache, m)
	// Dispatch touches disk through the activity logger, and the gateway
	// handler runs on the heartbeat goroutine, so keep it off that goroutine.
	go b.registry.Dispatch(&Sender{client: client}, msg)
}

func messageToMessage(cache *state.Cache, m *fluxerlib.MessageCreate) models.Message {
	displayName := m.Author.DisplayName()
	if m.Member != nil {
		if name := m.Member.DisplayName(); name != "" {
			displayName = name
		}
	}

	isMod := false
	isBroadcaster := false
	if m.GuildID != "" {
		if guild, ok := cache.Guild(m.GuildID); ok && guild.OwnerID == m.Author.ID {
			isBroadcaster = true
		}
		if perms, ok := cache.Permissions(m.GuildID, m.ChannelID, m.Author.ID); ok {
			isMod = perms.Has(fluxerlib.PermManageMessages) || perms.Has(fluxerlib.PermAdministrator)
		}
	}

	msg := models.Message{
		ID:       m.ID,
		Channel:  m.ChannelID,
		Platform: models.PlatformFluxer,
		Text:     m.Content,
		// No first-message tracking on Fluxer, same as Discord.
		FirstMessage: false,
		User: models.MessageUser{
			ID:            m.Author.ID,
			Name:          strings.ToLower(m.Author.Username),
			DisplayName:   displayName,
			IsMod:         isMod,
			IsBroadcaster: isBroadcaster,
		},
	}

	if ref := m.ReferencedMessage; ref != nil {
		msg.Reply = &models.ParentMessage{
			ParentMsgID:       ref.ID,
			ParentMsgBody:     ref.Content,
			ParentDisplayName: ref.Author.DisplayName(),
		}
	} else if m.MessageReference != nil && m.MessageReference.MessageID != "" {
		msg.Reply = &models.ParentMessage{
			ParentMsgID: m.MessageReference.MessageID,
		}
	}

	return msg
}
