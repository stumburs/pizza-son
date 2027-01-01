package services

import (
	"context"
	"log"
	"math/rand/v2"
	"pizza-son/internal/storage"
	"strings"
	"sync"
)

type RandomMapRepository interface {
	LoadAllRandomMaps(ctx context.Context) (map[string][]string, error)
	ReplaceChannelRandomMaps(ctx context.Context, platform, channel string, entries []string) error
}

type RandomMapService struct {
	mu   sync.Mutex
	repo RandomMapRepository
	maps map[string][]string
}

var RandomMapServiceInstance *RandomMapService

func NewRandomMapService(repos ...RandomMapRepository) {
	var repo RandomMapRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &RandomMapService{
		repo: repo,
		maps: make(map[string][]string),
	}
	if repo != nil {
		if maps, err := repo.LoadAllRandomMaps(context.Background()); err != nil {
			log.Println("[RandomMap] Failed to load:", err)
		} else {
			svc.maps = maps
		}
	}
	RandomMapServiceInstance = svc
	log.Println("[RandomMap] Service initialized")
}

func (s *RandomMapService) getOrLoad(channel string) []string {
	if entries, ok := s.maps[channel]; ok {
		return entries
	}
	s.maps[channel] = []string{}
	return s.maps[channel]
}

func (s *RandomMapService) save(channel string) {
	if s.repo == nil {
		return
	}
	if err := s.repo.ReplaceChannelRandomMaps(
		context.Background(),
		storage.PlatformForChannel(channel),
		channel,
		s.maps[channel],
	); err != nil {
		log.Println("[RandomMap] Failed to save:", err)
	}
}

func (s *RandomMapService) Add(channel, text string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	text = strings.TrimSpace(text)
	entries := s.getOrLoad(channel)
	for _, existing := range entries {
		if existing == text {
			return len(entries), false
		}
	}
	s.maps[channel] = append(entries, text)
	s.save(channel)
	return len(s.maps[channel]), true
}

func (s *RandomMapService) Remove(channel, text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := s.getOrLoad(channel)
	text = strings.TrimSpace(text)
	for i, existing := range entries {
		if existing == text {
			s.maps[channel] = append(entries[:i], entries[i+1:]...)
			s.save(channel)
			return true
		}
	}
	return false
}

func (s *RandomMapService) Random(channel string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := s.getOrLoad(channel)
	if len(entries) == 0 {
		return "", false
	}
	return entries[rand.IntN(len(entries))], true
}

func (s *RandomMapService) Count(channel string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.getOrLoad(channel))
}
