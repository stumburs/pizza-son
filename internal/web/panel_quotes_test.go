package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"pizza-son/internal/services"
	"testing"
	"time"
)

func setupPanelQuoteService(t *testing.T) *services.QuoteService {
	t.Helper()
	old := services.QuoteServiceInstance
	services.NewQuoteService()
	t.Cleanup(func() { services.QuoteServiceInstance = old })
	service := services.QuoteServiceInstance
	for _, quote := range []struct {
		text, addedBy, date string
	}{
		{"first", "alice", "2026-01-01"},
		{"second", "bob", "2026-01-02"},
		{"third", "carol", "2026-01-03"},
	} {
		if _, err := service.AddDetailed("alpha", quote.text, quote.addedBy, quote.date); err != nil {
			t.Fatal(err)
		}
	}
	return service
}

func getPanelQuotes(t *testing.T, ws *WebService, session *panelSession, channel string) panelQuotesResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/panel/quotes?channel="+channel, nil)
	ws.handlePanelQuotes(rec, req, session)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET quotes status = %d: %s", rec.Code, rec.Body.String())
	}
	var response panelQuotesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestPanelQuotesList(t *testing.T) {
	setupPanelQuoteService(t)
	ws := &WebService{}
	session := panelTestSession("alpha")

	response := getPanelQuotes(t, ws, session, "alpha")
	if response.Channel != "alpha" || response.Count != 3 || len(response.Quotes) != 3 {
		t.Fatalf("response = %+v", response)
	}
	if response.Quotes[0].Number != 1 || response.Quotes[0].Text != "first" || response.Quotes[0].AddedBy != "alice" || response.Quotes[0].CreatedAt != "2026-01-01" {
		t.Errorf("first quote = %+v", response.Quotes[0])
	}
	if response.Quotes[2].Number != 3 || response.Quotes[2].Text != "third" {
		t.Errorf("third quote = %+v", response.Quotes[2])
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/panel/quotes?channel=other", nil)
	ws.handlePanelQuotes(rec, req, session)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("foreign channel status = %d, want 400", rec.Code)
	}
}

func TestPanelQuotesAdd(t *testing.T) {
	setupPanelQuoteService(t)
	ws := &WebService{}
	session := panelTestSession("alpha")

	rec := postPanelJSON(t, ws.handlePanelQuotesAdd, session, "/api/panel/quotes/add", map[string]any{
		"channel":    "alpha",
		"text":       " fourth ",
		"added_by":   " dave ",
		"created_at": "2026-01-04",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var added panelQuoteItem
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	if added.Number != 4 || added.Text != "fourth" || added.AddedBy != "dave" || added.CreatedAt != "2026-01-04" {
		t.Errorf("added = %+v", added)
	}

	// Empty created_at defaults to today's date.
	rec = postPanelJSON(t, ws.handlePanelQuotesAdd, session, "/api/panel/quotes/add", map[string]any{
		"channel": "alpha", "text": "fifth", "added_by": "erin",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("default date status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	if added.Number != 5 || added.CreatedAt != time.Now().Format("2006-01-02") {
		t.Errorf("default date item = %+v", added)
	}

	response := getPanelQuotes(t, ws, session, "alpha")
	if response.Count != 5 || response.Quotes[3].Text != "fourth" || response.Quotes[4].Text != "fifth" {
		t.Errorf("quotes after add = %+v", response)
	}
}

func TestPanelQuotesUpdate(t *testing.T) {
	setupPanelQuoteService(t)
	ws := &WebService{}
	session := panelTestSession("alpha")

	rec := postPanelJSON(t, ws.handlePanelQuotesUpdate, session, "/api/panel/quotes/update", map[string]any{
		"channel":    "alpha",
		"number":     2,
		"text":       "second edited",
		"added_by":   "bobby",
		"created_at": "2026-02-02",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var updated panelQuoteItem
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Number != 2 || updated.Text != "second edited" || updated.AddedBy != "bobby" || updated.CreatedAt != "2026-02-02" {
		t.Errorf("updated = %+v", updated)
	}

	// Partial update keeps omitted fields.
	rec = postPanelJSON(t, ws.handlePanelQuotesUpdate, session, "/api/panel/quotes/update", map[string]any{
		"channel": "alpha", "number": 2, "text": "second again",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("partial update status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Text != "second again" || updated.AddedBy != "bobby" || updated.CreatedAt != "2026-02-02" {
		t.Errorf("partially updated = %+v", updated)
	}

	rec = postPanelJSON(t, ws.handlePanelQuotesUpdate, session, "/api/panel/quotes/update", map[string]any{
		"channel": "alpha", "number": 99, "text": "missing",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing quote status = %d, want 400", rec.Code)
	}
}

func TestPanelQuotesDelete(t *testing.T) {
	setupPanelQuoteService(t)
	ws := &WebService{}
	session := panelTestSession("alpha")

	rec := postPanelJSON(t, ws.handlePanelQuotesDelete, session, "/api/panel/quotes/delete", map[string]any{
		"channel": "alpha",
		"number":  2,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["removed"] != 1 || response["remaining"] != 2 {
		t.Errorf("delete response = %+v", response)
	}

	quotes := getPanelQuotes(t, ws, session, "alpha")
	if quotes.Count != 2 || quotes.Quotes[0].Text != "first" || quotes.Quotes[1].Text != "third" || quotes.Quotes[1].Number != 2 {
		t.Errorf("quotes after delete = %+v", quotes)
	}

	rec = postPanelJSON(t, ws.handlePanelQuotesDelete, session, "/api/panel/quotes/delete", map[string]any{
		"channel": "alpha", "number": 99,
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing quote delete status = %d, want 400", rec.Code)
	}
}

func TestPanelQuotesReorder(t *testing.T) {
	setupPanelQuoteService(t)
	ws := &WebService{}
	session := panelTestSession("alpha")

	rec := postPanelJSON(t, ws.handlePanelQuotesReorder, session, "/api/panel/quotes/reorder", map[string]any{
		"channel": "alpha",
		"order":   []int{3, 1, 2},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response panelQuotesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Count != 3 || response.Quotes[0].Text != "third" || response.Quotes[1].Text != "first" || response.Quotes[2].Text != "second" {
		t.Errorf("reorder response = %+v", response)
	}

	rec = postPanelJSON(t, ws.handlePanelQuotesReorder, session, "/api/panel/quotes/reorder", map[string]any{
		"channel": "alpha", "order": []int{1, 1, 2},
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid order status = %d, want 400", rec.Code)
	}
	quotes := getPanelQuotes(t, ws, session, "alpha")
	if quotes.Quotes[0].Text != "third" || quotes.Quotes[2].Text != "second" {
		t.Errorf("invalid reorder changed order: %+v", quotes)
	}
}
