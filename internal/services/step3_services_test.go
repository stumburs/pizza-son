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

func TestQuoteServiceManagement(t *testing.T) {
	db := openStep3DB(t)
	if err := db.ReplaceChannelQuotes(context.Background(), "twitch", "alpha", []storage.QuoteRow{
		{Text: "first", AddedBy: "alice", CreatedAt: "2026-03-01"},
		{Text: "second", AddedBy: "bob", CreatedAt: "2026-03-02"},
		{Text: "third", AddedBy: "carol", CreatedAt: "2026-03-03"},
	}); err != nil {
		t.Fatal(err)
	}
	NewQuoteService(db)
	quotes := QuoteServiceInstance

	number, err := quotes.AddDetailed("alpha", "fourth", "dave", "2026-03-04")
	if err != nil || number != 4 {
		t.Fatalf("add = %d, %v; want 4", number, err)
	}
	updated, err := quotes.UpdateQuote("alpha", 2, "second edited", "bobby", "2026-03-20")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Text != "second edited" || updated.AddedBy != "bobby" || updated.CreatedAt != "2026-03-20" {
		t.Errorf("updated = %+v", updated)
	}

	reordered, err := quotes.ReorderQuotes("alpha", []int{3, 1, 4, 2})
	if err != nil {
		t.Fatal(err)
	}
	wantTexts := []string{"third", "first", "fourth", "second edited"}
	if len(reordered) != len(wantTexts) {
		t.Fatalf("reordered len = %d, want %d", len(reordered), len(wantTexts))
	}
	for i, want := range wantTexts {
		if reordered[i].Text != want {
			t.Errorf("reordered[%d] = %q, want %q", i, reordered[i].Text, want)
		}
	}

	if _, err := quotes.ReorderQuotes("alpha", []int{1, 1, 2, 3}); err == nil {
		t.Error("duplicate reorder numbers should fail")
	}
	if _, err := quotes.UpdateQuote("alpha", 99, "x", "x", "x"); err == nil {
		t.Error("update of missing quote should fail")
	}

	remaining, err := quotes.DeleteQuote("alpha", 1)
	if err != nil || remaining != 3 {
		t.Fatalf("delete = %d, %v; want 3 remaining", remaining, err)
	}
	rows, err := db.ListQuotes(context.Background(), "twitch", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	wantAfterDelete := []string{"first", "fourth", "second edited"}
	if len(rows) != len(wantAfterDelete) {
		t.Fatalf("rows = %d, want %d", len(rows), len(wantAfterDelete))
	}
	for i, want := range wantAfterDelete {
		if rows[i].Position != i+1 || rows[i].Text != want {
			t.Errorf("rows[%d] = pos %d text %q, want pos %d text %q", i, rows[i].Position, rows[i].Text, i+1, want)
		}
	}
}
