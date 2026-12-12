package fluxer

import (
	"encoding/json"
	"testing"

	"pizza-son/internal/bot"
	"pizza-son/internal/config"
	"pizza-son/internal/models"

	fluxerlib "github.com/invaliduser231/fluxer-go"
	"github.com/invaliduser231/fluxer-go/state"
)

const testGuildEvent = `{
	"id": "111",
	"properties": {
		"id": "111",
		"name": "Test Guild",
		"owner_id": "owner"
	},
	"roles": [
		{"id": "mod-role", "name": "Moderator", "position": 1, "permissions": "8192"}
	],
	"channels": [
		{"id": "222", "type": 0, "name": "general", "guild_id": "111", "position": 0}
	],
	"members": [
		{"user": {"id": "owner", "username": "owner"}, "roles": []},
		{"user": {"id": "mod", "username": "ModUser"}, "roles": ["mod-role"]}
	]
}`

func testCache(t *testing.T) *state.Cache {
	t.Helper()

	cache := state.New()
	cache.Handle("GUILD_CREATE", json.RawMessage(testGuildEvent))
	if _, ok := cache.Guild("111"); !ok {
		t.Fatal("guild was not cached")
	}
	return cache
}

func TestNewDefaultsAndValidation(t *testing.T) {
	registry := bot.NewRegistry("!")

	bot, err := New([]config.FluxerInstance{
		{Token: " Bot  secret ", Channels: []string{" 123 ", "", "456"}},
	}, registry)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if len(bot.configs) != 1 {
		t.Fatalf("instances = %d, want 1", len(bot.configs))
	}
	if got := bot.configs[0].origin; got != "https://fluxer.app" {
		t.Errorf("origin = %q, want default instance", got)
	}
	if got := bot.configs[0].token; got != "secret" {
		t.Errorf("token = %q, want stripped token", got)
	}
	if len(bot.configs[0].channels) != 2 {
		t.Errorf("channels = %v, want 2 entries", bot.configs[0].channels)
	}

	if _, err := New([]config.FluxerInstance{{Channels: []string{"1"}}}, registry); err == nil {
		t.Error("New() without a token should fail")
	}
	if _, err := New([]config.FluxerInstance{
		{Origin: "example.com", Token: "a"},
		{Origin: "https://example.com", Token: "b"},
	}, registry); err == nil {
		t.Error("New() with a duplicate instance should fail")
	}
	if _, err := New([]config.FluxerInstance{{Origin: "https://example.com/path", Token: "a"}}, registry); err == nil {
		t.Error("New() with an instance path should fail")
	}
}

func TestMessageToMessage(t *testing.T) {
	cache := testCache(t)

	mod := &fluxerlib.MessageCreate{Message: fluxerlib.Message{
		ID:        "333",
		ChannelID: "222",
		GuildID:   "111",
		Content:   "!ping",
		Author:    fluxerlib.User{ID: "mod", Username: "ModUser"},
		Member:    &fluxerlib.Member{Roles: []string{"mod-role"}},
	}}

	msg := messageToMessage(cache, mod)
	if msg.Platform != models.PlatformFluxer {
		t.Errorf("platform = %q, want fluxer", msg.Platform)
	}
	if msg.User.Name != "moduser" {
		t.Errorf("name = %q, want lowercase username", msg.User.Name)
	}
	if !msg.User.IsMod {
		t.Error("IsMod = false, want true for a member with MANAGE_MESSAGES")
	}
	if msg.User.IsBroadcaster {
		t.Error("IsBroadcaster = true, want false for a regular member")
	}

	owner := &fluxerlib.MessageCreate{Message: fluxerlib.Message{
		ID:        "334",
		ChannelID: "222",
		GuildID:   "111",
		Content:   "hello",
		Author:    fluxerlib.User{ID: "owner", Username: "Owner"},
		Member:    &fluxerlib.Member{},
	}}
	msg = messageToMessage(cache, owner)
	if !msg.User.IsBroadcaster {
		t.Error("IsBroadcaster = false, want true for the guild owner")
	}

	nick := "Guild Nick"
	withNick := &fluxerlib.MessageCreate{Message: fluxerlib.Message{
		ID:        "335",
		ChannelID: "222",
		GuildID:   "111",
		Author:    fluxerlib.User{ID: "mod", Username: "ModUser"},
		Member:    &fluxerlib.Member{Nick: &nick},
	}}
	if got := messageToMessage(cache, withNick).User.DisplayName; got != nick {
		t.Errorf("display name = %q, want guild nick %q", got, nick)
	}
}

func TestMessageToMessageReply(t *testing.T) {
	cache := testCache(t)

	parent := &fluxerlib.Message{
		ID:        "300",
		ChannelID: "222",
		Content:   "original",
		Author:    fluxerlib.User{ID: "owner", Username: "Owner"},
	}
	m := &fluxerlib.MessageCreate{Message: fluxerlib.Message{
		ID:                "333",
		ChannelID:         "222",
		GuildID:           "111",
		Content:           "reply",
		Author:            fluxerlib.User{ID: "mod", Username: "ModUser"},
		ReferencedMessage: parent,
	}}

	msg := messageToMessage(cache, m)
	if msg.Reply == nil {
		t.Fatal("Reply = nil, want referenced message")
	}
	if msg.Reply.ParentMsgID != "300" || msg.Reply.ParentMsgBody != "original" {
		t.Errorf("reply = %#v, want the referenced message", msg.Reply)
	}
	if msg.Reply.ParentDisplayName != "Owner" {
		t.Errorf("reply author = %q, want Owner", msg.Reply.ParentDisplayName)
	}
}
