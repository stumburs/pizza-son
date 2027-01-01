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

func writeBertFixture(t *testing.T, data map[string]*legacyBertChannel) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bertcheck"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bertcheck", "stats.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestImportBertWithRawEventsAndBaselines(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	dayKey := base.Format("2006-01-02")
	hour1 := base.Format("2006-01-02 15:00")
	hour2 := base.Add(time.Hour).Format("2006-01-02 15:00")
	hour3 := base.Add(2 * time.Hour).Format("2006-01-02 15:00")

	data := map[string]*legacyBertChannel{
		"chan": {
			Berts: []string{"bert", "beert", "goldenzazabert"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 3,
					TotalZazas:       1,
					BertRecords: map[string]legacyBertRecord{
						"bert": {Count: 3, ZazaCount: 1, FirstSeen: base, LastSeen: base.Add(2 * time.Hour)},
					},
					DailyActivations:  map[string]int{dayKey: 3},
					HourlyActivations: map[string]int{hour1: 1, hour2: 1, hour3: 1},
				},
				"bob": {
					TotalActivations: 1,
					BertRecords: map[string]legacyBertRecord{
						"beert": {Count: 1, FirstSeen: base, LastSeen: base},
					},
					DailyActivations:  map[string]int{dayKey: 1},
					HourlyActivations: map[string]int{hour1: 1},
				},
			},
			DailyActivations:     map[string]int{dayKey: 4},
			HourlyActivations:    map[string]int{hour1: 2, hour2: 1, hour3: 1},
			GoldenzazabertEvents: []legacyGoldEvent{{Username: "alice", Timestamp: base.Add(time.Minute)}},
			ActivationLog: []legacyBertActivation{
				{Username: "alice", Bert: "bert", Timestamp: base.Add(time.Hour), IsZaza: true},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")

	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].Status != "ok" {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.Files[0].OldTotal != 4 || summary.Files[0].NewTotal != 4 {
		t.Errorf("totals = old %d new %d, want 4/4", summary.Files[0].OldTotal, summary.Files[0].NewTotal)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database not created: %v", err)
	}

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hasImport, err := db.HasCompletedImport(context.Background())
	if err != nil || !hasImport {
		t.Fatalf("HasCompletedImport = %v, %v", hasImport, err)
	}
	svc := services.NewBertService(db)

	stats := svc.GetUserStats("chan", "alice")
	if stats.TotalBertchecks != 3 || stats.TotalBerts != 3 || stats.ChannelTotalBertchecks != 4 {
		t.Errorf("alice stats = %+v", stats)
	}
	inMemory := &services.BertService{Data: map[string]*services.ChannelData{"chan": {
		Berts: []string{"bert", "beert", "goldenzazabert"},
		UserStats: map[string]services.UserStats{
			"alice": {
				TotalActivations: 3, TotalZazas: 1,
				BertRecords: map[string]services.BertRecord{
					"bert": {Count: 3, ZazaCount: 1, FirstSeen: base, LastSeen: base.Add(2 * time.Hour)},
				},
			},
			"bob": {
				TotalActivations: 1,
				BertRecords: map[string]services.BertRecord{
					"beert": {Count: 1, FirstSeen: base, LastSeen: base},
				},
			},
		},
	}}}
	oldStats := inMemory.GetUserStats("chan", "alice")
	if oldStats != stats {
		t.Errorf("old stats %+v != new stats %+v", oldStats, stats)
	}

	ch, ok := svc.ChannelSnapshotWithLog("chan")
	if !ok {
		t.Fatal("channel missing")
	}
	if ch.DailyActivations[dayKey] != 4 || ch.HourlyActivations[hour1] != 2 || ch.HourlyActivations[hour2] != 1 || ch.HourlyActivations[hour3] != 1 {
		t.Errorf("channel timelines = %v / %v", ch.DailyActivations, ch.HourlyActivations)
	}
	if got := ch.UserStats["alice"].BertRecords["bert"]; got.Count != 3 || !got.FirstSeen.Equal(base) || !got.LastSeen.Equal(base.Add(2*time.Hour)) {
		t.Errorf("record = %+v", got)
	}
	if len(ch.ActivationLog) != 1 || len(ch.GoldenzazabertEvents) != 1 {
		t.Errorf("log/gold = %d/%d", len(ch.ActivationLog), len(ch.GoldenzazabertEvents))
	}

	// A new activation on an imported record must extend LastSeen.
	before := len(ch.ActivationLog)
	svc.RegisterActivation("chan", "alice", "bert", false, false, false)
	ch2, _ := svc.ChannelSnapshotWithLog("chan")
	if len(ch2.ActivationLog) != before+1 {
		t.Errorf("log entries = %d, want %d", len(ch2.ActivationLog), before+1)
	}
	rec := ch2.UserStats["alice"].BertRecords["bert"]
	if rec.Count != 4 || !rec.FirstSeen.Equal(base) {
		t.Errorf("record after activation = %+v", rec)
	}
	if rec.LastSeen.Before(base.Add(2 * time.Hour)) {
		t.Errorf("LastSeen did not advance: %s", rec.LastSeen)
	}
}

func TestImportBertLegacyBertCounts(t *testing.T) {
	data := map[string]*legacyBertChannel{
		"oldchan": {
			Berts: []string{"foo"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 2,
					BertCounts:       map[string]int{"foo": 2},
				},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := services.NewBertService(db)
	stats := svc.GetUserStats("oldchan", "alice")
	if stats.TotalBertchecks != 2 || stats.MostCommonBert != "foo" || stats.MostCommonCount != 2 {
		t.Errorf("stats = %+v", stats)
	}
	ch, ok := svc.ChannelSnapshot("oldchan")
	if !ok {
		t.Fatal("oldchan missing")
	}
	rec := ch.UserStats["alice"].BertRecords["foo"]
	if rec.Count != 2 || rec.ZazaCount != 0 || rec.FirstSeen.IsZero() || rec.LastSeen.IsZero() {
		t.Errorf("legacy record = %+v", rec)
	}
}

func TestImportBertEmptyFile(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "bertcheck"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "bertcheck", "stats.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].Status != "ok" || summary.Files[0].RecordsRead != 0 {
		t.Errorf("summary = %+v", summary)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Errorf("db missing: %v", err)
	}
}

func TestImportBertMalformedJSONReportsLine(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "bertcheck"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "{\n  \"chan\": {\n    \"berts\": [\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(dataDir, "bertcheck", "stats.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	_, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err == nil {
		t.Fatal("expected malformed JSON error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "stats.json:") || !strings.Contains(msg, "line") && !strings.Contains(msg, "4") {
		t.Errorf("error = %q, want file and line", msg)
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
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

func TestImportBertNegativeDifferenceIsReported(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	day := base.Format("2006-01-02")
	hour := base.Format("2006-01-02 15:00")
	data := map[string]*legacyBertChannel{
		"chan": {
			Berts: []string{"bert"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 1,
					BertRecords: map[string]legacyBertRecord{
						"bert": {Count: 1, FirstSeen: base, LastSeen: base},
					},
					DailyActivations:  map[string]int{day: 1},
					HourlyActivations: map[string]int{hour: 1},
				},
			},
			DailyActivations:  map[string]int{day: 1},
			HourlyActivations: map[string]int{hour: 1},
			ActivationLog: []legacyBertActivation{
				{Username: "alice", Bert: "bert", Timestamp: base},
				{Username: "alice", Bert: "bert", Timestamp: base.Add(time.Minute)},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("negative difference should be reported as warning, got error: %v", err)
	}
	if len(summary.Files) != 1 || len(summary.Files[0].Warnings) == 0 {
		t.Fatalf("summary missing warnings: %+v", summary)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if !strings.Contains(out.String(), "negative difference") || !strings.Contains(out.String(), "using raw events") {
		t.Errorf("summary output = %q, want negative difference warning", out.String())
	}
	if summary.Files[0].OldTotal != 1 || summary.Files[0].NewTotal != 2 {
		t.Errorf("old/new totals = %d/%d, want 1/2", summary.Files[0].OldTotal, summary.Files[0].NewTotal)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := services.NewBertService(db)
	if got := svc.GetUserStats("chan", "alice").TotalBertchecks; got != 2 {
		t.Errorf("raw-source total = %d, want 2", got)
	}
}

func TestImportRefusesExistingDatabaseAndDryRun(t *testing.T) {
	dataDir := writeBertFixture(t, map[string]*legacyBertChannel{
		"chan": {Berts: []string{"b"}},
	})
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath, DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !summary.DryRun || len(summary.Files) != 1 {
		t.Errorf("summary = %+v", summary)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("dry run created target database")
	}
	if err := os.WriteFile(dbPath, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err == nil {
		t.Fatal("expected refusal to overwrite existing database")
	}
	got, _ := os.ReadFile(dbPath)
	if string(got) != "existing" {
		t.Errorf("existing database was modified")
	}
}

func TestImportBertDestinationTimezoneDSTFallBack(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}
	oldLocal := time.Local
	time.Local = loc
	defer func() { time.Local = oldLocal }()

	t1 := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC) // 02:30 CEST
	t2 := time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC) // 02:30 CET (repeated local hour)
	day := "2026-10-25"
	hour := "2026-10-25 02:00"
	data := map[string]*legacyBertChannel{
		"dst": {
			Berts: []string{"bert"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 2,
					BertRecords: map[string]legacyBertRecord{
						"bert": {Count: 2, FirstSeen: t1, LastSeen: t2},
					},
					DailyActivations:  map[string]int{day: 2},
					HourlyActivations: map[string]int{hour: 2},
				},
			},
			DailyActivations:  map[string]int{day: 2},
			HourlyActivations: map[string]int{hour: 2},
			ActivationLog: []legacyBertActivation{
				{Username: "alice", Bert: "bert", Timestamp: t1},
				{Username: "alice", Bert: "bert", Timestamp: t2},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err != nil {
		t.Fatalf("DST fall-back import: %v", err)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	summary, ok, err := db.LoadBertChannelSummary(context.Background(), "twitch", "dst")
	if err != nil || !ok {
		t.Fatalf("summary: %v %v", ok, err)
	}
	if summary.ChannelHours[hour] != 2 || summary.ChannelDays[day] != 2 {
		t.Errorf("DST timelines = hours %v days %v", summary.ChannelHours, summary.ChannelDays)
	}
}

func TestImportBertMixedLegacyAndUTCWallClock(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = oldLocal }()

	east2 := time.FixedZone("EET", 2*60*60)
	first := time.Date(2026, 10, 31, 1, 30, 0, 0, east2) // 2026-10-30 23:30 UTC
	second := time.Date(2026, 10, 31, 1, 45, 0, 0, east2)
	later := time.Date(2026, 12, 6, 16, 40, 0, 0, time.UTC)
	data := map[string]*legacyBertChannel{
		"chan": {
			Berts: []string{"bert"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 4,
					BertRecords: map[string]legacyBertRecord{
						"bert": {Count: 4, FirstSeen: first, LastSeen: later},
					},
					HourlyActivations: map[string]int{
						"2026-10-31 01:00": 3,
						"2026-12-06 16:00": 1,
					},
					DailyActivations: map[string]int{
						"2026-10-31": 3,
						"2026-12-06": 1,
					},
				},
			},
			HourlyActivations: map[string]int{
				"2026-10-31 01:00": 3,
				"2026-12-06 16:00": 1,
			},
			DailyActivations: map[string]int{
				"2026-10-31": 3,
				"2026-12-06": 1,
			},
			ActivationLog: []legacyBertActivation{
				{Username: "alice", Bert: "bert", Timestamp: first},
				{Username: "alice", Bert: "bert", Timestamp: second},
				{Username: "alice", Bert: "bert", Timestamp: later},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].Status != "ok" || len(summary.Files[0].Warnings) != 0 {
		t.Fatalf("summary = %+v", summary)
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, ok, err := db.LoadBertChannelSummary(context.Background(), "twitch", "chan")
	if err != nil || !ok {
		t.Fatalf("summary: %v %v", ok, err)
	}
	if got.ChannelHours["2026-10-30 23:00"] != 3 || got.ChannelHours["2026-12-06 16:00"] != 1 || len(got.ChannelHours) != 2 {
		t.Errorf("channel hours = %v", got.ChannelHours)
	}
	if got.ChannelDays["2026-10-30"] != 3 || got.ChannelDays["2026-12-06"] != 1 || len(got.ChannelDays) != 2 {
		t.Errorf("channel days = %v", got.ChannelDays)
	}
	if got.UserHours["alice"]["2026-10-30 23:00"] != 3 || got.UserDays["alice"]["2026-10-30"] != 3 {
		t.Errorf("user timelines = %v / %v", got.UserHours, got.UserDays)
	}
}

func TestImportBertDestinationTimezoneDSTSpringForward(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}
	oldLocal := time.Local
	time.Local = loc
	defer func() { time.Local = oldLocal }()

	t1 := time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC) // 01:30 CET
	t2 := time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC) // 03:30 CEST (02:xx does not exist)
	day := "2026-03-29"
	h1 := "2026-03-29 01:00"
	h2 := "2026-03-29 03:00"
	data := map[string]*legacyBertChannel{
		"spring": {
			Berts: []string{"bert"},
			UserStats: map[string]legacyUserStats{
				"alice": {
					TotalActivations: 2,
					BertRecords: map[string]legacyBertRecord{
						"bert": {Count: 2, FirstSeen: t1, LastSeen: t2},
					},
					DailyActivations:  map[string]int{day: 2},
					HourlyActivations: map[string]int{h1: 1, h2: 1},
				},
			},
			DailyActivations:  map[string]int{day: 2},
			HourlyActivations: map[string]int{h1: 1, h2: 1},
			ActivationLog: []legacyBertActivation{
				{Username: "alice", Bert: "bert", Timestamp: t1},
				{Username: "alice", Bert: "bert", Timestamp: t2},
			},
		},
	}
	dataDir := writeBertFixture(t, data)
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	if _, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath}); err != nil {
		t.Fatalf("DST spring-forward import: %v", err)
	}
}
