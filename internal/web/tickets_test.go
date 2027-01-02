package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pizza-son/internal/config"
)

type recordedTrelloCard struct {
	key    string
	token  string
	listID string
	name   string
	desc   string
	labels string
}

func setupTicketTest(t *testing.T, status int, cfg config.TrelloConfig) *[]*recordedTrelloCard {
	t.Helper()
	cards := make([]*recordedTrelloCard, 0, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/lists/list-123":
			_, _ = w.Write([]byte(`{"idBoard":"board-1"}`))
			return
		case r.Method == http.MethodGet && r.URL.Path == "/boards/board-1/labels":
			_, _ = w.Write([]byte(`[{"id":"label-idea","name":"Idea"},{"id":"label-issue","name":"Issue"}]`))
			return
		case r.Method == http.MethodPost && r.URL.Path == "/cards":
		default:
			http.Error(w, "bad route", http.StatusNotFound)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		cards = append(cards, &recordedTrelloCard{
			key:    r.PostForm.Get("key"),
			token:  r.PostForm.Get("token"),
			listID: r.PostForm.Get("idList"),
			name:   r.PostForm.Get("name"),
			desc:   r.PostForm.Get("desc"),
			labels: r.PostForm.Get("idLabels"),
		})
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"id":"card-1"}`))
	}))
	t.Cleanup(server.Close)

	oldURL := trelloAPIBaseURL
	oldClient := trelloHTTPClient
	oldConfig := ticketConfigProvider
	oldLimiter := ticketLimiter
	trelloAPIBaseURL = server.URL
	trelloHTTPClient = server.Client()
	ticketConfigProvider = func() config.TrelloConfig { return cfg }
	ticketLimiter = newTicketRateLimiter(100, time.Minute)
	t.Cleanup(func() {
		trelloAPIBaseURL = oldURL
		trelloHTTPClient = oldClient
		ticketConfigProvider = oldConfig
		ticketLimiter = oldLimiter
	})
	return &cards
}

func postTicketJSON(t *testing.T, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.10:1234"
	rec := httptest.NewRecorder()
	(&WebService{}).handleTicketSubmit(rec, req)
	return rec
}

func validTrelloConfig() config.TrelloConfig {
	return config.TrelloConfig{Key: "test-key", Token: "test-token", ListID: "list-123"}
}

func TestTicketSubmitSuccess(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	longDescription := strings.Repeat("é", 70)
	rec := postTicketJSON(t, map[string]any{
		"name":        "Alice",
		"type":        "Idea",
		"description": longDescription,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(*cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(*cards))
	}
	card := (*cards)[0]
	if card.key != "test-key" || card.token != "test-token" || card.listID != "list-123" {
		t.Errorf("trello credentials/list = %+v", card)
	}
	wantTitle := strings.Repeat("é", 60)
	if card.name != wantTitle {
		t.Errorf("card title = %q, want %q", card.name, wantTitle)
	}
	if card.desc != "Alice\n\n"+longDescription {
		t.Errorf("card desc = %q", card.desc)
	}
	if card.labels != "label-idea" {
		t.Errorf("card labels = %q, want label-idea", card.labels)
	}
	responseText := rec.Body.String()
	for _, secret := range []string{"test-key", "test-token", "list-123"} {
		if strings.Contains(responseText, secret) {
			t.Errorf("response leaked %q: %s", secret, responseText)
		}
	}
}

func TestTicketSubmitIssueLabel(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	rec := postTicketJSON(t, map[string]any{
		"name":        "Bob",
		"type":        "Issue",
		"description": "something is broken",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(*cards) != 1 || (*cards)[0].labels != "label-issue" {
		t.Fatalf("cards = %+v, want label-issue", *cards)
	}
}

func TestTicketSubmitValidation(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	tests := []struct {
		name    string
		payload map[string]any
		status  int
	}{
		{"missing name", map[string]any{"name": " ", "type": "Idea", "description": "text"}, http.StatusBadRequest},
		{"long name", map[string]any{"name": strings.Repeat("a", 51), "type": "Idea", "description": "text"}, http.StatusBadRequest},
		{"bad type", map[string]any{"name": "Alice", "type": "Other", "description": "text"}, http.StatusBadRequest},
		{"missing description", map[string]any{"name": "Alice", "type": "Issue", "description": "  "}, http.StatusBadRequest},
		{"long description", map[string]any{"name": "Alice", "type": "Issue", "description": strings.Repeat("a", 2001)}, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postTicketJSON(t, tt.payload)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body.String())
			}
		})
	}
	if len(*cards) != 0 {
		t.Fatalf("invalid submissions called Trello %d times", len(*cards))
	}
}

func TestTicketSubmitHoneypot(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	rec := postTicketJSON(t, map[string]any{
		"name":        "Alice",
		"type":        "Issue",
		"description": "something broke",
		"website":     "http://spam.example",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(*cards) != 0 {
		t.Fatalf("honeypot submission called Trello %d times", len(*cards))
	}
}

func TestTicketSubmitDisabled(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, config.TrelloConfig{Key: "test-key"})
	rec := postTicketJSON(t, map[string]any{
		"name":        "Alice",
		"type":        "Issue",
		"description": "something broke",
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if len(*cards) != 0 {
		t.Fatalf("disabled submission called Trello %d times", len(*cards))
	}
}

func TestTicketSubmitRateLimit(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	ticketLimiter = newTicketRateLimiter(1, time.Minute)
	payload := map[string]any{"name": "Alice", "type": "Issue", "description": "something broke"}
	if rec := postTicketJSON(t, payload); rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d: %s", rec.Code, rec.Body.String())
	}
	rec := postTicketJSON(t, payload)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header missing")
	}
	if len(*cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(*cards))
	}
}

func TestTicketSubmitBodyLimit(t *testing.T) {
	cards := setupTicketTest(t, http.StatusOK, validTrelloConfig())
	body := `{"name":"Alice","type":"Issue","description":"` + strings.Repeat("a", ticketBodyMaxBytes+100) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/tickets", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.11:1234"
	rec := httptest.NewRecorder()
	(&WebService{}).handleTicketSubmit(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413: %s", rec.Code, rec.Body.String())
	}
	if len(*cards) != 0 {
		t.Fatalf("oversized submission called Trello %d times", len(*cards))
	}
}

func TestTicketSubmitTrelloFailure(t *testing.T) {
	setupTicketTest(t, http.StatusInternalServerError, validTrelloConfig())
	rec := postTicketJSON(t, map[string]any{
		"name":        "Alice",
		"type":        "Issue",
		"description": "something broke",
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["message"] == "" {
		t.Errorf("missing error message: %v", payload)
	}
}

func TestTicketMethodNotAllowed(t *testing.T) {
	setupTicketTest(t, http.StatusOK, validTrelloConfig())
	rec := httptest.NewRecorder()
	(&WebService{}).handleTicketSubmit(rec, httptest.NewRequest(http.MethodGet, "/api/tickets", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
