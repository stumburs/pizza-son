package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestOpenAppliesMigrationsAndPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "pizza-son.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if db.Path() != path {
		t.Fatalf("Path() = %q, want %q", db.Path(), path)
	}

	checks := map[string]string{
		"journal_mode": "wal",
		"busy_timeout": "5000",
		"foreign_keys": "1",
	}
	for pragma, want := range checks {
		var got string
		if err := db.SQL().QueryRow("PRAGMA " + pragma).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", pragma, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q, want %q", pragma, got, want)
		}
	}

	for _, table := range []string{
		"import_runs",
		"meta",
		"bert_channels",
		"bert_activations",
		"bert_baseline_user_berts",
		"activity_events",
		"activity_baseline_users",
		"streams",
		"stream_baselines",
		"quotes",
		"emotes",
		"vote_ballots",
		"channel_settings",
		"notifications",
		"conversation_pairs",
		"chat_logs",
		"currency_balances",
		"mudwrestle_stats",
		"counters",
		"signups",
		"tm_knowledge",
		"place_events",
		"place_users",
		"markov_ngrams",
	} {
		var name string
		err := db.SQL().QueryRow(
			"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", table,
		).Scan(&name)
		if err == sql.ErrNoRows {
			t.Errorf("table %s was not created", table)
			continue
		}
		if err != nil {
			t.Errorf("lookup table %s: %v", table, err)
		}
	}

	var version int64
	if err := db.SQL().QueryRow("SELECT MAX(version_id) FROM goose_db_version").Scan(&version); err != nil {
		t.Fatalf("goose version: %v", err)
	}
	if version != 2 {
		t.Errorf("migration version = %d, want 2", version)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pizza-son.db")
	first, err := Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first: %v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer second.Close()

	var count int
	if err := second.SQL().QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE version_id = 1").Scan(&count); err != nil {
		t.Fatalf("count migration row: %v", err)
	}
	if count != 1 {
		t.Errorf("migration row count = %d, want 1", count)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "pizza-son.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if _, err := db.SQL().Exec(
		"INSERT INTO vote_ballot_entries (ballot_id, position, name) VALUES (999, 0, 'x')",
	); err == nil {
		t.Fatal("expected foreign key violation")
	}
}
