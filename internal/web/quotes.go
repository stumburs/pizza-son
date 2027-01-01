package web

import (
	"encoding/json"
	"html"
	"net/http"
	"pizza-son/internal/services"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type QuoteItem struct {
	Number    int    `json:"number"`
	Text      string `json:"text"`
	HTML      string `json:"html"`
	AddedBy   string `json:"added_by"`
	CreatedAt string `json:"created_at"`
}

type QuoteChannel struct {
	Name   string      `json:"name"`
	Count  int         `json:"count"`
	Quotes []QuoteItem `json:"quotes"`
}

type QuotesResponse struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Total       int            `json:"total"`
	Channels    []QuoteChannel `json:"channels"`
}

// GET /api/quotes
//
// Quotes and emotes come from the SQLite-backed services so the public page
// picks up new entries as soon as it refreshes.
func (ws *WebService) handleQuotes(w http.ResponseWriter, r *http.Request) {
	quotes := map[string][]services.Quote{}
	if services.QuoteServiceInstance != nil {
		quotes = services.QuoteServiceInstance.AllQuoteChannels()
	}
	emotes := map[string][]services.SevenTVEmote{}
	if services.SevenTVServiceInstance != nil {
		emotes = services.SevenTVServiceInstance.AllEmotes()
	}
	response := buildQuotesResponse(quotes, emotes, time.Now())

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(response)
}

func buildQuotesResponse(quotesByChannel map[string][]services.Quote, emotesByChannel map[string][]services.SevenTVEmote, now time.Time) QuotesResponse {
	response := QuotesResponse{
		GeneratedAt: now,
		Channels:    []QuoteChannel{},
	}

	for rawChannel, quotes := range quotesByChannel {
		channel := strings.ToLower(rawChannel)
		if channel == "" || services.IsDiscordChannel(channel) {
			continue
		}

		emotes := emotesByChannel[channel]
		if emotes == nil {
			emotes = emotesByChannel[rawChannel]
		}
		items := make([]QuoteItem, 0, len(quotes))
		for i, quote := range quotes {
			items = append(items, QuoteItem{
				Number:    i + 1,
				Text:      quote.Text,
				HTML:      renderQuoteHTML(quote.Text, emotes),
				AddedBy:   quote.AddedBy,
				CreatedAt: quote.CreatedAt,
			})
		}

		response.Channels = append(response.Channels, QuoteChannel{
			Name:   channel,
			Count:  len(items),
			Quotes: items,
		})
		response.Total += len(items)
	}

	sort.Slice(response.Channels, func(i, j int) bool {
		if response.Channels[i].Count != response.Channels[j].Count {
			return response.Channels[i].Count > response.Channels[j].Count
		}
		return response.Channels[i].Name < response.Channels[j].Name
	})

	return response
}

// renderQuoteHTML escapes the quote and swaps whole-word 7TV emote names for
// images. The server does this so quote text is never injected as raw HTML.
func renderQuoteHTML(text string, emotes []services.SevenTVEmote) string {
	if text == "" {
		return ""
	}

	unique := make(map[string]string, len(emotes))
	for _, e := range emotes {
		if e.Name == "" || e.ID == "" {
			continue
		}
		if _, exists := unique[e.Name]; exists {
			continue
		}
		unique[e.Name] = e.ID
	}

	if len(unique) == 0 {
		return html.EscapeString(text)
	}

	names := make([]string, 0, len(unique))
	for name := range unique {
		names = append(names, name)
	}
	// Longest name first so overlapping names (BLA / BLALOO) resolve to the
	// more specific emote.
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) > len(names[j])
		}
		return names[i] < names[j]
	})

	var b strings.Builder
	b.Grow(len(text) + 64)

	for i := 0; i < len(text); {
		matched := false
		for _, name := range names {
			if !strings.HasPrefix(text[i:], name) {
				continue
			}
			end := i + len(name)
			if !isWordBoundary(text, i, end) {
				continue
			}

			escaped := html.EscapeString(name)
			b.WriteString(`<img class="emote" src="https://cdn.7tv.app/emote/`)
			b.WriteString(html.EscapeString(unique[name]))
			b.WriteString(`/2x.webp" alt="`)
			b.WriteString(escaped)
			b.WriteString(`" title="`)
			b.WriteString(escaped)
			b.WriteString(`" loading="lazy">`)

			i = end
			matched = true
			break
		}
		if matched {
			continue
		}

		r, size := utf8.DecodeRuneInString(text[i:])
		b.WriteString(html.EscapeString(string(r)))
		i += size
	}

	return b.String()
}

// isWordBoundary mirrors the \b behaviour used by the old markdown generator:
// an emote only matches when it is not glued to an ASCII word character.
func isWordBoundary(text string, start, end int) bool {
	if start > 0 && isWordChar(text[start-1]) {
		return false
	}
	if end < len(text) && isWordChar(text[end]) {
		return false
	}
	return true
}

func isWordChar(c byte) bool {
	return c == '_' ||
		(c >= '0' && c <= '9') ||
		(c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z')
}
