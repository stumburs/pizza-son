// Package place implements the public 1000x1000 pixel canvas.
//
// Every placement is appended to a monthly JSONL log in the data directory:
//
//	data/place/events-2026-12.jsonl
//
// One JSON object per line, for example:
//
//	{"rev":1,"user":"anon-a1b2c3d4e5","name":"alice","ip":"…","x":10,"y":20,"color":5,"ts":"2026-12-08T12:00:00Z"}
//
// That log is the source of truth for the canvas and can be replayed to build a
// timelapse. Periodic gob+gzip snapshots (state.gob.gz) keep restarts fast, but
// they are only a cache: replaying the event log must always produce the same
// canvas.
package place

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Width  = 1000
	Height = 1000

	Cooldown = 60 * time.Second

	recentLimit          = 20
	streamBuffer         = 256
	snapshotEveryEvents  = 5000
	snapshotVersion      = 3
	statsCacheTTL        = 3 * time.Second
	defaultSnapshotEvery = 5 * time.Minute
)

// Color is one selectable palette entry.
type Color struct {
	Name string `json:"name"`
	Hex  string `json:"hex"`
	R    uint8  `json:"-"`
	G    uint8  `json:"-"`
	B    uint8  `json:"-"`
}

// Palette order is the wire format: the client sends a color index. Never
// reorder entries without a data migration.
var Palette = [32]Color{
	{Name: "Dark red", Hex: "#6D001A", R: 109, G: 0, B: 26},
	{Name: "Red", Hex: "#BE0039", R: 190, G: 0, B: 57},
	{Name: "Orange red", Hex: "#FF4500", R: 255, G: 69, B: 0},
	{Name: "Orange", Hex: "#FFA800", R: 255, G: 168, B: 0},
	{Name: "Yellow", Hex: "#FFD635", R: 255, G: 214, B: 53},
	{Name: "Light yellow", Hex: "#FFF8B8", R: 255, G: 248, B: 184},
	{Name: "Dark green", Hex: "#00A368", R: 0, G: 163, B: 104},
	{Name: "Green", Hex: "#00CC78", R: 0, G: 204, B: 120},
	{Name: "Light green", Hex: "#7EED56", R: 126, G: 237, B: 86},
	{Name: "Dark teal", Hex: "#00756F", R: 0, G: 117, B: 111},
	{Name: "Teal", Hex: "#009EAA", R: 0, G: 158, B: 170},
	{Name: "Cyan", Hex: "#00CCC0", R: 0, G: 204, B: 192},
	{Name: "Dark blue", Hex: "#2450A4", R: 36, G: 80, B: 164},
	{Name: "Blue", Hex: "#3690EA", R: 54, G: 144, B: 234},
	{Name: "Light cyan", Hex: "#51E9F4", R: 81, G: 233, B: 244},
	{Name: "Indigo", Hex: "#493AC1", R: 73, G: 58, B: 193},
	{Name: "Purple blue", Hex: "#6A5CFF", R: 106, G: 92, B: 255},
	{Name: "Light blue", Hex: "#94B3FF", R: 148, G: 179, B: 255},
	{Name: "Dark purple", Hex: "#811E9F", R: 129, G: 30, B: 159},
	{Name: "Purple", Hex: "#B44AC0", R: 180, G: 74, B: 192},
	{Name: "Light purple", Hex: "#E4ABFF", R: 228, G: 171, B: 255},
	{Name: "Magenta", Hex: "#DE107F", R: 222, G: 16, B: 127},
	{Name: "Pink", Hex: "#FF3881", R: 255, G: 56, B: 129},
	{Name: "Light pink", Hex: "#FF99AA", R: 255, G: 153, B: 170},
	{Name: "Dark brown", Hex: "#6D482F", R: 109, G: 72, B: 47},
	{Name: "Brown", Hex: "#9C6926", R: 156, G: 105, B: 38},
	{Name: "Tan", Hex: "#FFB470", R: 255, G: 180, B: 112},
	{Name: "Black", Hex: "#000000", R: 0, G: 0, B: 0},
	{Name: "Dark grey", Hex: "#515252", R: 81, G: 82, B: 82},
	{Name: "Grey", Hex: "#898D90", R: 137, G: 141, B: 144},
	{Name: "Light grey", Hex: "#D4D7D9", R: 212, G: 215, B: 217},
	{Name: "White", Hex: "#FFFFFF", R: 255, G: 255, B: 255},
}

// DefaultColor is the palette index used for pixels that have never been
// placed. The canvas starts out white, not with whatever color happens to be
// first in the palette.
var DefaultColor = func() int {
	for i, c := range Palette {
		if c.Hex == "#FFFFFF" {
			return i
		}
	}
	panic("place: palette has no white")
}()

var (
	ErrInvalidUser  = errors.New("invalid user id")
	ErrOutOfBounds  = errors.New("pixel out of bounds")
	ErrInvalidColor = errors.New("invalid color")
	ErrNameTooLong  = errors.New("display name too long")
)

// CooldownError is returned when a user has placed a pixel too recently.
type CooldownError struct {
	Next time.Time
}

func (e *CooldownError) Error() string { return "cooldown active" }

// Event is one pixel placement. It is both the JSONL log record and the live
// stream payload (with IPHash removed before it leaves the server).
type Event struct {
	Revision  uint64    `json:"rev"`
	User      string    `json:"user"`
	Name      string    `json:"name,omitempty"`
	IPHash    string    `json:"ip,omitempty"`
	X         int       `json:"x"`
	Y         int       `json:"y"`
	Color     int       `json:"color"`
	Timestamp time.Time `json:"ts"`
}

// StreamMessage is one server-sent event on /api/place/stream.
type StreamMessage struct {
	Type          string `json:"type"`
	Revision      uint64 `json:"revision,omitempty"`
	ServerTimeMS  int64  `json:"server_time_ms"`
	NextPlaceAtMS int64  `json:"next_place_at_ms"`
	Event         *Event `json:"event,omitempty"`
}

// UserInfo is the anonymous visitor's own view, used by /api/place/me.
type UserInfo struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Pixels        int64     `json:"pixels"`
	NextPlaceAtMS int64     `json:"next_place_at_ms"`
	ColorCounts   [32]int64 `json:"color_counts"`
}

// UserRank is one entry in the top-artists leaderboard.
type UserRank struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Pixels int64  `json:"pixels"`
}

// ColorCount is the total number of placements made with one palette color.
type ColorCount struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Hex   string `json:"hex"`
	Count int64  `json:"count"`
}

// ColorLeader identifies the person who placed the most pixels of one color.
type ColorLeader struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Hex      string `json:"hex"`
	Total    int64  `json:"total"`
	User     string `json:"user,omitempty"`
	UserName string `json:"user_name,omitempty"`
	Count    int64  `json:"count"`
}

// PixelStat describes one noteworthy coordinate.
type PixelStat struct {
	X          int       `json:"x"`
	Y          int       `json:"y"`
	Color      int       `json:"color"`
	ColorName  string    `json:"color_name"`
	Changes    uint32    `json:"changes"`
	Since      time.Time `json:"since"`
	AgeSeconds int64     `json:"age_seconds"`
	User       string    `json:"user,omitempty"`
	UserName   string    `json:"user_name,omitempty"`
}

// Stats is the public statistics payload.
type Stats struct {
	Revision         uint64        `json:"revision"`
	GeneratedAt      time.Time     `json:"generated_at"`
	TotalPlacements  int64         `json:"total_placements"`
	UniquePixels     int           `json:"unique_pixels"`
	TotalUsers       int           `json:"total_users"`
	Colors           []ColorCount  `json:"colors"`
	TopUsers         []UserRank    `json:"top_users"`
	ColorLeaders     []ColorLeader `json:"color_leaders"`
	FirstPixel       *Event        `json:"first_pixel"`
	LastPixel        *Event        `json:"last_pixel"`
	MostChangedPixel *PixelStat    `json:"most_changed_pixel"`
	LongestSurviving *PixelStat    `json:"longest_surviving_pixel"`
	RecentEvents     []Event       `json:"recent_events"`
}

type userStats struct {
	Pixels     int64
	Colors     [32]int64
	First      time.Time
	Last       time.Time
	LastPlaced time.Time
}

type diskSnapshot struct {
	Version     int
	Revision    uint64
	EventCount  int64
	Canvas      []byte
	LastPlaced  []int64
	Changes     []uint32
	LastUser    []uint32
	UserIDs     []string
	Users       map[string]*userStats
	ColorTotals [32]int64
	First       *Event
	Last        *Event
	Recent      []Event
	SavedAt     time.Time
}

// Store holds the canvas, derived statistics and live subscribers.
type Store struct {
	dir string
	now func() time.Time

	mu          sync.RWMutex
	canvas      []byte
	lastPlaced  []int64
	changes     []uint32
	lastUser    []uint32
	userIDs     []string
	userIndex   map[string]uint32
	users       map[string]*userStats
	names       map[string]string
	colorTotals [32]int64
	first       *Event
	last        *Event
	recent      []Event
	revision    uint64
	eventCount  int64

	salt []byte

	eventFile  *os.File
	eventMonth string

	clientsMu sync.Mutex
	clients   map[chan StreamMessage]struct{}
	closed    bool

	pngMu       sync.Mutex
	pngRevision uint64
	pngData     []byte

	statsMu    sync.Mutex
	statsAt    time.Time
	statsCache *Stats

	snapMu              sync.Mutex
	lastSnapshotRev     uint64
	eventsSinceSnapshot int64
	snapshotAt          time.Time

	done      chan struct{}
	closeOnce sync.Once
}

// DefaultDir is where the production store lives.
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("PIZZA_SON_PLACE_DIR")); dir != "" {
		return dir
	}
	return filepath.Join("data", "place")
}

var (
	defaultStore *Store
	defaultOnce  sync.Once
)

// GetStore returns the process-wide store, creating it on first use.
func GetStore() *Store {
	defaultOnce.Do(func() {
		defaultStore = NewStore(DefaultDir())
	})
	return defaultStore
}

// NewStore opens or creates a store. Passing an empty directory keeps it
// in-memory (used by tests).
func NewStore(dir string) *Store {
	canvas := make([]byte, Width*Height)
	for i := range canvas {
		canvas[i] = byte(DefaultColor)
	}

	s := &Store{
		dir:        dir,
		now:        func() time.Time { return time.Now().UTC() },
		canvas:     canvas,
		lastPlaced: make([]int64, Width*Height),
		changes:    make([]uint32, Width*Height),
		lastUser:   make([]uint32, Width*Height),
		userIndex:  make(map[string]uint32),
		users:      make(map[string]*userStats),
		names:      make(map[string]string),
		clients:    make(map[chan StreamMessage]struct{}),
		done:       make(chan struct{}),
	}

	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("[Place] Failed to create data directory %s: %v", dir, err)
		}
	}

	s.loadSalt()
	s.loadUsers()
	s.loadSnapshot()
	s.replayEvents()
	s.openEventFile()
	go s.snapshotLoop()
	return s
}

// Now returns the store clock (UTC).
func (s *Store) Now() time.Time {
	return s.now().UTC()
}

// Revision is the number of the newest placement event.
func (s *Store) Revision() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.revision
}

// PublicID deterministically derives the public user id from the secret cookie
// value. The cookie itself is never written to disk or returned by the API.
func PublicID(cookie string) string {
	sum := sha256.Sum256([]byte("pizza-place:" + cookie))
	return "anon-" + hex.EncodeToString(sum[:])[:10]
}

// HashIP returns a salted, truncated hash for abuse analysis.
func (s *Store) HashIP(ip string) string {
	s.mu.RLock()
	salt := s.salt
	s.mu.RUnlock()
	mac := hmac.New(sha256.New, salt)
	_, _ = mac.Write([]byte(ip))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}

// Name returns the current display name for a user.
func (s *Store) Name(user string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.names[user]
}

// SetName stores a display name. An empty name clears it.
func (s *Store) SetName(user, raw string) (string, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", ErrInvalidUser
	}
	name, err := cleanName(raw)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		delete(s.names, user)
	} else {
		s.names[user] = name
	}
	s.saveUsersLocked()
	return name, nil
}

// UserInfo returns the visitor's own stats and next allowed placement time.
func (s *Store) UserInfo(user string) UserInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	info := UserInfo{ID: user, Name: s.names[user]}
	if u := s.users[user]; u != nil {
		info.Pixels = u.Pixels
		info.ColorCounts = u.Colors
		if !u.LastPlaced.IsZero() {
			info.NextPlaceAtMS = u.LastPlaced.Add(Cooldown).UnixMilli()
		}
	}
	return info
}

// AddPixel validates and applies one placement. It returns the event, the
// earliest time the same user may place again, and an error.
func (s *Store) AddPixel(user, ipHash string, x, y, colorIndex int) (Event, time.Time, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return Event{}, time.Time{}, ErrInvalidUser
	}
	if x < 0 || x >= Width || y < 0 || y >= Height {
		return Event{}, time.Time{}, ErrOutOfBounds
	}
	if colorIndex < 0 || colorIndex >= len(Palette) {
		return Event{}, time.Time{}, ErrInvalidColor
	}

	s.mu.Lock()
	now := s.now().UTC()
	if u := s.users[user]; u != nil && !u.LastPlaced.IsZero() {
		next := u.LastPlaced.Add(Cooldown)
		if now.Before(next) {
			s.mu.Unlock()
			return Event{}, next, &CooldownError{Next: next}
		}
	}

	s.revision++
	event := &Event{
		Revision:  s.revision,
		User:      user,
		Name:      s.names[user],
		IPHash:    ipHash,
		X:         x,
		Y:         y,
		Color:     colorIndex,
		Timestamp: now,
	}
	s.appendEventLocked(event)
	s.applyEventLocked(event)

	next := now.Add(Cooldown)
	s.eventsSinceSnapshot++
	triggerSnapshot := s.eventsSinceSnapshot >= snapshotEveryEvents
	s.broadcastLocked(StreamMessage{
		Type:     "pixel",
		Revision: event.Revision,
		Event:    publicEvent(event),
	})
	ev := *event
	s.mu.Unlock()

	if triggerSnapshot {
		go s.SaveSnapshot()
	}
	return ev, next, nil
}

// Subscribe registers a live stream client. The returned channel is closed if
// the client falls too far behind, which forces the browser to reconnect and
// reload a fresh canvas snapshot.
func (s *Store) Subscribe() (<-chan StreamMessage, uint64, func()) {
	ch := make(chan StreamMessage, streamBuffer)

	s.clientsMu.Lock()
	if s.closed {
		close(ch)
		s.clientsMu.Unlock()
		return ch, 0, func() {}
	}
	s.clients[ch] = struct{}{}
	s.clientsMu.Unlock()

	rev := s.Revision()
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			s.clientsMu.Lock()
			if _, ok := s.clients[ch]; ok {
				delete(s.clients, ch)
				close(ch)
			}
			s.clientsMu.Unlock()
		})
	}
	return ch, rev, unsubscribe
}

// CanvasPNG returns a cached PNG of the current canvas and its revision.
func (s *Store) CanvasPNG() ([]byte, uint64, error) {
	s.pngMu.Lock()
	defer s.pngMu.Unlock()

	s.mu.RLock()
	rev := s.revision
	if s.pngData != nil && s.pngRevision == rev {
		data := s.pngData
		s.mu.RUnlock()
		return data, rev, nil
	}
	pix := append([]byte(nil), s.canvas...)
	s.mu.RUnlock()

	pal := make(color.Palette, len(Palette))
	for i, c := range Palette {
		pal[i] = color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}
	}
	img := &image.Paletted{
		Pix:     pix,
		Stride:  Width,
		Rect:    image.Rect(0, 0, Width, Height),
		Palette: pal,
	}

	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, rev, err
	}
	s.pngData = buf.Bytes()
	s.pngRevision = rev
	return s.pngData, rev, nil
}

// Stats returns cached public statistics, recomputing at most once every few
// seconds. The returned value is a copy of the cache header; its slices are
// shared, so callers must not modify them.
func (s *Store) Stats() Stats {
	now := s.now().UTC()

	s.statsMu.Lock()
	defer s.statsMu.Unlock()

	s.mu.RLock()
	if s.statsCache != nil && s.statsCache.Revision == s.revision && now.Sub(s.statsAt) < statsCacheTTL {
		cached := *s.statsCache
		s.mu.RUnlock()
		return cached
	}
	stats := s.buildStatsLocked(now)
	s.mu.RUnlock()

	s.statsCache = &stats
	s.statsAt = now
	return stats
}

// SaveSnapshot writes the current derived state to disk. It is safe to call
// concurrently; the event log remains the source of truth.
func (s *Store) SaveSnapshot() {
	if s.dir == "" {
		return
	}

	s.snapMu.Lock()
	defer s.snapMu.Unlock()

	s.mu.RLock()
	if s.revision == s.lastSnapshotRev {
		s.mu.RUnlock()
		return
	}
	snap := diskSnapshot{
		Version:     snapshotVersion,
		Revision:    s.revision,
		EventCount:  s.eventCount,
		Canvas:      append([]byte(nil), s.canvas...),
		LastPlaced:  append([]int64(nil), s.lastPlaced...),
		Changes:     append([]uint32(nil), s.changes...),
		LastUser:    append([]uint32(nil), s.lastUser...),
		UserIDs:     append([]string(nil), s.userIDs...),
		Users:       make(map[string]*userStats, len(s.users)),
		ColorTotals: s.colorTotals,
		First:       publicEvent(s.first),
		Last:        publicEvent(s.last),
		Recent:      append([]Event(nil), s.recent...),
		SavedAt:     s.now().UTC(),
	}
	for id, u := range s.users {
		copy := *u
		snap.Users[id] = &copy
	}
	s.mu.RUnlock()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := gob.NewEncoder(gz).Encode(&snap); err != nil {
		_ = gz.Close()
		log.Printf("[Place] Failed to encode snapshot: %v", err)
		return
	}
	if err := gz.Close(); err != nil {
		log.Printf("[Place] Failed to compress snapshot: %v", err)
		return
	}

	path := filepath.Join(s.dir, "state.gob.gz")
	if err := writeFileAtomic(path, buf.Bytes(), 0o644); err != nil {
		log.Printf("[Place] Failed to write snapshot: %v", err)
		return
	}

	s.mu.Lock()
	if snap.Revision > s.lastSnapshotRev {
		s.lastSnapshotRev = snap.Revision
	}
	// Keep the counter accurate if events arrived while the snapshot was being
	// written; those events are in the log and will be in the next snapshot.
	s.eventsSinceSnapshot = s.eventCount - snap.EventCount
	if s.eventsSinceSnapshot < 0 {
		s.eventsSinceSnapshot = 0
	}
	s.snapshotAt = snap.SavedAt
	s.mu.Unlock()
}

// Close flushes a final snapshot and releases the event log and subscribers.
func (s *Store) Close() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.SaveSnapshot()

		s.clientsMu.Lock()
		s.closed = true
		for ch := range s.clients {
			delete(s.clients, ch)
			close(ch)
		}
		s.clientsMu.Unlock()

		s.mu.Lock()
		if s.eventFile != nil {
			_ = s.eventFile.Close()
			s.eventFile = nil
		}
		s.mu.Unlock()
	})
}

func (s *Store) snapshotLoop() {
	ticker := time.NewTicker(defaultSnapshotEvery)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			s.SaveSnapshot()
		}
	}
}

func (s *Store) broadcastLocked(msg StreamMessage) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- msg:
		default:
			// A slow client would otherwise miss pixels forever. Closing it
			// makes EventSource reconnect and reload a full snapshot.
			delete(s.clients, ch)
			close(ch)
		}
	}
}

func (s *Store) applyEventLocked(event *Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = s.now().UTC()
	}
	if event.Revision > s.revision {
		s.revision = event.Revision
	}

	idx := event.Y*Width + event.X
	if idx < 0 || idx >= len(s.canvas) {
		return
	}
	if event.Color < 0 || event.Color >= len(Palette) {
		return
	}

	s.canvas[idx] = byte(event.Color)
	s.lastPlaced[idx] = event.Timestamp.UnixMilli()
	if s.changes[idx] != ^uint32(0) {
		s.changes[idx]++
	}
	userIdx := s.userIndexLocked(event.User)
	s.lastUser[idx] = userIdx

	u := s.users[event.User]
	if u == nil {
		u = &userStats{}
		s.users[event.User] = u
	}
	u.Pixels++
	u.Colors[event.Color]++
	if u.First.IsZero() || event.Timestamp.Before(u.First) {
		u.First = event.Timestamp
	}
	if event.Timestamp.After(u.Last) {
		u.Last = event.Timestamp
	}
	if event.Timestamp.After(u.LastPlaced) {
		u.LastPlaced = event.Timestamp
	}
	s.colorTotals[event.Color]++

	if event.Name != "" && s.names[event.User] == "" {
		s.names[event.User] = event.Name
	}

	copy := *event
	if s.first == nil {
		s.first = &copy
	}
	s.last = &copy
	s.recent = append(s.recent, copy)
	if len(s.recent) > recentLimit {
		s.recent = append([]Event(nil), s.recent[len(s.recent)-recentLimit:]...)
	}
	s.eventCount++
}

func (s *Store) userIndexLocked(id string) uint32 {
	if idx, ok := s.userIndex[id]; ok {
		return idx
	}
	idx := uint32(len(s.userIDs))
	s.userIDs = append(s.userIDs, id)
	s.userIndex[id] = idx
	return idx
}

func (s *Store) buildStatsLocked(now time.Time) Stats {
	stats := Stats{
		Revision:        s.revision,
		GeneratedAt:     now,
		TotalPlacements: s.eventCount,
		TotalUsers:      len(s.users),
		Colors:          make([]ColorCount, len(Palette)),
		TopUsers:        make([]UserRank, 0),
		ColorLeaders:    make([]ColorLeader, len(Palette)),
		RecentEvents:    make([]Event, 0, len(s.recent)),
		FirstPixel:      publicEvent(s.first),
		LastPixel:       publicEvent(s.last),
	}

	for i, c := range Palette {
		stats.Colors[i] = ColorCount{Index: i, Name: c.Name, Hex: c.Hex, Count: s.colorTotals[i]}
	}

	mostChangedIdx := -1
	var mostChanges uint32
	for i, count := range s.changes {
		if count == 0 {
			continue
		}
		stats.UniquePixels++
		if mostChangedIdx < 0 || count > mostChanges {
			mostChangedIdx = i
			mostChanges = count
		}
	}
	if mostChangedIdx >= 0 {
		stats.MostChangedPixel = s.pixelStatLocked(mostChangedIdx, mostChanges, now)
	}

	longestIdx := -1
	var longestAt int64
	for i, ts := range s.lastPlaced {
		if ts <= 0 {
			continue
		}
		if longestIdx < 0 || ts < longestAt {
			longestIdx = i
			longestAt = ts
		}
	}
	if longestIdx >= 0 {
		stat := s.pixelStatLocked(longestIdx, s.changes[longestIdx], now)
		stat.Since = time.UnixMilli(longestAt).UTC()
		stat.AgeSeconds = int64(now.Sub(stat.Since).Seconds())
		stats.LongestSurviving = stat
	}

	type ranked struct {
		id     string
		pixels int64
	}
	ranking := make([]ranked, 0, len(s.users))
	for id, u := range s.users {
		if u.Pixels > 0 {
			ranking = append(ranking, ranked{id: id, pixels: u.Pixels})
		}
	}
	sort.Slice(ranking, func(i, j int) bool {
		if ranking[i].pixels != ranking[j].pixels {
			return ranking[i].pixels > ranking[j].pixels
		}
		left, right := s.displayName(ranking[i].id), s.displayName(ranking[j].id)
		if left != right {
			return left < right
		}
		return ranking[i].id < ranking[j].id
	})
	const topLimit = 8
	for i, entry := range ranking {
		if i >= topLimit {
			break
		}
		stats.TopUsers = append(stats.TopUsers, UserRank{
			ID:     entry.id,
			Name:   s.names[entry.id],
			Pixels: entry.pixels,
		})
	}

	for i, c := range Palette {
		leader := ColorLeader{Index: i, Name: c.Name, Hex: c.Hex, Total: s.colorTotals[i]}
		for id, u := range s.users {
			count := u.Colors[i]
			if count <= 0 {
				continue
			}
			if count > leader.Count {
				leader.User = id
				leader.UserName = s.names[id]
				leader.Count = count
				continue
			}
			if count == leader.Count && leader.User != "" {
				if s.displayName(id) < s.displayName(leader.User) {
					leader.User = id
					leader.UserName = s.names[id]
				}
			}
		}
		stats.ColorLeaders[i] = leader
	}

	for i := len(s.recent) - 1; i >= 0; i-- {
		event := publicEvent(&s.recent[i])
		if event != nil {
			stats.RecentEvents = append(stats.RecentEvents, *event)
		}
	}

	return stats
}

func (s *Store) pixelStatLocked(idx int, changes uint32, now time.Time) *PixelStat {
	if idx < 0 || idx >= len(s.canvas) {
		return nil
	}
	colorIdx := int(s.canvas[idx])
	if colorIdx < 0 || colorIdx >= len(Palette) {
		colorIdx = 0
	}
	stat := &PixelStat{
		X:         idx % Width,
		Y:         idx / Width,
		Color:     colorIdx,
		ColorName: Palette[colorIdx].Name,
		Changes:   changes,
	}
	if ts := s.lastPlaced[idx]; ts > 0 {
		stat.Since = time.UnixMilli(ts).UTC()
		stat.AgeSeconds = int64(now.Sub(stat.Since).Seconds())
	}
	if userIdx := int(s.lastUser[idx]); userIdx >= 0 && userIdx < len(s.userIDs) {
		stat.User = s.userIDs[userIdx]
		stat.UserName = s.names[stat.User]
	}
	return stat
}

func (s *Store) displayName(id string) string {
	if name := s.names[id]; name != "" {
		return name
	}
	return id
}

func (s *Store) loadSalt() {
	if s.dir != "" {
		path := filepath.Join(s.dir, "ip-salt")
		if data, err := os.ReadFile(path); err == nil && len(data) >= 16 {
			s.salt = data
			return
		}
	}

	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())))
		salt = sum[:]
	}
	s.salt = salt
	if s.dir != "" {
		if err := writeFileAtomic(filepath.Join(s.dir, "ip-salt"), salt, 0o600); err != nil {
			log.Printf("[Place] Failed to write IP salt: %v", err)
		}
	}
}

func (s *Store) loadUsers() {
	if s.dir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "users.json"))
	if err != nil {
		return
	}
	var names map[string]string
	if err := json.Unmarshal(data, &names); err != nil {
		log.Printf("[Place] Failed to read users.json: %v", err)
		return
	}
	for id, name := range names {
		id = strings.TrimSpace(id)
		if id != "" && name != "" {
			s.names[id] = name
		}
	}
}

func (s *Store) saveUsersLocked() {
	if s.dir == "" {
		return
	}
	data, err := json.MarshalIndent(s.names, "", "  ")
	if err != nil {
		log.Printf("[Place] Failed to encode users.json: %v", err)
		return
	}
	if err := writeFileAtomic(filepath.Join(s.dir, "users.json"), data, 0o644); err != nil {
		log.Printf("[Place] Failed to write users.json: %v", err)
	}
}

func (s *Store) loadSnapshot() {
	if s.dir == "" {
		return
	}
	path := filepath.Join(s.dir, "state.gob.gz")
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		log.Printf("[Place] Failed to open snapshot: %v", err)
		return
	}
	defer gz.Close()

	var snap diskSnapshot
	if err := gob.NewDecoder(gz).Decode(&snap); err != nil {
		log.Printf("[Place] Failed to decode snapshot: %v", err)
		return
	}
	if snap.Version != snapshotVersion ||
		len(snap.Canvas) != Width*Height ||
		len(snap.LastPlaced) != Width*Height ||
		len(snap.Changes) != Width*Height ||
		len(snap.LastUser) != Width*Height {
		log.Printf("[Place] Ignoring incompatible snapshot")
		return
	}
	for _, v := range snap.Canvas {
		if int(v) >= len(Palette) {
			log.Printf("[Place] Ignoring snapshot with invalid color index")
			return
		}
	}
	for _, userIdx := range snap.LastUser {
		if int(userIdx) >= len(snap.UserIDs) && userIdx != 0 {
			log.Printf("[Place] Ignoring snapshot with invalid user reference")
			return
		}
	}

	s.canvas = snap.Canvas
	s.lastPlaced = snap.LastPlaced
	s.changes = snap.Changes
	s.lastUser = snap.LastUser
	s.userIDs = snap.UserIDs
	s.userIndex = make(map[string]uint32, len(s.userIDs))
	for i, id := range s.userIDs {
		s.userIndex[id] = uint32(i)
	}
	s.users = snap.Users
	if s.users == nil {
		s.users = make(map[string]*userStats)
	}
	for id := range s.users {
		s.userIndexLocked(id)
	}
	s.colorTotals = snap.ColorTotals
	s.first = snap.First
	s.last = snap.Last
	s.recent = snap.Recent
	s.revision = snap.Revision
	s.eventCount = snap.EventCount
	s.lastSnapshotRev = snap.Revision
	s.snapshotAt = snap.SavedAt
	s.eventsSinceSnapshot = 0
}

func (s *Store) replayEvents() {
	if s.dir == "" {
		return
	}
	files, err := filepath.Glob(filepath.Join(s.dir, "events-*.jsonl"))
	if err != nil {
		return
	}
	sort.Strings(files)

	for _, path := range files {
		if !s.snapshotAt.IsZero() {
			if month, ok := eventFileMonth(path); ok {
				if monthIndex(month) < monthIndex(s.snapshotAt) {
					continue
				}
			}
		}

		file, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 32*1024), 1<<20)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var event Event
			if err := json.Unmarshal(line, &event); err != nil {
				continue
			}
			if event.Revision != 0 && event.Revision <= s.revision {
				continue
			}
			if event.Revision == 0 {
				event.Revision = s.revision + 1
			}
			s.applyEventLocked(&event)
		}
		_ = file.Close()
	}
}

func (s *Store) openEventFile() {
	if s.dir == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.openEventFileLocked(); err != nil {
		log.Printf("[Place] Failed to open event log: %v", err)
	}
}

func (s *Store) openEventFileLocked() error {
	if s.dir == "" {
		return nil
	}
	month := s.now().UTC().Format("2006-01")
	if s.eventFile != nil && s.eventMonth == month {
		return nil
	}
	if s.eventFile != nil {
		_ = s.eventFile.Close()
		s.eventFile = nil
	}
	path := filepath.Join(s.dir, "events-"+month+".jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	s.eventFile = file
	s.eventMonth = month
	return nil
}

func (s *Store) appendEventLocked(event *Event) {
	if s.dir == "" {
		return
	}
	if err := s.openEventFileLocked(); err != nil {
		log.Printf("[Place] Failed to open event log: %v", err)
		return
	}
	data, err := json.Marshal(event)
	if err != nil {
		log.Printf("[Place] Failed to encode event: %v", err)
		return
	}
	data = append(data, '\n')
	if _, err := s.eventFile.Write(data); err != nil {
		log.Printf("[Place] Failed to append event: %v", err)
	}
}

func publicEvent(event *Event) *Event {
	if event == nil {
		return nil
	}
	copy := *event
	copy.IPHash = ""
	return &copy
}

func cleanName(raw string) (string, error) {
	var builder strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) {
			continue
		}
		builder.WriteRune(r)
	}
	name := strings.Join(strings.Fields(builder.String()), " ")
	if utf8.RuneCountInString(name) > 24 {
		return "", ErrNameTooLong
	}
	return name, nil
}

func eventFileMonth(path string) (time.Time, bool) {
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "events-") || !strings.HasSuffix(base, ".jsonl") {
		return time.Time{}, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(base, "events-"), ".jsonl")
	month, err := time.Parse("2006-01", raw)
	if err != nil {
		return time.Time{}, false
	}
	return month, true
}

func monthIndex(t time.Time) int {
	return t.Year()*12 + int(t.Month())
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows cannot rename over an existing file.
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			return err
		}
	}
	return nil
}
