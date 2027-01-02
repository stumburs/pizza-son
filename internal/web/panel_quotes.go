package web

import (
	"encoding/json"
	"net/http"
	"pizza-son/internal/services"
	"strings"
	"time"
)

type panelQuoteItem struct {
	Number    int    `json:"number"`
	Text      string `json:"text"`
	AddedBy   string `json:"added_by"`
	CreatedAt string `json:"created_at"`
}

type panelQuotesResponse struct {
	Channel string           `json:"channel"`
	Count   int              `json:"count"`
	Quotes  []panelQuoteItem `json:"quotes"`
}

func panelQuoteItems(quotes []services.Quote) []panelQuoteItem {
	items := make([]panelQuoteItem, 0, len(quotes))
	for i, quote := range quotes {
		items = append(items, panelQuoteItem{
			Number:    i + 1,
			Text:      quote.Text,
			AddedBy:   quote.AddedBy,
			CreatedAt: quote.CreatedAt,
		})
	}
	return items
}

func requireQuoteService(w http.ResponseWriter) *services.QuoteService {
	if services.QuoteServiceInstance == nil {
		http.Error(w, "Quote service not available", http.StatusInternalServerError)
		return nil
	}
	return services.QuoteServiceInstance
}

// GET /api/panel/quotes?channel=<channel>
func (ws *WebService) handlePanelQuotes(w http.ResponseWriter, r *http.Request, s *panelSession) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	channel, ok := panelChannelFromQuery(w, r, s)
	if !ok {
		return
	}
	service := requireQuoteService(w)
	if service == nil {
		return
	}
	quotes, err := service.Quotes(channel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(panelQuotesResponse{
		Channel: channel,
		Count:   len(quotes),
		Quotes:  panelQuoteItems(quotes),
	})
}

type panelQuoteAddRequest struct {
	Channel   string `json:"channel"`
	Text      string `json:"text"`
	AddedBy   string `json:"added_by"`
	CreatedAt string `json:"created_at"`
}

// POST /api/panel/quotes/add
func (ws *WebService) handlePanelQuotesAdd(w http.ResponseWriter, r *http.Request, s *panelSession) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req panelQuoteAddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" || !contains(s.Channels, channel) {
		http.Error(w, "Invalid channel", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		http.Error(w, "Missing quote text", http.StatusBadRequest)
		return
	}
	createdAt := strings.TrimSpace(req.CreatedAt)
	if createdAt == "" {
		createdAt = time.Now().Format("2006-01-02")
	}
	service := requireQuoteService(w)
	if service == nil {
		return
	}
	number, err := service.AddDetailed(channel, text, strings.TrimSpace(req.AddedBy), createdAt)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(panelQuoteItem{
		Number:    number,
		Text:      text,
		AddedBy:   strings.TrimSpace(req.AddedBy),
		CreatedAt: createdAt,
	})
}

type panelQuoteUpdateRequest struct {
	Channel   string  `json:"channel"`
	Number    int     `json:"number"`
	Text      *string `json:"text"`
	AddedBy   *string `json:"added_by"`
	CreatedAt *string `json:"created_at"`
}

// POST /api/panel/quotes/update
func (ws *WebService) handlePanelQuotesUpdate(w http.ResponseWriter, r *http.Request, s *panelSession) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req panelQuoteUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" || !contains(s.Channels, channel) {
		http.Error(w, "Invalid channel", http.StatusBadRequest)
		return
	}
	service := requireQuoteService(w)
	if service == nil {
		return
	}
	quotes, err := service.Quotes(channel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if req.Number < 1 || req.Number > len(quotes) {
		http.Error(w, "Quote not found", http.StatusBadRequest)
		return
	}
	current := quotes[req.Number-1]
	text := current.Text
	if req.Text != nil {
		text = strings.TrimSpace(*req.Text)
		if text == "" {
			http.Error(w, "Missing quote text", http.StatusBadRequest)
			return
		}
	}
	addedBy := current.AddedBy
	if req.AddedBy != nil {
		addedBy = strings.TrimSpace(*req.AddedBy)
	}
	createdAt := current.CreatedAt
	if req.CreatedAt != nil {
		createdAt = strings.TrimSpace(*req.CreatedAt)
	}
	updated, err := service.UpdateQuote(channel, req.Number, text, addedBy, createdAt)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(panelQuoteItem{
		Number:    req.Number,
		Text:      updated.Text,
		AddedBy:   updated.AddedBy,
		CreatedAt: updated.CreatedAt,
	})
}

type panelQuoteDeleteRequest struct {
	Channel string `json:"channel"`
	Number  int    `json:"number"`
}

// POST /api/panel/quotes/delete
func (ws *WebService) handlePanelQuotesDelete(w http.ResponseWriter, r *http.Request, s *panelSession) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req panelQuoteDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" || !contains(s.Channels, channel) {
		http.Error(w, "Invalid channel", http.StatusBadRequest)
		return
	}
	service := requireQuoteService(w)
	if service == nil {
		return
	}
	remaining, err := service.DeleteQuote(channel, req.Number)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{
		"removed":   1,
		"remaining": remaining,
	})
}

type panelQuotesReorderRequest struct {
	Channel string `json:"channel"`
	Order   []int  `json:"order"`
}

// POST /api/panel/quotes/reorder
func (ws *WebService) handlePanelQuotesReorder(w http.ResponseWriter, r *http.Request, s *panelSession) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req panelQuotesReorderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" || !contains(s.Channels, channel) {
		http.Error(w, "Invalid channel", http.StatusBadRequest)
		return
	}
	service := requireQuoteService(w)
	if service == nil {
		return
	}
	quotes, err := service.ReorderQuotes(channel, req.Order)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(panelQuotesResponse{
		Channel: channel,
		Count:   len(quotes),
		Quotes:  panelQuoteItems(quotes),
	})
}
