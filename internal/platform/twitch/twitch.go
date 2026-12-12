package twitch

import (
	"fmt"
	"log"
	"pizza-son/internal/bot"
	"pizza-son/internal/config"
	"pizza-son/internal/models"
	"pizza-son/internal/services"
	"strings"

	"github.com/gempir/go-twitch-irc/v4"
)

type Bot struct {
	client   *twitch.Client
	registry *bot.Registry
	channels []string
}

type Sender struct {
	bot *Bot
}

func (t *Sender) Say(channel, message string) {
	t.bot.client.Say(channel, trimToTwitchLimit(message))
}

func (t *Sender) Reply(channel, msgID, message string) {
	t.bot.client.Reply(channel, msgID, trimToTwitchLimit(message))
}

func New(channels []string, registry *bot.Registry) *Bot {
	return &Bot{
		registry: registry,
		channels: channels,
	}
}

func (b *Bot) Say(channel, message string) {
	b.client.Say(channel, trimToTwitchLimit(message))
}

func (b *Bot) Start() error {
	token := "oauth:" + services.TwitchServiceInstance.GetAccessToken()
	b.client = twitch.NewClient(config.Get().Twitch.User, token)
	b.setupHandlers()
	log.Println("[Twitch] Bot connecting to:", b.channels)
	return b.client.Connect()
}

func (b *Bot) Reconnect(newToken string) {
	log.Println("[Twitch] Token refreshed, disconnecting...")
	b.client.Disconnect()
	// Start() loop will reconnect automatically
}

func (b *Bot) setupHandlers() {
	b.client.OnPrivateMessage(func(message twitch.PrivateMessage) {
		msg := messageToMessage(message)
		b.registry.Dispatch(&Sender{bot: b}, msg)
	})

	b.client.OnUserNoticeMessage(func(message twitch.UserNoticeMessage) {
		if message.MsgID == "raid" {
			raiderUsername := message.MsgParams["msg-param-login"]
			if raiderUsername == "" {
				raiderUsername = message.User.Name // fallback
			}

			if raiderUsername != "" {
				b.Say(message.Channel, fmt.Sprintf("hibert %s and raiders", raiderUsername))
				// Auto raid shoutout (disabled for now to not take human jobs)
				// log.Printf("[Twitch] Channel #%s was raided by %s! Shouting out...", message.Channel, raiderUsername)
				// go services.TwitchServiceInstance.Shoutout(message.Channel, raiderUsername)
			}
		}
	})

	b.client.OnConnect(func() {
		log.Println("[Twitch] Connected")
		for _, ch := range b.channels {
			b.client.Join(ch)
		}
	})
}

func messageToMessage(m twitch.PrivateMessage) models.Message {
	msg := models.Message{
		ID:       m.ID,
		Channel:  m.Channel,
		Platform: models.PlatformTwitch,
		Text:     m.Message,
		User: models.MessageUser{
			ID:            m.User.ID,
			Name:          m.User.Name,
			DisplayName:   m.User.DisplayName,
			IsBroadcaster: m.User.IsBroadcaster,
			IsMod:         m.User.IsMod,
			IsSubscriber:  m.User.Badges["subscriber"] > 0,
			IsVIP:         m.User.IsVip,
		},
		FirstMessage: m.FirstMessage,
	}
	if m.Reply != nil {
		cleanBody := strings.ReplaceAll(m.Reply.ParentMsgBody, "\\s", " ")

		msg.Reply = &models.ParentMessage{
			ParentMsgID:       m.Reply.ParentMsgID,
			ParentMsgBody:     cleanBody,
			ParentDisplayName: m.Reply.ParentDisplayName,
		}
	}

	return msg
}

const (
	// maxMessageLength is Twitch's chat message limit. Twitch counts UTF-16
	// code units, so characters outside the BMP (most emoji) count as two.
	maxMessageLength = 500

	// truncationSuffix marks a message that was shortened to fit.
	truncationSuffix = "…"
)

// trimToTwitchLimit ensures an outgoing message fits Twitch's chat limit.
// Truncation happens between runes so multi-byte characters and surrogate
// pairs are never split.
func trimToTwitchLimit(message string) string {
	if messageUTF16Len(message) <= maxMessageLength {
		return message
	}

	budget := maxMessageLength - runeUTF16Len('…')
	var b strings.Builder
	b.Grow(len(message))

	units := 0
	for _, r := range message {
		n := runeUTF16Len(r)
		if units+n > budget {
			break
		}
		b.WriteRune(r)
		units += n
	}

	return strings.TrimRight(b.String(), " \t\r\n") + truncationSuffix
}

func messageUTF16Len(message string) int {
	units := 0
	for _, r := range message {
		units += runeUTF16Len(r)
	}
	return units
}

func runeUTF16Len(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}
