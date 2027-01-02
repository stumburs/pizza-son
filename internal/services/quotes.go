package services

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"pizza-son/internal/storage"
	"strings"
	"sync"
	"time"
)

type Quote struct {
	Text      string `json:"text"`
	AddedBy   string `json:"added_by"`
	CreatedAt string `json:"created_at"`
}

type QuoteRepository interface {
	ListQuotes(ctx context.Context, platform, channel string) ([]storage.QuoteRow, error)
	ListAllQuotes(ctx context.Context) ([]storage.AllQuoteRow, error)
	AddQuote(ctx context.Context, platform, channel, text, addedBy, createdAt string) (int, error)
	ReplaceChannelQuotes(ctx context.Context, platform, channel string, quotes []storage.QuoteRow) error
}

type QuoteService struct {
	mu     sync.Mutex
	repo   QuoteRepository
	quotes map[string][]Quote
}

var QuoteServiceInstance *QuoteService

func NewQuoteService(repos ...QuoteRepository) {
	var repo QuoteRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	QuoteServiceInstance = &QuoteService{
		repo:   repo,
		quotes: make(map[string][]Quote),
	}
	if repo != nil {
		log.Println("[Quotes] Service initialized (SQLite)")
	} else {
		log.Println("[Quotes] Service initialized")
	}
}

func (s *QuoteService) loadQuotesWithError(channel string) ([]Quote, error) {
	if s.repo != nil {
		rows, err := s.repo.ListQuotes(context.Background(), storage.PlatformForChannel(channel), channel)
		if err != nil {
			return nil, fmt.Errorf("load quotes: %w", err)
		}
		quotes := make([]Quote, 0, len(rows))
		for _, row := range rows {
			quotes = append(quotes, Quote{Text: row.Text, AddedBy: row.AddedBy, CreatedAt: row.CreatedAt})
		}
		return quotes, nil
	}
	if q, ok := s.quotes[channel]; ok {
		return append([]Quote{}, q...), nil
	}
	return []Quote{}, nil
}

func (s *QuoteService) loadQuotes(channel string) []Quote {
	quotes, err := s.loadQuotesWithError(channel)
	if err != nil {
		log.Printf("[Quotes] Failed to load quotes for %s: %v", channel, err)
		return []Quote{}
	}
	return quotes
}

func (s *QuoteService) replaceQuotes(channel string, quotes []Quote) error {
	if s.repo != nil {
		rows := make([]storage.QuoteRow, 0, len(quotes))
		for i, quote := range quotes {
			rows = append(rows, storage.QuoteRow{
				Position:  i + 1,
				Text:      quote.Text,
				AddedBy:   quote.AddedBy,
				CreatedAt: quote.CreatedAt,
			})
		}
		if err := s.repo.ReplaceChannelQuotes(context.Background(), storage.PlatformForChannel(channel), channel, rows); err != nil {
			return fmt.Errorf("save quotes: %w", err)
		}
		return nil
	}
	s.quotes[channel] = append([]Quote{}, quotes...)
	return nil
}

// Quotes returns all quotes for a channel in their current order.
func (s *QuoteService) Quotes(channel string) ([]Quote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadQuotesWithError(channel)
}

// AddDetailed appends a quote with an explicit date and returns its number.
func (s *QuoteService) AddDetailed(channel, text, addedBy, createdAt string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.repo != nil {
		number, err := s.repo.AddQuote(
			context.Background(),
			storage.PlatformForChannel(channel),
			channel,
			text,
			addedBy,
			createdAt,
		)
		if err != nil {
			return 0, fmt.Errorf("save quote: %w", err)
		}
		return number, nil
	}

	quotes := s.loadQuotes(channel)
	s.quotes[channel] = append(quotes, Quote{
		Text:      text,
		AddedBy:   addedBy,
		CreatedAt: createdAt,
	})
	return len(s.quotes[channel]), nil
}

func (s *QuoteService) Add(channel, text, addedBy string) int {
	number, err := s.AddDetailed(channel, text, addedBy, time.Now().Format("2006-01-02"))
	if err != nil {
		log.Printf("[Quotes] Failed to save quotes for %s: %v", channel, err)
		return 0
	}
	return number
}

// UpdateQuote replaces the editable fields of quote number and returns it.
func (s *QuoteService) UpdateQuote(channel string, number int, text, addedBy, createdAt string) (Quote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes, err := s.loadQuotesWithError(channel)
	if err != nil {
		return Quote{}, err
	}
	if number < 1 || number > len(quotes) {
		return Quote{}, fmt.Errorf("quote %d not found", number)
	}
	updated := Quote{Text: text, AddedBy: addedBy, CreatedAt: createdAt}
	quotes[number-1] = updated
	if err := s.replaceQuotes(channel, quotes); err != nil {
		return Quote{}, err
	}
	return updated, nil
}

// DeleteQuote removes quote number and returns the remaining count.
func (s *QuoteService) DeleteQuote(channel string, number int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes, err := s.loadQuotesWithError(channel)
	if err != nil {
		return 0, err
	}
	if number < 1 || number > len(quotes) {
		return 0, fmt.Errorf("quote %d not found", number)
	}
	quotes = append(quotes[:number-1], quotes[number:]...)
	if err := s.replaceQuotes(channel, quotes); err != nil {
		return 0, err
	}
	return len(quotes), nil
}

// ReorderQuotes applies a complete new order using the current 1-based quote
// numbers. order must contain every current quote number exactly once.
func (s *QuoteService) ReorderQuotes(channel string, order []int) ([]Quote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes, err := s.loadQuotesWithError(channel)
	if err != nil {
		return nil, err
	}
	if len(order) != len(quotes) {
		return nil, fmt.Errorf("order must contain all %d quote numbers", len(quotes))
	}
	seen := make([]bool, len(quotes)+1)
	reordered := make([]Quote, 0, len(quotes))
	for _, number := range order {
		if number < 1 || number > len(quotes) {
			return nil, fmt.Errorf("invalid quote number %d", number)
		}
		if seen[number] {
			return nil, fmt.Errorf("duplicate quote number %d", number)
		}
		seen[number] = true
		reordered = append(reordered, quotes[number-1])
	}
	if err := s.replaceQuotes(channel, reordered); err != nil {
		return nil, err
	}
	return reordered, nil
}

func (s *QuoteService) Random(channel string) (Quote, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes := s.loadQuotes(channel)
	if len(quotes) == 0 {
		return Quote{}, 0, false
	}
	idx := rand.IntN(len(quotes))
	return quotes[idx], idx + 1, true
}

func (s *QuoteService) RandomByUser(channel, username string) (Quote, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes := s.loadQuotes(channel)
	username = strings.TrimPrefix(username, "@")

	var filtered []Quote
	var indices []int
	for i, q := range quotes {
		if strings.EqualFold(q.AddedBy, username) {
			filtered = append(filtered, q)
			indices = append(indices, i+1)
		}
	}

	if len(filtered) == 0 {
		return Quote{}, 0, false
	}

	idx := rand.IntN(len(filtered))
	return filtered[idx], indices[idx], true
}

func (s *QuoteService) Get(channel string, number int) (Quote, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quotes := s.loadQuotes(channel)
	if number < 1 || number > len(quotes) {
		return Quote{}, false
	}
	return quotes[number-1], true
}

func (s *QuoteService) Count(channel string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.loadQuotes(channel))
}

// AllQuoteChannels returns every channel's quotes for the public site.
func (s *QuoteService) AllQuoteChannels() map[string][]Quote {
	if s == nil {
		return map[string][]Quote{}
	}
	if s.repo == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := make(map[string][]Quote, len(s.quotes))
		for channel, quotes := range s.quotes {
			out[channel] = append([]Quote{}, quotes...)
		}
		return out
	}
	rows, err := s.repo.ListAllQuotes(context.Background())
	if err != nil {
		log.Println("[Quotes] Failed to list quotes:", err)
		return map[string][]Quote{}
	}
	out := make(map[string][]Quote)
	for _, row := range rows {
		out[row.Channel] = append(out[row.Channel], Quote{
			Text:      row.Text,
			AddedBy:   row.AddedBy,
			CreatedAt: row.CreatedAt,
		})
	}
	return out
}
