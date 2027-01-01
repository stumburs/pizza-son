package services

import (
	"context"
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

func (s *QuoteService) loadQuotes(channel string) []Quote {
	if s.repo != nil {
		rows, err := s.repo.ListQuotes(context.Background(), storage.PlatformForChannel(channel), channel)
		if err != nil {
			log.Printf("[Quotes] Failed to load quotes for %s: %v", channel, err)
			return []Quote{}
		}
		quotes := make([]Quote, 0, len(rows))
		for _, row := range rows {
			quotes = append(quotes, Quote{Text: row.Text, AddedBy: row.AddedBy, CreatedAt: row.CreatedAt})
		}
		return quotes
	}
	if q, ok := s.quotes[channel]; ok {
		return q
	}
	s.quotes[channel] = []Quote{}
	return s.quotes[channel]
}

func (s *QuoteService) Add(channel, text, addedBy string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.repo != nil {
		number, err := s.repo.AddQuote(
			context.Background(),
			storage.PlatformForChannel(channel),
			channel,
			text,
			addedBy,
			time.Now().Format("2006-01-02"),
		)
		if err != nil {
			log.Printf("[Quotes] Failed to save quotes for %s: %v", channel, err)
			return 0
		}
		return number
	}

	quotes := s.loadQuotes(channel)
	s.quotes[channel] = append(quotes, Quote{
		Text:      text,
		AddedBy:   addedBy,
		CreatedAt: time.Now().Format("2006-01-02"),
	})
	return len(s.quotes[channel])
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
