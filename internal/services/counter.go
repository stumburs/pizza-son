package services

import (
	"context"
	"fmt"
	"log"
	"pizza-son/internal/storage"
	"sync"
)

type Counter struct {
	Name    string `json:"name"`
	Value   int    `json:"value"`
	Channel string `json:"channel"`
	Message string `json:"message"`
}

type CounterRepository interface {
	LoadCounters(ctx context.Context) ([]storage.CounterRecord, error)
	UpsertCounter(ctx context.Context, row storage.CounterRecord) error
	DeleteCounter(ctx context.Context, platform, channel, name string) error
}

type CounterService struct {
	mu       sync.Mutex
	repo     CounterRepository
	counters map[string]map[string]*Counter // channel -> name -> counter
}

var CounterServiceInstance *CounterService

func NewCounterService(repos ...CounterRepository) {
	var repo CounterRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &CounterService{
		repo:     repo,
		counters: make(map[string]map[string]*Counter),
	}
	if repo != nil {
		rows, err := repo.LoadCounters(context.Background())
		if err != nil {
			log.Println("[Counter] Failed to load:", err)
		} else {
			for _, row := range rows {
				if _, ok := svc.counters[row.Channel]; !ok {
					svc.counters[row.Channel] = make(map[string]*Counter)
				}
				svc.counters[row.Channel][row.Name] = &Counter{
					Name: row.Name, Value: row.Value, Channel: row.Channel, Message: row.Message,
				}
			}
			log.Printf("[Counter] Loaded %d counters", len(rows))
		}
	}
	CounterServiceInstance = svc
	log.Println("[Counter] Service initialized")
}

func (s *CounterService) save(c *Counter) {
	if s.repo == nil {
		return
	}
	if err := s.repo.UpsertCounter(context.Background(), storage.CounterRecord{
		Platform: storage.PlatformForChannel(c.Channel),
		Channel:  c.Channel,
		Name:     c.Name,
		Value:    c.Value,
		Message:  c.Message,
	}); err != nil {
		log.Println("[Counter] Failed to save:", err)
	}
}

func (s *CounterService) Add(channel, name, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.counters[channel]; !ok {
		s.counters[channel] = make(map[string]*Counter)
	}
	if _, exists := s.counters[channel][name]; exists {
		return fmt.Errorf("counter %q already exists", name)
	}
	if message == "" {
		message = fmt.Sprintf("%s: {}", name)
	}
	c := &Counter{Name: name, Value: 0, Channel: channel, Message: message}
	s.counters[channel][name] = c
	s.save(c)
	return nil
}

func (s *CounterService) Remove(channel, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.counters[channel][name]; !ok {
		return fmt.Errorf("counter %q not found", name)
	}
	delete(s.counters[channel], name)
	if s.repo != nil {
		if err := s.repo.DeleteCounter(context.Background(), storage.PlatformForChannel(channel), channel, name); err != nil {
			log.Println("[Counter] Failed to delete:", err)
		}
	}
	return nil
}

func (s *CounterService) Increment(channel, name string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.counters[channel][name]
	if !ok {
		return 0, fmt.Errorf("counter %q not found", name)
	}
	c.Value++
	s.save(c)
	return c.Value, nil
}

func (s *CounterService) Set(channel, name string, value int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.counters[channel][name]
	if !ok {
		return fmt.Errorf("counter %q not found", name)
	}
	c.Value = value
	s.save(c)
	return nil
}

func (s *CounterService) Get(channel, name string) (*Counter, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.counters[channel][name]
	return c, ok
}

func (s *CounterService) List(channel string) []*Counter {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*Counter, 0)
	for _, c := range s.counters[channel] {
		result = append(result, c)
	}
	return result
}

func (s *CounterService) Exists(channel, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.counters[channel][name]
	return ok
}
