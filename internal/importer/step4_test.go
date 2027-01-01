package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"pizza-son/internal/services"
	"pizza-son/internal/storage"
	"strings"
	"testing"
	"time"
)

func TestImportStreamsWithHistoryAndBaseline(t *testing.T) {
	dataDir := t.TempDir()
	start1 := time.Date(2026, 10, 25, 18, 0, 0, 0, time.UTC)
	end1 := start1.Add(time.Hour)
	activeStart := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	activeLast := activeStart.Add(30 * time.Minute)
	legacy := legacyStreamStatsData{
		Channels: map[string]*legacyStreamChannelStats{
			"alpha": {Seconds: 7200}, // 3600 baseline + 3600 history
			"beta":  {Seconds: 1000}, // baseline only
		},
		Active: map[string]*legacyStreamSession{
			"alpha": {StartedAt: activeStart, LastSeen: activeLast},
		},
		Streams: []legacyStreamRecord{
			{Channel: "alpha", StartedAt: start1, EndedAt: end1, Seconds: int64(end1.Sub(start1).Seconds())},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, dataDir, "streams/stats.json", string(raw))

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].Status != "ok" {
		t.Fatalf("summary = %+v", summary)
	}

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewStreamStatsService(db)
	svc := services.StreamStatsInstance
	snap := svc.Snapshot()
	// alpha completed 7200 + active 1800; beta completed 1000
	if snap.TotalSeconds != 7200+1800+1000 {
		t.Errorf("total seconds = %d, want %d", snap.TotalSeconds, 7200+1800+1000)
	}
	if snap.ChannelSeconds["alpha"] != 7200+1800 || snap.ChannelSeconds["beta"] != 1000 {
		t.Errorf("channel seconds = %+v", snap.ChannelSeconds)
	}
	history := svc.History()
	if len(history) != 1 || history[0].Channel != "alpha" || history[0].Seconds != 3600 {
		t.Errorf("history = %+v", history)
	}
}

func TestImportStreamsNegativeDifferenceIsReported(t *testing.T) {
	dataDir := t.TempDir()
	start := time.Date(2026, 10, 25, 18, 0, 0, 0, time.UTC)
	legacy := legacyStreamStatsData{
		Channels: map[string]*legacyStreamChannelStats{"alpha": {Seconds: 10}},
		Streams: []legacyStreamRecord{
			{Channel: "alpha", StartedAt: start, EndedAt: start.Add(time.Hour), Seconds: 3600},
		},
	}
	raw, _ := json.Marshal(legacy)
	writeFixtureFile(t, dataDir, "streams/stats.json", string(raw))
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("negative stream difference should be a warning, got %v", err)
	}
	if len(summary.Files) != 1 || len(summary.Files[0].Warnings) == 0 {
		t.Fatalf("summary missing warnings: %+v", summary)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if !strings.Contains(out.String(), "negative difference") || !strings.Contains(out.String(), "using stream history") {
		t.Errorf("summary = %q, want negative difference warning", out.String())
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewStreamStatsService(db)
	if got := services.StreamStatsInstance.Snapshot().TotalSeconds; got != 3600 {
		t.Errorf("total = %d, want 3600 (history wins)", got)
	}
}

func TestImportActivityEventsStatsBaselinesAndVersionReset(t *testing.T) {
	dataDir := t.TempDir()
	base := time.Date(2026, 10, 25, 12, 0, 0, 0, time.Local)
	day := "2026-10-25"
	hour := "2026-10-25 12:00"
	legacy := legacyActivityData{
		Version: 0, // listener stats must be reset like old ActivityService load
		Channels: map[string]*legacyChannelActivity{
			"chan": {
				Platform: "twitch",
				Messages: legacyActivityMetric{
					Total:  3,
					Daily:  map[string]int{day: 3},
					Hourly: map[string]int{hour: 3},
				},
				Commands: legacyActivityMetric{
					Total:  2,
					Daily:  map[string]int{day: 2},
					Hourly: map[string]int{hour: 2},
				},
				Listeners: legacyActivityMetric{
					Total:  27,
					Daily:  map[string]int{day: 27},
					Hourly: map[string]int{hour: 27},
				},
				CommandUsage:  map[string]int{"bertcheck": 3},
				ListenerUsage: map[string]int{"noop": 27},
				Users: map[string]*legacyActivityUser{
					"alice": {
						Messages:            3,
						Commands:            2,
						ListenerActivations: 27,
						FirstSeen:           base.Add(-time.Hour),
						LastSeen:            base.Add(time.Hour),
					},
				},
			},
		},
	}
	rawStats, _ := json.Marshal(legacy)
	writeFixtureFile(t, dataDir, "activity/stats.json", string(rawStats))

	event1 := legacyActivityEvent{
		Kind: "message", Timestamp: base, Channel: "Chan", Platform: "twitch",
		UserID: "1", Username: "Alice",
	}
	event2 := legacyActivityEvent{
		Kind: "command", Timestamp: base, Channel: "chan", Platform: "twitch",
		UserID: strings.Repeat("x", 200000), Username: "alice", Target: "BertCheck",
	}
	line1, _ := json.Marshal(event1)
	line2, _ := json.Marshal(event2)
	writeFixtureFile(t, dataDir, "activity/events/events-2026-10-25.jsonl", string(line1)+"\n"+string(line2)+"\n")

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 2 {
		t.Fatalf("files = %d, want 2: %+v", len(summary.Files), summary.Files)
	}

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewActivityService(db)
	svc := services.ActivityServiceInstance
	ch, ok := svc.ChannelStats("chan")
	if !ok {
		t.Fatal("channel stats missing")
	}
	if ch.Messages.Total != 3 || ch.Messages.Daily[day] != 3 || ch.Messages.Hourly[hour] != 3 {
		t.Errorf("messages = %+v", ch.Messages)
	}
	if ch.Commands.Total != 2 || ch.CommandUsage["bertcheck"] != 3 {
		t.Errorf("commands = %+v usage=%+v", ch.Commands, ch.CommandUsage)
	}
	if ch.Listeners.Total != 0 || len(ch.ListenerUsage) != 0 {
		t.Errorf("listener stats should be reset: %+v usage=%v", ch.Listeners, ch.ListenerUsage)
	}
	alice := ch.Users["alice"]
	if alice == nil {
		t.Fatal("alice missing")
	}
	if alice.Messages != 3 || alice.Commands != 2 || alice.ListenerActivations != 0 {
		t.Errorf("alice counts = %+v", alice)
	}
	if !alice.FirstSeen.Equal(base.Add(-time.Hour)) || !alice.LastSeen.Equal(base.Add(time.Hour)) {
		t.Errorf("alice seen = %s .. %s", alice.FirstSeen, alice.LastSeen)
	}
	events, err := db.ListActivityEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Kind != "command" || events[1].Target != "BertCheck" {
		t.Errorf("events count/kind/target = %d", len(events))
	}
}

func TestImportActivityMalformedLineReportsLineAndSkip(t *testing.T) {
	dataDir := t.TempDir()
	content := "{\"kind\":\"message\",\"timestamp\":\"2026-10-25T12:00:00Z\",\"channel\":\"chan\",\"platform\":\"twitch\",\"username\":\"alice\"}\n{not json}\n"
	writeFixtureFile(t, dataDir, "activity/events/events-2026-10-25.jsonl", content)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	_, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err == nil {
		t.Fatal("expected malformed JSONL error")
	}
	if !strings.Contains(err.Error(), "events-2026-10-25.jsonl:2:") {
		t.Errorf("error = %q, want file and line 2", err)
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Error("target database should not exist after failure")
	}

	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath, SkipBadLines: true})
	if err != nil {
		t.Fatalf("skip bad line: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].RecordsRead != 1 || summary.Files[0].RecordsSkipped != 1 {
		t.Errorf("summary = %+v", summary.Files)
	}
	if !strings.Contains(summary.Files[0].Message, "events-2026-10-25.jsonl:2:") {
		t.Errorf("skipped message = %q, want file:line", summary.Files[0].Message)
	}
}

func TestImportActivityDSTFallBack(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}
	oldLocal := time.Local
	time.Local = loc
	defer func() { time.Local = oldLocal }()

	t1 := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC) // 02:30 CEST
	t2 := time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC) // 02:30 CET, same local hour
	day := "2026-10-25"
	hour := "2026-10-25 02:00"
	dataDir := t.TempDir()
	legacy := legacyActivityData{
		Version: 1,
		Channels: map[string]*legacyChannelActivity{
			"chan": {
				Platform: "twitch",
				Messages: legacyActivityMetric{
					Total:  2,
					Daily:  map[string]int{day: 2},
					Hourly: map[string]int{hour: 2},
				},
				Users: map[string]*legacyActivityUser{
					"alice": {Messages: 2, FirstSeen: t1, LastSeen: t2},
				},
			},
		},
	}
	rawStats, _ := json.Marshal(legacy)
	writeFixtureFile(t, dataDir, "activity/stats.json", string(rawStats))
	l1, _ := json.Marshal(legacyActivityEvent{Kind: "message", Timestamp: t1, Channel: "chan", Platform: "twitch", Username: "alice"})
	l2, _ := json.Marshal(legacyActivityEvent{Kind: "message", Timestamp: t2, Channel: "chan", Platform: "twitch", Username: "alice"})
	writeFixtureFile(t, dataDir, "activity/events/events-2026-10-25.jsonl", string(l1)+"\n"+string(l2)+"\n")

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err != nil {
		t.Fatalf("DST activity import: %v", err)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewActivityService(db)
	ch, ok := services.ActivityServiceInstance.ChannelStats("chan")
	if !ok {
		t.Fatal("channel missing")
	}
	if ch.Messages.Hourly[hour] != 2 || ch.Messages.Daily[day] != 2 {
		t.Errorf("DST activity timeline = %+v / %+v", ch.Messages.Hourly, ch.Messages.Daily)
	}
}

func TestImportActivityMixedLegacyAndUTCWallClock(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = oldLocal }()

	east2 := time.FixedZone("EET", 2*60*60)
	first := time.Date(2026, 10, 31, 1, 30, 0, 0, east2) // 2026-10-30 23:30 UTC
	second := time.Date(2026, 10, 31, 1, 45, 0, 0, east2)
	later := time.Date(2026, 12, 6, 16, 40, 0, 0, time.UTC)
	dataDir := t.TempDir()
	legacy := legacyActivityData{
		Version: 1,
		Channels: map[string]*legacyChannelActivity{
			"chan": {
				Platform: "twitch",
				Messages: legacyActivityMetric{
					Total: 4,
					Hourly: map[string]int{
						"2026-10-31 01:00": 3,
						"2026-12-06 16:00": 1,
					},
					Daily: map[string]int{
						"2026-10-31": 3,
						"2026-12-06": 1,
					},
				},
				Users: map[string]*legacyActivityUser{
					"alice": {Messages: 4, FirstSeen: first, LastSeen: later},
				},
			},
		},
	}
	rawStats, _ := json.Marshal(legacy)
	writeFixtureFile(t, dataDir, "activity/stats.json", string(rawStats))
	var lines []string
	for _, ts := range []time.Time{first, second, later} {
		line, _ := json.Marshal(legacyActivityEvent{
			Kind: "message", Timestamp: ts, Channel: "chan", Platform: "twitch", Username: "alice",
		})
		lines = append(lines, string(line))
	}
	writeFixtureFile(t, dataDir, "activity/events/events-2026-10-31.jsonl", strings.Join(lines, "\n")+"\n")

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 2 || summary.Files[0].Status != "ok" || len(summary.Files[0].Warnings) != 0 {
		t.Fatalf("summary = %+v", summary.Files)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewActivityService(db)
	ch, ok := services.ActivityServiceInstance.ChannelStats("chan")
	if !ok {
		t.Fatal("channel missing")
	}
	if ch.Messages.Hourly["2026-10-30 23:00"] != 3 || ch.Messages.Hourly["2026-12-06 16:00"] != 1 || len(ch.Messages.Hourly) != 2 {
		t.Errorf("hourly = %v", ch.Messages.Hourly)
	}
	if ch.Messages.Daily["2026-10-30"] != 3 || ch.Messages.Daily["2026-12-06"] != 1 || len(ch.Messages.Daily) != 2 {
		t.Errorf("daily = %v", ch.Messages.Daily)
	}
}

func TestImportActivityNegativeDifferenceIsReported(t *testing.T) {
	dataDir := t.TempDir()
	base := time.Date(2026, 10, 25, 12, 0, 0, 0, time.Local)
	legacy := legacyActivityData{
		Version: 1,
		Channels: map[string]*legacyChannelActivity{
			"chan": {
				Platform: "twitch",
				Messages: legacyActivityMetric{Total: 0},
			},
		},
	}
	raw, _ := json.Marshal(legacy)
	writeFixtureFile(t, dataDir, "activity/stats.json", string(raw))
	ev := legacyActivityEvent{Kind: "message", Timestamp: base, Channel: "chan", Platform: "twitch", Username: "alice"}
	line, _ := json.Marshal(ev)
	writeFixtureFile(t, dataDir, "activity/events/events-2026-10-25.jsonl", fmt.Sprintf("%s\n", line))
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("negative activity difference should be a warning, got %v", err)
	}
	if len(summary.Files) != 2 || len(summary.Files[0].Warnings) == 0 {
		t.Fatalf("summary missing warnings: %+v", summary)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if !strings.Contains(out.String(), "negative difference") {
		t.Errorf("summary = %q, want negative warning", out.String())
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	services.NewActivityService(db)
	ch, ok := services.ActivityServiceInstance.ChannelStats("chan")
	if !ok || ch.Messages.Total != 1 {
		t.Errorf("activity stats = %+v, %v; want raw message total 1", ch, ok)
	}
}
