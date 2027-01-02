package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pizza-son/internal/config"
)

const (
	ticketNameMaxChars        = 50
	ticketDescriptionMaxChars = 2000
	ticketTitlePreviewChars   = 60
	ticketBodyMaxBytes        = 16 << 10
	defaultTrelloAPIBaseURL   = "https://api.trello.com/1"
	ticketRateLimit           = 5
	ticketRateWindow          = 10 * time.Minute
)

var (
	trelloAPIBaseURL     = defaultTrelloAPIBaseURL
	trelloHTTPClient     = &http.Client{Timeout: 10 * time.Second}
	ticketConfigProvider = func() config.TrelloConfig {
		cfg := config.Current()
		if cfg == nil {
			return config.TrelloConfig{}
		}
		return cfg.Trello
	}
	ticketLimiter = newTicketRateLimiter(ticketRateLimit, ticketRateWindow)
)

type ticketRateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
	now    func() time.Time
}

func newTicketRateLimiter(limit int, window time.Duration) *ticketRateLimiter {
	return &ticketRateLimiter{
		hits:   make(map[string][]time.Time),
		limit:  limit,
		window: window,
		now:    time.Now,
	}
}

func (l *ticketRateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.window)
	hits := l.hits[key]
	active := hits[:0]
	for _, hit := range hits {
		if hit.After(cutoff) {
			active = append(active, hit)
		}
	}
	if len(active) >= l.limit {
		l.hits[key] = active
		return false, active[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(active, now)

	if len(l.hits) > 4096 {
		for ip, entries := range l.hits {
			if len(entries) == 0 || !entries[len(entries)-1].After(cutoff) {
				delete(l.hits, ip)
			}
		}
	}
	return true, 0
}

func writeTicketError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": code, "message": message})
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func trelloAPIURL(path string, query url.Values) string {
	return strings.TrimRight(trelloAPIBaseURL, "/") + path + "?" + query.Encode()
}

func findTrelloLabelID(ctx context.Context, cfg config.TrelloConfig, labelName string) string {
	listQuery := url.Values{}
	listQuery.Set("key", cfg.Key)
	listQuery.Set("token", cfg.Token)
	listQuery.Set("fields", "idBoard")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trelloAPIURL("/lists/"+url.PathEscape(cfg.ListID), listQuery), nil)
	if err != nil {
		return ""
	}
	resp, err := trelloHTTPClient.Do(req)
	if err != nil {
		return ""
	}
	var list struct {
		IDBoard string `json:"idBoard"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || decodeErr != nil || list.IDBoard == "" {
		return ""
	}

	labelQuery := url.Values{}
	labelQuery.Set("key", cfg.Key)
	labelQuery.Set("token", cfg.Token)
	labelQuery.Set("fields", "name")
	labelQuery.Set("limit", "1000")
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, trelloAPIURL("/boards/"+url.PathEscape(list.IDBoard)+"/labels", labelQuery), nil)
	if err != nil {
		return ""
	}
	resp, err = trelloHTTPClient.Do(req)
	if err != nil {
		return ""
	}
	var labels []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	decodeErr = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&labels)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || decodeErr != nil {
		return ""
	}
	for _, label := range labels {
		if strings.EqualFold(strings.TrimSpace(label.Name), labelName) {
			return label.ID
		}
	}
	return ""
}

func createTrelloCard(ctx context.Context, cfg config.TrelloConfig, title, description, labelID string) error {
	form := url.Values{}
	form.Set("key", cfg.Key)
	form.Set("token", cfg.Token)
	form.Set("idList", cfg.ListID)
	form.Set("name", title)
	form.Set("desc", description)
	if labelID != "" {
		form.Set("idLabels", labelID)
	}

	endpoint := strings.TrimRight(trelloAPIBaseURL, "/") + "/cards"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("could not build Trello request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := trelloHTTPClient.Do(req)
	if err != nil {
		return errors.New("Trello request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Trello returned status %d", resp.StatusCode)
	}
	return nil
}

// POST /api/tickets
func (ws *WebService) handleTicketSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeTicketError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST only")
		return
	}

	cfg := ticketConfigProvider()
	cfg.Key = strings.TrimSpace(cfg.Key)
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.ListID = strings.TrimSpace(cfg.ListID)
	if cfg.Key == "" || cfg.Token == "" || cfg.ListID == "" {
		writeTicketError(w, http.StatusServiceUnavailable, "tickets_disabled", "Ticket submission is currently unavailable.")
		return
	}

	ip := clientIP(r)
	if ip == "" {
		ip = "unknown"
	}
	if ok, retry := ticketLimiter.allow(ip); !ok {
		if retry > 0 {
			w.Header().Set("Retry-After", fmt.Sprintf("%d", int(math.Ceil(retry.Seconds()))))
		}
		writeTicketError(w, http.StatusTooManyRequests, "rate_limited", "Too many ticket submissions. Please try again later.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, ticketBodyMaxBytes)
	var req struct {
		Name        string `json:"name"`
		Type        string `json:"type"`
		Description string `json:"description"`
		Website     string `json:"website"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeTicketError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request is too large.")
			return
		}
		writeTicketError(w, http.StatusBadRequest, "invalid_request", "Invalid request body.")
		return
	}

	// Honeypot filled: pretend success without calling Trello.
	if strings.TrimSpace(req.Website) != "" {
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":      true,
			"message": "Ticket submitted successfully.",
		})
		return
	}

	name := strings.TrimSpace(req.Name)
	description := strings.TrimSpace(req.Description)
	ticketType := ""
	switch {
	case strings.EqualFold(strings.TrimSpace(req.Type), "Idea"):
		ticketType = "Idea"
	case strings.EqualFold(strings.TrimSpace(req.Type), "Issue"):
		ticketType = "Issue"
	}

	switch {
	case name == "":
		writeTicketError(w, http.StatusBadRequest, "invalid_name", "Name is required.")
		return
	case utf8.RuneCountInString(name) > ticketNameMaxChars:
		writeTicketError(w, http.StatusBadRequest, "invalid_name", "Name must be 50 characters or fewer.")
		return
	case ticketType == "":
		writeTicketError(w, http.StatusBadRequest, "invalid_type", "Type must be Idea or Issue.")
		return
	case description == "":
		writeTicketError(w, http.StatusBadRequest, "invalid_description", "Description is required.")
		return
	case utf8.RuneCountInString(description) > ticketDescriptionMaxChars:
		writeTicketError(w, http.StatusBadRequest, "invalid_description", "Description must be 2000 characters or fewer.")
		return
	}

	title := truncateRunes(description, ticketTitlePreviewChars)
	cardDescription := name + "\n\n" + description
	labelID := findTrelloLabelID(r.Context(), cfg, ticketType)
	if err := createTrelloCard(r.Context(), cfg, title, cardDescription, labelID); err != nil {
		// Do not log the request or configuration values; they include Trello credentials.
		log.Printf("[Tickets] Trello card creation failed")
		writeTicketError(w, http.StatusBadGateway, "trello_failed", "Could not submit ticket. Please try again later.")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":      true,
		"message": "Ticket submitted successfully.",
	})
}
