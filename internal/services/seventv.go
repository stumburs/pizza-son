package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"pizza-son/internal/storage"
	"sync"
)

const sevenTVAPIURL = "https://7tv.io/v3/users/twitch/%s"

type SevenTVEmote struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type SevenTVRepository interface {
	ListAllEmotes(ctx context.Context) ([]storage.AllEmoteRow, error)
	ListChannelEmotes(ctx context.Context, platform, channel string) ([]storage.EmoteRow, error)
	ReplaceChannelEmotes(ctx context.Context, platform, channel string, emotes []storage.EmoteRow) error
}

type SevenTVService struct {
	mu     sync.RWMutex
	repo   SevenTVRepository
	emotes map[string][]SevenTVEmote // channel -> emote
}

var SevenTVServiceInstance *SevenTVService

func NewSevenTVService(repos ...SevenTVRepository) {
	var repo SevenTVRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &SevenTVService{
		repo:   repo,
		emotes: make(map[string][]SevenTVEmote),
	}
	if repo != nil {
		svc.loadAll()
	}
	SevenTVServiceInstance = svc
	log.Println("[7TV] Service initialized")
}

func (s *SevenTVService) loadAll() {
	if s.repo == nil {
		return
	}
	rows, err := s.repo.ListAllEmotes(context.Background())
	if err != nil {
		log.Println("[7TV] Failed to load emotes:", err)
		return
	}
	for _, row := range rows {
		s.emotes[row.Channel] = append(s.emotes[row.Channel], SevenTVEmote{Name: row.Name, ID: row.ID})
	}
}

// Fetches emotes from 7TV api and saves them to the database.
func (s *SevenTVService) Fetch(channel string) (int, error) {
	twitchID, err := TwitchServiceInstance.GetUserID(channel)
	if err != nil {
		return 0, fmt.Errorf("could not resolve Twitch ID for %s: %w", channel, err)
	}

	url := fmt.Sprintf(sevenTVAPIURL, twitchID)
	resp, err := http.Get(url)
	if err != nil {
		return 0, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return 0, fmt.Errorf("%s has no 7TV emote set", channel)
	}
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("7TV API returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	var result struct {
		EmoteSet struct {
			Emotes []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"emotes"`
		} `json:"emote_set"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("failed to parse response: %w", err)
	}

	emotes := make([]SevenTVEmote, 0, len(result.EmoteSet.Emotes))
	for _, e := range result.EmoteSet.Emotes {
		if e.Name != "" && e.ID != "" {
			emotes = append(emotes, SevenTVEmote{Name: e.Name, ID: e.ID})
		}
	}

	if s.repo != nil {
		rows := make([]storage.EmoteRow, 0, len(emotes))
		for i, e := range emotes {
			rows = append(rows, storage.EmoteRow{Position: i, Name: e.Name, ID: e.ID})
		}
		if err := s.repo.ReplaceChannelEmotes(context.Background(), storage.PlatformForChannel(channel), channel, rows); err != nil {
			return 0, fmt.Errorf("failed to save emotes: %w", err)
		}
	}

	s.mu.Lock()
	s.emotes[channel] = emotes
	s.mu.Unlock()

	return len(emotes), nil
}

func (s *SevenTVService) GetEmotes(channel string) []SevenTVEmote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.emotes[channel]
}

func (s *SevenTVService) AllEmotes() map[string][]SevenTVEmote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string][]SevenTVEmote, len(s.emotes))
	for channel, emotes := range s.emotes {
		out[channel] = append([]SevenTVEmote{}, emotes...)
	}
	return out
}

func (s *SevenTVService) HasEmote(channel, emote string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.emotes[channel] {
		if e.Name == emote {
			return true
		}
	}
	return false
}

func (s *SevenTVService) GetEmoteID(channel, emoteName string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, e := range s.emotes[channel] {
		if e.Name == emoteName {
			return e.ID
		}
	}
	return ""
}
