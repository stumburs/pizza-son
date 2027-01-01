package services

import (
	"context"
	"path/filepath"
	"pizza-son/internal/storage"
	"testing"
)

func newBertTestService(t *testing.T, data map[string]*ChannelData) (*BertService, *storage.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pizza-son.db")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for channel, ch := range data {
		if ch == nil {
			continue
		}
		platform := storage.PlatformForChannel(channel)
		if err := db.ReplaceBertChannel(context.Background(), platform, channel, bertChannelInputFromData(ch)); err != nil {
			t.Fatalf("seed channel %s: %v", channel, err)
		}
	}
	return NewBertService(db), db, path
}
