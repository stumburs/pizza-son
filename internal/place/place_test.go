package place

import (
	"bytes"
	"errors"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func start(t *testing.T, dir string, now time.Time) *Store {
	t.Helper()
	store := NewStore(dir)
	store.now = func() time.Time { return now }
	t.Cleanup(store.Close)
	return store
}

func TestPaletteOrder(t *testing.T) {
	want := []string{
		"#6D001A", "#BE0039", "#FF4500", "#FFA800", "#FFD635", "#FFF8B8",
		"#00A368", "#00CC78", "#7EED56", "#00756F", "#009EAA", "#00CCC0",
		"#2450A4", "#3690EA", "#51E9F4", "#493AC1", "#6A5CFF", "#94B3FF",
		"#811E9F", "#B44AC0", "#E4ABFF", "#DE107F", "#FF3881", "#FF99AA",
		"#6D482F", "#9C6926", "#FFB470", "#000000", "#515252", "#898D90",
		"#D4D7D9", "#FFFFFF",
	}
	if len(Palette) != len(want) {
		t.Fatalf("palette length = %d, want %d", len(Palette), len(want))
	}
	for i, hex := range want {
		if Palette[i].Hex != hex {
			t.Errorf("Palette[%d].Hex = %q, want %q", i, Palette[i].Hex, hex)
		}
		if Palette[i].Name == "" {
			t.Errorf("Palette[%d] has no name", i)
		}
	}
}

func TestAddPixelAndCooldown(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store := start(t, "", now)

	event, next, err := store.AddPixel("anon-alice", "iphash", 10, 20, 5)
	if err != nil {
		t.Fatalf("AddPixel: %v", err)
	}
	if event.Revision != 1 || event.X != 10 || event.Y != 20 || event.Color != 5 {
		t.Errorf("unexpected event: %+v", event)
	}
	if !next.Equal(now.Add(Cooldown)) {
		t.Errorf("next = %v, want %v", next, now.Add(Cooldown))
	}

	_, _, err = store.AddPixel("anon-alice", "iphash", 11, 21, 6)
	var cooldown *CooldownError
	if !errors.As(err, &cooldown) {
		t.Fatalf("second placement error = %v, want cooldown", err)
	}
	if !cooldown.Next.Equal(now.Add(Cooldown)) {
		t.Errorf("cooldown next = %v", cooldown.Next)
	}

	now = now.Add(Cooldown)
	store.now = func() time.Time { return now }
	event, _, err = store.AddPixel("anon-alice", "iphash", 11, 21, 6)
	if err != nil {
		t.Fatalf("placement after cooldown: %v", err)
	}
	if event.Revision != 2 {
		t.Errorf("revision = %d, want 2", event.Revision)
	}
}

func TestAddPixelValidation(t *testing.T) {
	store := start(t, "", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))

	tests := []struct {
		name  string
		user  string
		x     int
		y     int
		color int
		want  error
	}{
		{"empty user", "", 1, 1, 1, ErrInvalidUser},
		{"negative x", "u", -1, 1, 1, ErrOutOfBounds},
		{"wide x", "u", Width, 1, 1, ErrOutOfBounds},
		{"negative y", "u", 1, -1, 1, ErrOutOfBounds},
		{"tall y", "u", 1, Height, 1, ErrOutOfBounds},
		{"negative color", "u", 1, 1, -1, ErrInvalidColor},
		{"bad color", "u", 1, 1, len(Palette), ErrInvalidColor},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := store.AddPixel(tc.user, "", tc.x, tc.y, tc.color); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}

	if got := store.Stats().TotalPlacements; got != 0 {
		t.Errorf("invalid placements stored: %d", got)
	}
}

func TestStats(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store := start(t, "", now)

	if _, err := store.SetName("anon-alice", "Alice"); err != nil {
		t.Fatalf("SetName alice: %v", err)
	}
	if _, err := store.SetName("anon-bob", "Bob"); err != nil {
		t.Fatalf("SetName bob: %v", err)
	}

	if _, _, err := store.AddPixel("anon-alice", "", 1, 1, 5); err != nil {
		t.Fatalf("alice first: %v", err)
	}
	now = now.Add(Cooldown)
	store.now = func() time.Time { return now }
	if _, _, err := store.AddPixel("anon-bob", "", 2, 2, 6); err != nil {
		t.Fatalf("bob: %v", err)
	}
	now = now.Add(Cooldown)
	store.now = func() time.Time { return now }
	if _, _, err := store.AddPixel("anon-alice", "", 1, 1, 7); err != nil {
		t.Fatalf("alice second: %v", err)
	}

	stats := store.Stats()
	if stats.TotalPlacements != 3 || stats.UniquePixels != 2 || stats.TotalUsers != 2 {
		t.Errorf("totals = %+v", stats)
	}
	if stats.FirstPixel == nil || stats.FirstPixel.User != "anon-alice" {
		t.Errorf("first pixel = %+v", stats.FirstPixel)
	}
	if stats.LastPixel == nil || stats.LastPixel.User != "anon-alice" || stats.LastPixel.Revision != 3 {
		t.Errorf("last pixel = %+v", stats.LastPixel)
	}

	most := stats.MostChangedPixel
	if most == nil {
		t.Fatal("most changed pixel missing")
	}
	if most.X != 1 || most.Y != 1 || most.Changes != 2 || most.Color != 7 {
		t.Errorf("most changed = %+v", most)
	}
	if most.UserName != "Alice" {
		t.Errorf("most changed user = %q, want Alice", most.UserName)
	}

	longest := stats.LongestSurviving
	if longest == nil {
		t.Fatal("longest surviving pixel missing")
	}
	if longest.X != 2 || longest.Y != 2 || longest.Color != 6 {
		t.Errorf("longest surviving = %+v", longest)
	}
	if longest.AgeSeconds != 60 {
		t.Errorf("longest age = %d, want 60", longest.AgeSeconds)
	}

	if len(stats.TopUsers) != 2 || stats.TopUsers[0].ID != "anon-alice" || stats.TopUsers[0].Pixels != 2 {
		t.Errorf("top users = %+v", stats.TopUsers)
	}
	if stats.Colors[5].Count != 1 || stats.Colors[6].Count != 1 || stats.Colors[7].Count != 1 {
		t.Errorf("color counts = %+v", stats.Colors)
	}

	if stats.ColorLeaders[5].User != "anon-alice" || stats.ColorLeaders[5].Count != 1 {
		t.Errorf("red leader = %+v", stats.ColorLeaders[5])
	}
	if stats.ColorLeaders[6].User != "anon-bob" || stats.ColorLeaders[6].Count != 1 {
		t.Errorf("orange leader = %+v", stats.ColorLeaders[6])
	}
	if stats.ColorLeaders[7].User != "anon-alice" || stats.ColorLeaders[7].Count != 1 {
		t.Errorf("brown leader = %+v", stats.ColorLeaders[7])
	}

	if len(stats.RecentEvents) != 3 || stats.RecentEvents[0].Revision != 3 {
		t.Errorf("recent events = %+v", stats.RecentEvents)
	}
}

func TestNames(t *testing.T) {
	store := start(t, "", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))

	name, err := store.SetName("anon-1", "  Alice   Smith  ")
	if err != nil {
		t.Fatalf("SetName: %v", err)
	}
	if name != "Alice Smith" {
		t.Errorf("name = %q", name)
	}
	if got := store.UserInfo("anon-1").Name; got != "Alice Smith" {
		t.Errorf("UserInfo name = %q", got)
	}

	if _, err := store.SetName("anon-1", "this name is far too long to be allowed"); !errors.Is(err, ErrNameTooLong) {
		t.Errorf("long name error = %v", err)
	}

	if _, err := store.SetName("anon-1", "ali\x00ce"); err != nil {
		t.Fatalf("control char name: %v", err)
	}
	if got := store.Name("anon-1"); got != "alice" {
		t.Errorf("control chars not removed: %q", got)
	}

	if _, err := store.SetName("anon-1", "   "); err != nil {
		t.Fatalf("clear name: %v", err)
	}
	if got := store.Name("anon-1"); got != "" {
		t.Errorf("name not cleared: %q", got)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	store := start(t, dir, now)
	if _, err := store.SetName("anon-1", "Alice"); err != nil {
		t.Fatalf("SetName: %v", err)
	}
	if _, _, err := store.AddPixel("anon-1", "evilhash", 5, 7, 5); err != nil {
		t.Fatalf("first pixel: %v", err)
	}
	now = now.Add(Cooldown)
	store.now = func() time.Time { return now }
	if _, _, err := store.AddPixel("anon-1", "evilhash", 6, 8, 6); err != nil {
		t.Fatalf("second pixel: %v", err)
	}
	store.SaveSnapshot()
	store.Close()

	// The event log must contain everything needed to rebuild the canvas.
	eventFile := filepath.Join(dir, "events-2026-12.jsonl")
	data, err := os.ReadFile(eventFile)
	if err != nil {
		t.Fatalf("read event log: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("event log is empty")
	}

	// Last placement was at now (t0+60s), so t0+90s is still cooling down.
	reloaded := start(t, dir, now.Add(30*time.Second))
	stats := reloaded.Stats()
	if stats.TotalPlacements != 2 || stats.UniquePixels != 2 {
		t.Errorf("reloaded stats = %+v", stats)
	}
	if got := reloaded.UserInfo("anon-1").Name; got != "Alice" {
		t.Errorf("reloaded name = %q", got)
	}
	if got := reloaded.Revision(); got != 2 {
		t.Errorf("reloaded revision = %d", got)
	}

	// Cooldown survives a restart because LastPlaced is rebuilt from the log.
	_, _, err = reloaded.AddPixel("anon-1", "", 7, 9, 7)
	var cooldown *CooldownError
	if !errors.As(err, &cooldown) {
		t.Fatalf("expected cooldown after restart, got %v", err)
	}
	reloaded.now = func() time.Time { return now.Add(Cooldown) }
	if _, _, err := reloaded.AddPixel("anon-1", "", 7, 9, 7); err != nil {
		t.Fatalf("placement after persisted cooldown: %v", err)
	}
}

func TestReplayWithoutSnapshot(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	store := start(t, dir, now)
	if _, _, err := store.AddPixel("anon-1", "", 1, 2, 3); err != nil {
		t.Fatalf("first pixel: %v", err)
	}
	now = now.Add(Cooldown)
	store.now = func() time.Time { return now }
	if _, _, err := store.AddPixel("anon-2", "", 3, 4, 5); err != nil {
		t.Fatalf("second pixel: %v", err)
	}
	store.Close()

	if err := os.Remove(filepath.Join(dir, "state.gob.gz")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove snapshot: %v", err)
	}

	reloaded := start(t, dir, now)
	if got := reloaded.Revision(); got != 2 {
		t.Errorf("replayed revision = %d, want 2", got)
	}
	stats := reloaded.Stats()
	if stats.TotalPlacements != 2 || len(stats.TopUsers) != 2 {
		t.Errorf("replayed stats = %+v", stats)
	}
}

func TestCanvasPNG(t *testing.T) {
	store := start(t, "", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	if _, _, err := store.AddPixel("anon-1", "", 5, 7, 5); err != nil {
		t.Fatalf("AddPixel: %v", err)
	}

	data, revision, err := store.CanvasPNG()
	if err != nil {
		t.Fatalf("CanvasPNG: %v", err)
	}
	if revision != 1 {
		t.Errorf("revision = %d, want 1", revision)
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	if img.Bounds().Dx() != Width || img.Bounds().Dy() != Height {
		t.Errorf("bounds = %v", img.Bounds())
	}
	got := color.RGBAModel.Convert(img.At(5, 7)).(color.RGBA)
	want := color.RGBA{R: Palette[5].R, G: Palette[5].G, B: Palette[5].B, A: 255}
	if got != want {
		t.Errorf("pixel = %+v, want %+v", got, want)
	}

	blank := color.RGBAModel.Convert(img.At(0, 0)).(color.RGBA)
	wantBlank := color.RGBA{
		R: Palette[DefaultColor].R,
		G: Palette[DefaultColor].G,
		B: Palette[DefaultColor].B,
		A: 255,
	}
	if blank != wantBlank {
		t.Errorf("untouched pixel = %+v, want %+v", blank, wantBlank)
	}
	if Palette[DefaultColor].Hex != "#FFFFFF" {
		t.Errorf("DefaultColor = %q, want white", Palette[DefaultColor].Hex)
	}
}

func TestSubscribeReceivesPixels(t *testing.T) {
	store := start(t, "", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	channel, revision, unsubscribe := store.Subscribe()
	defer unsubscribe()
	if revision != 0 {
		t.Errorf("initial revision = %d", revision)
	}

	if _, _, err := store.AddPixel("anon-1", "", 9, 9, 2); err != nil {
		t.Fatalf("AddPixel: %v", err)
	}

	select {
	case message := <-channel:
		if message.Type != "pixel" || message.Event == nil {
			t.Fatalf("message = %+v", message)
		}
		if message.Event.X != 9 || message.Event.Y != 9 || message.Event.Color != 2 {
			t.Errorf("event = %+v", message.Event)
		}
		if message.Event.IPHash != "" {
			t.Error("IP hash leaked to stream")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for stream message")
	}
}
