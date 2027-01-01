package services

import (
	"context"
	"path/filepath"
	"pizza-son/internal/storage"
	"testing"
)

func openStep3DB(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "pizza-son.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestAdaServicePersistsLearnedPairs(t *testing.T) {
	db := openStep3DB(t)
	NewAdaService(db)
	ada := AdaServiceInstance

	if pairs := ada.getOrLoadDatabase("alpha"); len(pairs) != len(defaultDatabase) {
		t.Fatalf("missing channel pairs = %d, want defaults %d", len(pairs), len(defaultDatabase))
	}
	// An explicit empty conversation file must not fall back to defaults.
	if err := db.ReplaceConversationPairs(context.Background(), "twitch", "empty", nil); err != nil {
		t.Fatal(err)
	}
	if pairs := ada.getOrLoadDatabase("empty"); len(pairs) != 0 {
		t.Fatalf("empty channel pairs = %d, want 0", len(pairs))
	}

	first := ada.GetResponse("alpha", "hello")
	if first == "" {
		t.Fatal("first response empty")
	}
	second := ada.GetResponse("alpha", "I like pizza")
	if second == "" {
		t.Fatal("second response empty")
	}
	rows, exists, err := db.LoadConversationPairs(context.Background(), "twitch", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("conversation channel header was not saved")
	}
	if len(rows) != len(defaultDatabase)+1 {
		t.Fatalf("saved pairs = %d, want %d", len(rows), len(defaultDatabase)+1)
	}
	last := rows[len(rows)-1]
	if last.Input != first || last.Response != "I like pizza" {
		t.Errorf("learned pair = %+v, want input=%q response=%q", last, first, "I like pizza")
	}
}

func TestQuoteServiceUsesRepository(t *testing.T) {
	db := openStep3DB(t)
	if err := db.ReplaceChannelQuotes(context.Background(), "twitch", "alpha", []storage.QuoteRow{
		{Text: "first", AddedBy: "alice", CreatedAt: "2026-03-01"},
		{Text: "second", AddedBy: "bob", CreatedAt: "2026-03-02"},
	}); err != nil {
		t.Fatal(err)
	}
	NewQuoteService(db)
	quotes := QuoteServiceInstance
	if got := quotes.Count("alpha"); got != 2 {
		t.Errorf("count = %d, want 2", got)
	}
	if q, ok := quotes.Get("alpha", 1); !ok || q.Text != "first" {
		t.Errorf("get = %+v %v", q, ok)
	}
	if n := quotes.Add("alpha", "third", "carol"); n != 3 {
		t.Errorf("add number = %d, want 3", n)
	}
	if q, ok := quotes.Get("alpha", 3); !ok || q.Text != "third" {
		t.Errorf("added quote = %+v %v", q, ok)
	}
	if rows, err := db.ListQuotes(context.Background(), "twitch", "alpha"); err != nil || len(rows) != 3 {
		t.Errorf("repo rows = %d, %v", len(rows), err)
	}
}
