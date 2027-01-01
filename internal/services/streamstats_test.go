package services

import (
	"context"
	"path/filepath"
	"pizza-son/internal/storage"
	"testing"
	"time"
)

func newStreamTestDB(t *testing.T) (*storage.DB, *StreamStatsService) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "pizza-son.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, newStreamStatsService(db)
}

func TestStreamStatsTracksLiveAndOffline(t *testing.T) {
	now := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Hour)

	db, svc := newStreamTestDB(t)
	channels := []string{"alpha", "beta"}

	svc.Track(map[string]StreamInfo{
		"alpha": {ChannelName: "alpha", StartedAt: started},
	}, channels, now)

	snapshot := svc.Snapshot()
	if snapshot.TotalSeconds != 7200 {
		t.Fatalf("total = %d, want 7200", snapshot.TotalSeconds)
	}
	if snapshot.ChannelSeconds["alpha"] != 7200 {
		t.Errorf("alpha = %d, want 7200", snapshot.ChannelSeconds["alpha"])
	}
	if snapshot.ChannelSeconds["beta"] != 0 {
		t.Errorf("beta = %d, want 0", snapshot.ChannelSeconds["beta"])
	}

	svc.Track(map[string]StreamInfo{
		"alpha": {ChannelName: "alpha", StartedAt: started},
	}, channels, now.Add(time.Minute))

	if got := svc.Snapshot().TotalSeconds; got != 7260 {
		t.Fatalf("total after second poll = %d, want 7260", got)
	}

	svc.Track(nil, channels, now.Add(2*time.Minute))

	snapshot = svc.Snapshot()
	if snapshot.TotalSeconds != 7260 {
		t.Errorf("total after offline = %d, want 7260", snapshot.TotalSeconds)
	}
	active, err := db.LoadStreamActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Errorf("active sessions = %d, want 0", len(active))
	}

	history := svc.History()
	if len(history) != 1 {
		t.Fatalf("history records = %d, want 1", len(history))
	}
	record := history[0]
	if record.Channel != "alpha" {
		t.Errorf("history channel = %q, want alpha", record.Channel)
	}
	if !record.StartedAt.Equal(started) {
		t.Errorf("history start = %v, want %v", record.StartedAt, started)
	}
	if !record.EndedAt.Equal(now.Add(time.Minute)) {
		t.Errorf("history end = %v, want %v", record.EndedAt, now.Add(time.Minute))
	}
	if record.Seconds != 7260 {
		t.Errorf("history seconds = %d, want 7260", record.Seconds)
	}

	history[0].Channel = "mutated"
	historyAgain := svc.History()
	if historyAgain[0].Channel != "alpha" {
		t.Error("History() should return a fresh copy")
	}
}

func TestStreamStatsNewStreamReplacesOldSession(t *testing.T) {
	now := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	firstStart := now.Add(-time.Hour)

	_, svc := newStreamTestDB(t)
	channels := []string{"alpha"}

	svc.Track(map[string]StreamInfo{
		"alpha": {StartedAt: firstStart},
	}, channels, now)

	secondStart := now.Add(time.Minute)
	svc.Track(map[string]StreamInfo{
		"alpha": {StartedAt: secondStart},
	}, channels, now.Add(10*time.Minute))

	snapshot := svc.Snapshot()
	want := int64(3600 + 9*60)
	if snapshot.TotalSeconds != want {
		t.Errorf("total = %d, want %d", snapshot.TotalSeconds, want)
	}

	history := svc.History()
	if len(history) != 1 {
		t.Fatalf("history records = %d, want 1", len(history))
	}
	if got := history[0].Seconds; got != 3600 {
		t.Errorf("finished stream seconds = %d, want 3600", got)
	}
}

func TestStreamStatsClosesRemovedChannels(t *testing.T) {
	now := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	started := now.Add(-time.Hour)

	db, svc := newStreamTestDB(t)

	svc.Track(map[string]StreamInfo{
		"alpha": {StartedAt: started},
	}, []string{"alpha", "beta"}, now)

	svc.Track(nil, []string{"beta"}, now.Add(time.Minute))

	snapshot := svc.Snapshot()
	if snapshot.TotalSeconds != 3600 {
		t.Errorf("total = %d, want 3600", snapshot.TotalSeconds)
	}
	active, err := db.LoadStreamActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Errorf("active sessions = %d, want 0", len(active))
	}
	history := svc.History()
	if len(history) != 1 || history[0].Channel != "alpha" {
		t.Errorf("history = %#v, want one alpha record", history)
	}
}

func TestStreamStatsPersistsAcrossRestart(t *testing.T) {
	db, svc := newStreamTestDB(t)
	now := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	started := now.Add(-90 * time.Minute)

	svc.Track(map[string]StreamInfo{
		"alpha": {StartedAt: started},
	}, []string{"alpha"}, now)

	reloaded := newStreamStatsService(db)
	snapshot := reloaded.Snapshot()
	if snapshot.TotalSeconds != 5400 {
		t.Fatalf("total after reload = %d, want 5400", snapshot.TotalSeconds)
	}
	active, err := db.LoadStreamActive(context.Background())
	if err != nil || len(active) != 1 || active[0].Channel != "alpha" {
		t.Errorf("active session = %+v, %v", active, err)
	}
	if len(reloaded.History()) != 0 {
		t.Errorf("history before stream end = %d, want 0", len(reloaded.History()))
	}

	reloaded.Track(map[string]StreamInfo{
		"alpha": {StartedAt: started},
	}, []string{"alpha"}, now.Add(time.Minute))

	if got := reloaded.Snapshot().TotalSeconds; got != 5460 {
		t.Errorf("total after restart poll = %d, want 5460", got)
	}

	reloaded.Track(nil, []string{"alpha"}, now.Add(2*time.Minute))
	if len(reloaded.History()) != 1 {
		t.Fatalf("history records after end = %d, want 1", len(reloaded.History()))
	}

	reloadedAgain := newStreamStatsService(db)
	if len(reloadedAgain.History()) != 1 {
		t.Fatalf("history records after second reload = %d, want 1", len(reloadedAgain.History()))
	}
	if got := reloadedAgain.History()[0].Seconds; got != 5460 {
		t.Errorf("persisted history seconds = %d, want 5460", got)
	}
	if got := reloadedAgain.Snapshot().TotalSeconds; got != 5460 {
		t.Errorf("total after second reload = %d, want 5460", got)
	}
}

func TestStreamStatsLoadsBaselineWithoutHistory(t *testing.T) {
	db, svc := newStreamTestDB(t)
	if err := db.ReplaceStreamData(context.Background(), nil, nil, []storage.StreamBaselineState{
		{Platform: "twitch", Channel: "alpha", Seconds: 3600},
	}); err != nil {
		t.Fatal(err)
	}
	if history := svc.History(); history == nil || len(history) != 0 {
		t.Errorf("legacy history = %#v, want empty slice", history)
	}
	if got := svc.Snapshot().TotalSeconds; got != 3600 {
		t.Errorf("legacy total = %d, want 3600", got)
	}
}

func TestStreamStatsIgnoresInvalidSession(t *testing.T) {
	db, svc := newStreamTestDB(t)
	now := time.Date(2026, 10, 25, 20, 0, 0, 0, time.UTC)
	if err := db.ReplaceStreamData(context.Background(), []storage.StreamActiveState{
		{Platform: "twitch", Channel: "glitch", StartedAtNs: now.UnixNano(), LastSeenNs: now.Add(-time.Minute).UnixNano()},
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := svc.Snapshot().TotalSeconds; got != 0 {
		t.Errorf("total = %d, want 0", got)
	}
	if len(svc.History()) != 0 {
		t.Errorf("invalid session created history: %#v", svc.History())
	}
}
