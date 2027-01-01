package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"pizza-son/internal/place"
	"pizza-son/internal/services"
	"pizza-son/internal/storage"
	"strings"
	"testing"
	"time"
)

func TestImportChatLogsWithLongLines(t *testing.T) {
	dataDir := t.TempDir()
	longMessage := strings.Repeat("x", 70000)
	line1 := `{"username":"alice","message":"secretmessage","timestamp":1700000000000,"channel":"chan","first_msg":true,"subscriber":true,"vip":false,"mod":false,"broadcaster":false}`
	line2Obj := legacyLogEntry{
		Username: "bob", Message: longMessage, Timestamp: 1700000000001, Channel: "chan",
	}
	line2, _ := json.Marshal(line2Obj)
	writeFixtureFile(t, dataDir, "logs/chan.jsonl", line1+"\n"+string(line2)+"\n")
	writeFixtureFile(t, dataDir, "logs/empty.jsonl", "")

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if strings.Contains(out.String(), "secretmessage") || strings.Contains(out.String(), longMessage) {
		t.Error("summary leaked chat message content")
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.ListChatLogs(context.Background(), "twitch", "chan")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Username != "alice" || rows[0].Message != "secretmessage" || rows[0].TimestampMs != 1700000000000 ||
		!rows[0].FirstMsg || !rows[0].Subscriber || rows[0].VIP || rows[0].Mod || rows[0].Broadcaster {
		t.Errorf("first row = %+v", rows[0])
	}
	if rows[1].Username != "bob" || rows[1].Message != longMessage || rows[1].TimestampMs != 1700000000001 {
		t.Error("second row mismatch (long line)")
	}
}

func TestImportChatLogsMalformedLine(t *testing.T) {
	dataDir := t.TempDir()
	writeFixtureFile(t, dataDir, "logs/chan.jsonl",
		"{\"username\":\"a\",\"message\":\"ok\",\"timestamp\":1700000000000,\"channel\":\"chan\"}\n{not json}\n")
	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	_, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err == nil {
		t.Fatal("expected malformed log line error")
	}
	if !strings.Contains(err.Error(), "logs") || !strings.Contains(err.Error(), ":2:") {
		t.Errorf("error = %q, want file and line 2", err)
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Error("target database should not exist after failure")
	}

	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath, SkipBadLines: true})
	if err != nil {
		t.Fatalf("skip bad lines: %v", err)
	}
	if len(summary.Files) != 1 || summary.Files[0].RecordsRead != 1 || summary.Files[0].RecordsSkipped != 1 {
		t.Errorf("summary = %+v", summary.Files)
	}
	if !strings.Contains(summary.Files[0].Message, ":2:") {
		t.Errorf("message = %q, want file:line", summary.Files[0].Message)
	}
}

func TestImportRemainingLegacyStores(t *testing.T) {
	dataDir := t.TempDir()
	writeFixtureFile(t, dataDir, "currency/balances.json", `{"100":10,"200":30}`)
	writeFixtureFile(t, dataDir, "mudwrestle/mudwrestle.json", `{"100":{"wins":1,"losses":2,"slices_won":50,"slices_lost":30}}`)
	writeFixtureFile(t, dataDir, "counters.json", `[{"name":"work","value":29,"channel":"chan","message":"Work {}"}]`)
	writeFixtureFile(t, dataDir, "signups.json", `[{"user_id":"1","username":"u","display_name":"U","twitch_url":"https://twitch.tv/u","signed_up_at":"2026-03-05T21:19:07+02:00","signed_up_from":"chan","signed_up_from_viewers":5,"first_message":true}]`)
	writeFixtureFile(t, dataDir, "tmknowledge.json", `{"entries":[{"content":"fact","added_by":"mod","added_at":"2026-07-15"}]}`)
	writeFixtureFile(t, dataDir, "votes.json", `[{"voter":"alice","ranking":["a","b","c"],"timestamp":"2026-03-01T12:00:00Z"}]`)
	writeFixtureFile(t, dataDir, "randommaps/chan.json", `["map1","map2"]`)
	if err := os.MkdirAll(filepath.Join(dataDir, "markov"), 0o755); err != nil {
		t.Fatal(err)
	}
	markovBytes := []byte{1, 2, 3, 4, 5}
	if err := os.WriteFile(filepath.Join(dataDir, "markov", "chan.bin"), markovBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Place files.
	placeEvents := `{"rev":1,"user":"anon-1","name":"Alice","ip":"hash1","x":10,"y":20,"color":5,"ts":"2026-12-08T12:00:00Z"}` + "\n" +
		`{"rev":2,"user":"anon-2","name":"Bob","ip":"hash2","x":11,"y":21,"color":6,"ts":"2026-12-08T12:01:00Z"}` + "\n"
	writeFixtureFile(t, dataDir, "place/events-2026-12.jsonl", placeEvents)
	writeFixtureFile(t, dataDir, "place/users.json", `{"anon-1":"Alice","anon-2":"Bob"}`)
	salt := []byte("0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(filepath.Join(dataDir, "place", "ip-salt"), salt, 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "pizza-son.db")
	summary, err := Run(context.Background(), Options{DataDir: dataDir, DBPath: dbPath})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var out bytes.Buffer
	summary.Print(&out)
	if strings.Contains(out.String(), string(salt)) {
		t.Error("summary leaked place salt")
	}
	if len(summary.Files) != 11 {
		t.Fatalf("files = %d, want 11: %+v", len(summary.Files), summary.Files)
	}

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	balances, err := db.LoadCurrencyBalances(ctx, "twitch")
	if err != nil || balances["100"] != 10 || balances["200"] != 30 {
		t.Errorf("balances = %v, %v", balances, err)
	}
	mud, err := db.LoadMudwrestleStats(ctx, "twitch")
	if err != nil || mud["100"].Wins != 1 || mud["100"].Losses != 2 || mud["100"].SlicesLost != 30 {
		t.Errorf("mud = %+v, %v", mud, err)
	}
	counterRows, err := db.LoadCounters(ctx)
	if err != nil || len(counterRows) != 1 || counterRows[0].Name != "work" || counterRows[0].Value != 29 {
		t.Errorf("counters = %+v, %v", counterRows, err)
	}
	signups, err := db.ListSignups(ctx)
	if err != nil || len(signups) != 1 || signups[0].UserID != "1" || signups[0].SignedUpAtS != time.Date(2026, 3, 5, 19, 19, 7, 0, time.UTC).Unix() {
		t.Errorf("signups = %+v, %v", signups, err)
	}
	knowledge, err := db.LoadTMKnowledge(ctx, "global", "")
	if err != nil || len(knowledge) != 1 || knowledge[0].Content != "fact" {
		t.Errorf("knowledge = %+v, %v", knowledge, err)
	}
	ballots, err := db.ListVoteBallots(ctx)
	if err != nil || len(ballots) != 1 || ballots[0].Voter != "alice" || !equalStrings(ballots[0].Ranking, []string{"a", "b", "c"}) {
		t.Errorf("ballots = %+v, %v", ballots, err)
	}
	randomMaps, err := db.LoadAllRandomMaps(ctx)
	if err != nil || !equalStrings(randomMaps["chan"], []string{"map1", "map2"}) {
		t.Errorf("random maps = %v, %v", randomMaps, err)
	}
	markov, ok, err := db.LoadMarkovNgrams(ctx, "twitch", "chan")
	if err != nil || !ok || string(markov) != string(markovBytes) {
		t.Errorf("markov = %v %v %v", markov, ok, err)
	}
	users, err := db.LoadPlaceUsers(ctx)
	if err != nil || users["anon-1"] != "Alice" || users["anon-2"] != "Bob" {
		t.Errorf("place users = %v, %v", users, err)
	}
	gotSalt, ok, err := db.LoadPlaceSalt(ctx)
	if err != nil || !ok || string(gotSalt) != string(salt) {
		t.Errorf("place salt mismatch: %v %v %v", gotSalt, ok, err)
	}
	ps := place.NewStore(db)
	defer ps.Close()
	if ps.Revision() != 2 {
		t.Errorf("place revision = %d, want 2", ps.Revision())
	}
	stats := ps.Stats()
	if stats.TotalPlacements != 2 || stats.TotalUsers != 2 || stats.TopUsers[0].Name != "Alice" {
		t.Errorf("place stats = %+v", stats)
	}

	// Service-level checks for a couple of repositories.
	services.NewRandomMapService(db)
	if services.RandomMapServiceInstance.Count("chan") != 2 {
		t.Error("random map service did not load entries")
	}
	services.NewTMKnowledgeService(db)
	if services.TMKnowledgeServiceInstance.Count() != 1 || services.TMKnowledgeServiceInstance.GetKnowledgeText() != "Trackmania knowledge:\n- fact\n" {
		t.Errorf("tm knowledge service = %q", services.TMKnowledgeServiceInstance.GetKnowledgeText())
	}
}
