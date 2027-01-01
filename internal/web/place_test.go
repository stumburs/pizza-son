package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"pizza-son/internal/place"
	"pizza-son/internal/storage"
	"strings"
	"testing"
	"time"
)

func setupPlaceStore(t *testing.T) *place.Store {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "pizza-son.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := place.NewStore(db)
	t.Cleanup(func() {
		store.Close()
		_ = db.Close()
	})

	old := placeStoreProvider
	placeStoreProvider = func() *place.Store { return store }
	t.Cleanup(func() { placeStoreProvider = old })
	return store
}

func TestPlaceMeIssuesCookie(t *testing.T) {
	setupPlaceStore(t)
	ws := &WebService{}

	rec := httptest.NewRecorder()
	ws.handlePlaceMe(rec, httptest.NewRequest(http.MethodGet, "/api/place/me", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != placeCookieName || !cookies[0].HttpOnly {
		t.Fatalf("missing cookie: %+v", cookies)
	}
	if !validPlaceCookie(cookies[0].Value) {
		t.Fatalf("invalid cookie value %q", cookies[0].Value)
	}

	var body struct {
		User    place.UserInfo `json:"user"`
		Palette []place.Color  `json:"palette"`
		Canvas  struct {
			Width    int `json:"width"`
			Height   int `json:"height"`
			Revision uint64
		} `json:"canvas"`
		CooldownMS int64 `json:"cooldown_ms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.User.ID == "" {
		t.Error("missing public user id")
	}
	if len(body.Palette) != len(place.Palette) {
		t.Errorf("palette length = %d, want %d", len(body.Palette), len(place.Palette))
	}
	if body.Canvas.Width != place.Width || body.Canvas.Height != place.Height {
		t.Errorf("canvas = %+v", body.Canvas)
	}
	if body.CooldownMS != place.Cooldown.Milliseconds() {
		t.Errorf("cooldown = %d", body.CooldownMS)
	}
}

func TestPlacePixelAndCooldown(t *testing.T) {
	store := setupPlaceStore(t)
	ws := &WebService{}

	rec := httptest.NewRecorder()
	ws.handlePlaceMe(rec, httptest.NewRequest(http.MethodGet, "/api/place/me", nil))
	cookie := rec.Result().Cookies()[0]

	body, _ := json.Marshal(map[string]int{"x": 12, "y": 34, "color": 5})
	req := httptest.NewRequest(http.MethodPost, "/api/place/pixel", bytes.NewReader(body))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	ws.handlePlacePixel(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("place status = %d: %s", rec.Code, rec.Body.String())
	}

	var placed struct {
		Event place.Event `json:"event"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &placed); err != nil {
		t.Fatalf("decode place: %v", err)
	}
	if placed.Event.X != 12 || placed.Event.Y != 34 || placed.Event.Color != 5 {
		t.Errorf("event = %+v", placed.Event)
	}
	if placed.Event.IPHash != "" {
		t.Error("IP hash leaked in HTTP response")
	}

	req = httptest.NewRequest(http.MethodPost, "/api/place/pixel", bytes.NewReader(body))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	ws.handlePlacePixel(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown status = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After header")
	}
	var cooldown struct {
		Error         string `json:"error"`
		NextPlaceAtMS int64  `json:"next_place_at_ms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cooldown); err != nil {
		t.Fatalf("decode cooldown: %v", err)
	}
	if cooldown.Error != "cooldown" || cooldown.NextPlaceAtMS == 0 {
		t.Errorf("cooldown body = %+v", cooldown)
	}

	if got := store.Revision(); got != 1 {
		t.Errorf("store revision = %d, want 1", got)
	}
}

func TestPlaceName(t *testing.T) {
	store := setupPlaceStore(t)
	ws := &WebService{}

	rec := httptest.NewRecorder()
	ws.handlePlaceMe(rec, httptest.NewRequest(http.MethodGet, "/api/place/me", nil))
	cookie := rec.Result().Cookies()[0]

	body, _ := json.Marshal(map[string]string{"name": "Alice"})
	req := httptest.NewRequest(http.MethodPost, "/api/place/name", bytes.NewReader(body))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	ws.handlePlaceName(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("name status = %d: %s", rec.Code, rec.Body.String())
	}

	var response struct {
		User place.UserInfo `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.User.Name != "Alice" {
		t.Errorf("name = %q", response.User.Name)
	}
	if got := store.Name(response.User.ID); got != "Alice" {
		t.Errorf("stored name = %q", got)
	}
}

func TestPlaceCanvasAndStats(t *testing.T) {
	store := setupPlaceStore(t)
	ws := &WebService{}

	rec := httptest.NewRecorder()
	ws.handlePlaceMe(rec, httptest.NewRequest(http.MethodGet, "/api/place/me", nil))
	cookie := rec.Result().Cookies()[0]

	body, _ := json.Marshal(map[string]int{"x": 1, "y": 2, "color": 9})
	req := httptest.NewRequest(http.MethodPost, "/api/place/pixel", bytes.NewReader(body))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	ws.handlePlacePixel(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("place status = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	ws.handlePlaceCanvas(rec, httptest.NewRequest(http.MethodGet, "/api/place/canvas.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("canvas status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Place-Revision"); got != "1" {
		t.Errorf("revision = %q, want 1", got)
	}
	if _, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
		t.Fatalf("decode png: %v", err)
	}

	rec = httptest.NewRecorder()
	ws.handlePlaceStats(rec, httptest.NewRequest(http.MethodGet, "/api/place/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d", rec.Code)
	}
	var stats place.Stats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.TotalPlacements != store.Stats().TotalPlacements || stats.TotalPlacements != 1 {
		t.Errorf("stats total = %d", stats.TotalPlacements)
	}
}

func TestPlaceStreamHelloAndPixel(t *testing.T) {
	store := setupPlaceStore(t)
	ws := &WebService{}
	server := httptest.NewServer(http.HandlerFunc(ws.handlePlaceStream))
	defer server.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer response.Body.Close()

	if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("Content-Type = %q", got)
	}

	scanner := bufio.NewScanner(response.Body)
	hello := readSSEMessage(t, scanner)
	if hello.Type != "hello" {
		t.Fatalf("first message type = %q", hello.Type)
	}

	if _, _, err := store.AddPixel("anon-stream", "", 3, 4, 7); err != nil {
		t.Fatalf("AddPixel: %v", err)
	}
	pixel := readSSEMessage(t, scanner)
	if pixel.Type != "pixel" || pixel.Event == nil || pixel.Event.X != 3 || pixel.Event.Y != 4 {
		t.Fatalf("pixel message = %+v", pixel)
	}
}

func readSSEMessage(t *testing.T, scanner *bufio.Scanner) place.StreamMessage {
	t.Helper()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var message place.StreamMessage
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &message); err != nil {
			t.Fatalf("decode sse: %v", err)
		}
		return message
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read sse: %v", err)
	}
	t.Fatal("stream ended before a message arrived")
	return place.StreamMessage{}
}

func TestClientIP(t *testing.T) {
	t.Setenv("PIZZA_SON_TRUST_PROXY", "")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	if got := clientIP(req); got != "203.0.113.9" {
		t.Errorf("private proxy ip = %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.7:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := clientIP(req); got != "198.51.100.7" {
		t.Errorf("direct ip = %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("CF-Connecting-IP", "203.0.113.10")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := clientIP(req); got != "203.0.113.10" {
		t.Errorf("cloudflare ip = %q", got)
	}
}
