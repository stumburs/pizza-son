package services

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
)

const randomMapsDir = "data/randommaps"

type RandomMapService struct {
	mu   sync.Mutex
	maps map[string][]string
}

var RandomMapServiceInstance *RandomMapService

func NewRandomMapService() {
	if err := os.MkdirAll(randomMapsDir, os.ModePerm); err != nil {
		log.Println("[RandomMap] Failed to create randommaps directory:", err)
	}
	RandomMapServiceInstance = &RandomMapService{
		maps: make(map[string][]string),
	}
	log.Println("[RandomMap] Service initialized")
}

func randomMapsPath(channel string) string {
	return fmt.Sprintf("%s/%s.json", randomMapsDir, channel)
}

func (s *RandomMapService) getOrLoad(channel string) []string {
	if entries, ok := s.maps[channel]; ok {
		return entries
	}

	path := randomMapsPath(channel)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		s.maps[channel] = []string{}
		return s.maps[channel]
	}

	f, err := os.Open(path)
	if err != nil {
		log.Printf("[RandomMap] Failed to open randommaps for %s: %v", channel, err)
		return []string{}
	}
	defer f.Close()

	var entries []string
	if err := json.NewDecoder(f).Decode(&entries); err != nil {
		log.Printf("[RandomMap] Failed to decode randommaps for %s: %v", channel, err)
		return []string{}
	}

	s.maps[channel] = entries
	log.Printf("[RandomMap] Loaded %d entries for channel %s", len(entries), channel)
	return entries
}

func (s *RandomMapService) save(channel string) {
	f, err := os.Create(randomMapsPath(channel))
	if err != nil {
		log.Printf("[RandomMap] Failed to save randommaps for %s: %v", channel, err)
		return
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	enc.Encode(s.maps[channel])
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
