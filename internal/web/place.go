package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"pizza-son/internal/place"
)

const (
	placeCookieName = "pizza_place_id"
	placeCookieAge  = 2 * 365 * 24 * 60 * 60
)

// placeStoreProvider is a seam for tests. Production always uses the lazily
// constructed process-wide store.
var placeStoreProvider = func() *place.Store { return place.GetStore() }

func getPlaceStore() *place.Store {
	return placeStoreProvider()
}

// GET /api/place/me
func (ws *WebService) handlePlaceMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET only")
		return
	}

	userID := placeUserID(w, r)
	store := getPlaceStore()
	info := store.UserInfo(userID)

	writeJSON(w, http.StatusOK, map[string]any{
		"user":             info,
		"palette":          place.Palette,
		"canvas":           map[string]any{"width": place.Width, "height": place.Height, "revision": store.Revision()},
		"cooldown_ms":      place.Cooldown.Milliseconds(),
		"server_time_ms":   store.Now().UnixMilli(),
		"next_place_at_ms": info.NextPlaceAtMS,
	})
}

// POST /api/place/name
func (ws *WebService) handlePlaceName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST only")
		return
	}

	userID := placeUserID(w, r)
	var req struct {
		Name string `json:"name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePlaceError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}

	store := getPlaceStore()
	if _, err := store.SetName(userID, req.Name); err != nil {
		writePlaceError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user":           store.UserInfo(userID),
		"server_time_ms": store.Now().UnixMilli(),
	})
}

// POST /api/place/pixel
func (ws *WebService) handlePlacePixel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST only")
		return
	}

	userID := placeUserID(w, r)
	var req struct {
		X     int `json:"x"`
		Y     int `json:"y"`
		Color int `json:"color"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePlaceError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}

	store := getPlaceStore()
	event, next, err := store.AddPixel(userID, store.HashIP(clientIP(r)), req.X, req.Y, req.Color)
	if err != nil {
		var cooldown *place.CooldownError
		if errors.As(err, &cooldown) {
			retry := time.Until(cooldown.Next)
			if retry < 0 {
				retry = 0
			}
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":            "cooldown",
				"message":          "wait before placing another pixel",
				"next_place_at_ms": cooldown.Next.UnixMilli(),
				"server_time_ms":   store.Now().UnixMilli(),
				"retry_after_ms":   retry.Milliseconds(),
			})
			return
		}
		writePlaceError(w, http.StatusBadRequest, "invalid_pixel", err.Error())
		return
	}

	event.IPHash = ""
	writeJSON(w, http.StatusCreated, map[string]any{
		"event":            event,
		"revision":         event.Revision,
		"next_place_at_ms": next.UnixMilli(),
		"server_time_ms":   store.Now().UnixMilli(),
	})
}

// GET /api/place/stats
func (ws *WebService) handlePlaceStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET only")
		return
	}
	writeJSON(w, http.StatusOK, getPlaceStore().Stats())
}

// GET /api/place/canvas.png
func (ws *WebService) handlePlaceCanvas(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET only")
		return
	}

	data, revision, err := getPlaceStore().CanvasPNG()
	if err != nil {
		writePlaceError(w, http.StatusInternalServerError, "canvas_error", "failed to render canvas")
		return
	}

	etag := fmt.Sprintf(`W/"place-%d"`, revision)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Place-Revision", strconv.FormatUint(revision, 10))
	w.Header().Set("Access-Control-Expose-Headers", "X-Place-Revision, ETag")

	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(data)
}

// GET /api/place/stream (server-sent events)
func (ws *WebService) handlePlaceStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET only")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writePlaceError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	store := getPlaceStore()
	userID := placeUserID(w, r)
	info := store.UserInfo(userID)
	channel, revision, unsubscribe := store.Subscribe()
	defer unsubscribe()

	if !writeSSE(w, flusher, place.StreamMessage{
		Type:          "hello",
		Revision:      revision,
		ServerTimeMS:  store.Now().UnixMilli(),
		NextPlaceAtMS: info.NextPlaceAtMS,
	}) {
		return
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case message, ok := <-channel:
			if !ok {
				return
			}
			if !writeSSE(w, flusher, message) {
				return
			}
		}
	}
}

func writeSSE(w io.Writer, flusher http.Flusher, message place.StreamMessage) bool {
	data, err := json.Marshal(message)
	if err != nil {
		return true
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writePlaceError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": code, "message": message})
}

// placeUserID returns the public id derived from the visitor's secret cookie,
// issuing a new cookie when needed.
func placeUserID(w http.ResponseWriter, r *http.Request) string {
	if cookie, err := r.Cookie(placeCookieName); err == nil && validPlaceCookie(cookie.Value) {
		return place.PublicID(cookie.Value)
	}

	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		raw = []byte(fmt.Sprintf("%d", time.Now().UnixNano()))
	}
	value := hex.EncodeToString(raw)
	if len(value) < 32 {
		value = strings.Repeat("0", 32-len(value)) + value
	}
	if len(value) > 32 {
		value = value[:32]
	}

	http.SetCookie(w, &http.Cookie{
		Name:     placeCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   placeCookieAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secureRequest(r),
	})
	return place.PublicID(value)
}

func validPlaceCookie(value string) bool {
	if len(value) != 32 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// clientIP uses proxy headers only when the direct peer is the local reverse
// proxy. Set PIZZA_SON_TRUST_PROXY=1 to trust headers from any peer.
func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if parsed, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")

	if trustProxyPeer(host) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			for _, part := range strings.Split(forwarded, ",") {
				if ip := strings.TrimSpace(part); ip != "" {
					return ip
				}
			}
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
	}
	return host
}

func trustProxyPeer(host string) bool {
	if os.Getenv("PIZZA_SON_TRUST_PROXY") != "" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
