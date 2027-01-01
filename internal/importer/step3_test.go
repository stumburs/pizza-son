package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"pizza-son/internal/services"
	"pizza-son/internal/storage"
	"strings"
	"testing"
	"time"
)

func writeFixtureFile(t *testing.T, dataDir, rel, content string) {
	t.Helper()
	full := filepath.Join(dataDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImportStep3Fixtures(t *testing.T) {
	dataDir := t.TempDir()
	writeFixtureFile(t, dataDir, "quotes/alpha.json", `[
		{"text":"one","added_by":"alice","created_at":"2026-03-01"},
		{"text":"two","added_by":"bob","created_at":"2026-03-02"}
	]`)
	writeFixtureFile(t, dataDir, "quotes/beta.json", `[]`)
	writeFixtureFile(t, dataDir, "quotes/1543683538598232064.json", `[{"text":"discord","added_by":"x","created_at":"2026-03-01"}]`)
	writeFixtureFile(t, dataDir, "7tv/alpha.json", `[{"name":"wideVIBE","id":"emote1"},{"name":"catJAM","id":"emote2"}]`)
	writeFixtureFile(t, dataDir, "ada/alpha.json", `[{"input":"hi","response":"hello"},{"input":"bye","response":"cya"}]`)
	writeFixtureFile(t, dataDir, "ada/empty.json", `[]`)
	writeFixtureFile(t, dataDir, "channel_settings.json", `{
		"alpha": {
			"disabled_commands": {"quote": true, "fact": false},
			"disabled_listeners": {"url": true},
			"toggle_off_snapshot": {
				"disabled_commands": {"fact": true},
				"disabled_listeners": {}
			}
		},
		"beta": {"disabled_commands": {}, "disabled_listeners": {}}
	}`)
	webhook := "https://discord.com/api/webhooks/very-secret-token"
	notifications := legacyNotificationState{Records: map[string]legacyNotificationRecord{
		"alpha|" + webhook: {
			Channel:    "alpha",
			Webhook:    webhook,
			MessageID:  "msg-1",
			Message:    "{{channel}} live",
			StartedAt:  time.Date(2026, 3, 1, 12, 0, 0, 123, time.UTC),
			LastLiveAt: time.Date(2026, 3, 1, 13, 0, 0, 456, time.UTC),
			Info: legacyStreamInfo{
				GameName:     "Art",
				StreamTitle:  "Painting",
				ChannelName:  "alpha",
				ViewerCount:  42,
				ChannelTags:  []string{"tag1", "tag2"},
				ThumbnailURL: "https://example.test/thumb-{width}x{height}.jpg",
				StartedAt:    time.Date(2026, 3, 1, 11, 55, 0, 789, time.UTC),
			},
		},
	}}
	rawNotif, err := json.Marshal(notifications)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, dataDir, "notifications/state.json", string(rawNotif))

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if strings.Contains(out.String(), "very-secret-token") {
		t.Errorf("summary leaked notification webhook: %s", out.String())
	}
	if len(summary.Files) != 8 {
		t.Fatalf("files = %d, want 8: %+v", len(summary.Files), summary.Files)
	}

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Quotes + emotes through services.
	services.NewQuoteService(db)
	quotes := services.QuoteServiceInstance
	if got := quotes.Count("alpha"); got != 2 {
		t.Errorf("alpha quote count = %d, want 2", got)
	}
	if q, ok := quotes.Get("alpha", 2); !ok || q.Text != "two" {
		t.Errorf("get quote = %+v %v", q, ok)
	}
	if q, num, ok := quotes.RandomByUser("alpha", "@alice"); !ok || num != 1 || q.Text != "one" {
		t.Errorf("random by user = %+v %d %v", q, num, ok)
	}
	if n := quotes.Add("alpha", "three", "carol"); n != 3 {
		t.Errorf("Add returned %d, want 3", n)
	}
	if q, ok := quotes.Get("alpha", 3); !ok || q.Text != "three" {
		t.Errorf("added quote = %+v %v", q, ok)
	}
	if got := quotes.Count("beta"); got != 0 {
		t.Errorf("empty beta quote count = %d, want 0", got)
	}
	if _, ok := quotes.Get("1543683538598232064", 1); !ok {
		t.Error("discord channel quote should still be stored")
	}
	quoteChannels := quotes.AllQuoteChannels()
	if len(quoteChannels["alpha"]) != 3 || len(quoteChannels["beta"]) != 0 {
		t.Errorf("all quote channels = %+v", quoteChannels)
	}

	services.NewSevenTVService(db)
	svt := services.SevenTVServiceInstance
	if emotes := svt.GetEmotes("alpha"); len(emotes) != 2 || emotes[0].Name != "wideVIBE" || svt.GetEmoteID("alpha", "catJAM") != "emote2" {
		t.Errorf("emotes = %+v", emotes)
	}

	// Conversation pairs: service behavior is covered in services tests; verify
	// the empty-file marker was preserved in storage.
	emptyPairs, exists, err := db.LoadConversationPairs(context.Background(), "twitch", "empty")
	if err != nil || !exists || len(emptyPairs) != 0 {
		t.Errorf("empty conversation marker = %v %v %v", emptyPairs, exists, err)
	}
	missingPairs, exists, err := db.LoadConversationPairs(context.Background(), "twitch", "missing")
	if err != nil || exists || len(missingPairs) != 0 {
		t.Errorf("missing conversation marker = %v %v %v", missingPairs, exists, err)
	}

	// Channel settings: load, snapshot restore, persistence.
	services.NewChannelSettingsService(db)
	settings := services.ChannelSettingsInstance
	if settings.IsCommandEnabled("alpha", "quote") {
		t.Error("quote should be disabled")
	}
	if !settings.IsCommandEnabled("alpha", "fact") {
		t.Error("fact had false value in legacy map and should be enabled")
	}
	if settings.IsListenerEnabled("alpha", "url") {
		t.Error("url listener should be disabled")
	}
	if !settings.EnableAll("alpha") {
		t.Error("EnableAll should restore snapshot")
	}
	if !settings.IsCommandEnabled("alpha", "quote") || settings.IsCommandEnabled("alpha", "fact") || !settings.IsListenerEnabled("alpha", "url") {
		t.Error("snapshot restore did not restore snapshot state")
	}
	services.NewChannelSettingsService(db)
	reloaded := services.ChannelSettingsInstance
	if !reloaded.IsCommandEnabled("alpha", "quote") || reloaded.IsCommandEnabled("alpha", "fact") || !reloaded.IsListenerEnabled("alpha", "url") {
		t.Error("snapshot restore was not persisted")
	}
	if !reloaded.IsCommandEnabled("beta", "anything") {
		t.Error("empty settings channel should have everything enabled")
	}

	// Notifications round-trip exactly.
	rows, err := db.LoadNotifications(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("notifications = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Channel != "alpha" || row.Webhook != webhook || row.MessageID != "msg-1" ||
		row.InfoGameName != "Art" || row.InfoStreamTitle != "Painting" || row.InfoViewerCount != 42 ||
		row.InfoChannelTagsJSON != `["tag1","tag2"]` || row.StartedAtNs == nil ||
		*row.StartedAtNs != time.Date(2026, 3, 1, 12, 0, 0, 123, time.UTC).UnixNano() {
		t.Errorf("notification row = %+v", row)
	}
}

func TestImportStep3MalformedJSONSkipAndFail(t *testing.T) {
	dataDir := t.TempDir()
	writeFixtureFile(t, dataDir, "quotes/broken.json", "[\n  {\"text\": \"x\"\n]\n")
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err == nil {
		t.Fatal("expected malformed quotes error")
	} else if !strings.Contains(err.Error(), "broken.json:") {
		t.Errorf("error = %q, want file and line", err.Error())
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("target database should not exist after failure")
	}
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath, SkipBadLines: true})
	if err != nil {
		t.Fatalf("skip bad lines: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].Status != "skipped" {
		t.Errorf("summary = %+v", summary)
	}
}
