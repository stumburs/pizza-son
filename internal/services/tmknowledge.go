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

type TMKnowledgeEntry struct {
	Content string `json:"content"`
	AddedBy string `json:"added_by"`
	AddedAt string `json:"added_at"`
}

type TMKnowledgeData struct {
	Entries []TMKnowledgeEntry `json:"entries"`
}

type TMKnowledgeRepository interface {
	LoadTMKnowledge(ctx context.Context, platform, channel string) ([]storage.TMKnowledgeRecord, error)
	ReplaceTMKnowledge(ctx context.Context, platform, channel string, rows []storage.TMKnowledgeRecord) error
}

type TMKnowledgeService struct {
	mu      sync.Mutex
	repo    TMKnowledgeRepository
	entries []TMKnowledgeEntry
}

var TMKnowledgeServiceInstance *TMKnowledgeService

func NewTMKnowledgeService(repos ...TMKnowledgeRepository) {
	var repo TMKnowledgeRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	s := &TMKnowledgeService{repo: repo}
	if repo != nil {
		rows, err := repo.LoadTMKnowledge(context.Background(), "global", "")
		if err != nil {
			log.Println("[TMKnowledge] Failed to load:", err)
		} else {
			for _, row := range rows {
				s.entries = append(s.entries, TMKnowledgeEntry{
					Content: row.Content, AddedBy: row.AddedBy, AddedAt: row.AddedAtDate,
				})
			}
		}
	}
	TMKnowledgeServiceInstance = s
	log.Println("[TMKnowledge] Loaded", len(s.entries), "entries")
}

func (s *TMKnowledgeService) saveLocked() {
	if s.repo == nil {
		return
	}
	rows := make([]storage.TMKnowledgeRecord, 0, len(s.entries))
	for i, entry := range s.entries {
		rows = append(rows, storage.TMKnowledgeRecord{
			Position: i, Content: entry.Content, AddedBy: entry.AddedBy, AddedAtDate: entry.AddedAt,
		})
	}
	if err := s.repo.ReplaceTMKnowledge(context.Background(), "global", "", rows); err != nil {
		log.Println("[TMKnowledge] Failed to save:", err)
	}
}

func (s *TMKnowledgeService) Add(content, addedBy string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := TMKnowledgeEntry{
		Content: content,
		AddedBy: addedBy,
		AddedAt: time.Now().Format("2006-01-02"),
	}
	s.entries = append(s.entries, entry)
	s.saveLocked()
	return len(s.entries)
}

func (s *TMKnowledgeService) Remove(number int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if number < 1 || number > len(s.entries) {
		return false
	}
	s.entries = append(s.entries[:number-1], s.entries[number:]...)
	s.saveLocked()
	return true
}

func (s *TMKnowledgeService) Random() (TMKnowledgeEntry, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return TMKnowledgeEntry{}, 0, false
	}
	idx := rand.IntN(len(s.entries))
	return s.entries[idx], idx + 1, true
}

func (s *TMKnowledgeService) Get(number int) (TMKnowledgeEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if number < 1 || number > len(s.entries) {
		return TMKnowledgeEntry{}, false
	}
	return s.entries[number-1], true
}

func (s *TMKnowledgeService) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func (s *TMKnowledgeService) GetKnowledgeText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Trackmania knowledge:\n")
	for _, e := range s.entries {
		b.WriteString(fmt.Sprintf("- %s\n", e.Content))
	}
	return b.String()
}
