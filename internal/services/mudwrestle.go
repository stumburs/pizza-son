package services

import (
	"context"
	"log"
	"pizza-son/internal/storage"
	"sync"
)

type MudwrestleStats struct {
	Wins       int `json:"wins"`
	Losses     int `json:"losses"`
	SlicesWon  int `json:"slices_won"`
	SlicesLost int `json:"slices_lost"`
}

type MudwrestleRepository interface {
	LoadMudwrestleStats(ctx context.Context, platform string) (map[string]storage.MudwrestleRow, error)
	UpsertMudwrestleStats(ctx context.Context, platform, userID string, row storage.MudwrestleRow) error
}

type MudwrestleService struct {
	mu    sync.Mutex
	repo  MudwrestleRepository
	stats map[string]*MudwrestleStats // key: userID
}

var MudwrestleServiceInstance *MudwrestleService

func NewMudwrestleService(repos ...MudwrestleRepository) {
	var repo MudwrestleRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &MudwrestleService{
		repo:  repo,
		stats: make(map[string]*MudwrestleStats),
	}
	if repo != nil {
		rows, err := repo.LoadMudwrestleStats(context.Background(), "twitch")
		if err != nil {
			log.Println("[Mudwrestle] Failed to load:", err)
		} else {
			for userID, row := range rows {
				svc.stats[userID] = &MudwrestleStats{
					Wins: row.Wins, Losses: row.Losses,
					SlicesWon: row.SlicesWon, SlicesLost: row.SlicesLost,
				}
			}
		}
	}
	MudwrestleServiceInstance = svc
	log.Println("[Mudwrestle] Service initialized")
}

func (s *MudwrestleService) save(userID string) {
	if s.repo == nil {
		return
	}
	st := s.stats[userID]
	if st == nil {
		return
	}
	if err := s.repo.UpsertMudwrestleStats(context.Background(), "twitch", userID, storage.MudwrestleRow{
		Wins: st.Wins, Losses: st.Losses,
		SlicesWon: st.SlicesWon, SlicesLost: st.SlicesLost,
	}); err != nil {
		log.Println("[Mudwrestle] Failed to save:", err)
	}
}

func (s *MudwrestleService) getOrCreate(userID string) *MudwrestleStats {
	if _, ok := s.stats[userID]; !ok {
		s.stats[userID] = &MudwrestleStats{}
	}
	return s.stats[userID]
}

func (s *MudwrestleService) RecordWin(userID string, slices int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.getOrCreate(userID)
	st.Wins++
	st.SlicesWon += slices
	s.save(userID)
}

func (s *MudwrestleService) RecordLoss(userID string, slices int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.getOrCreate(userID)
	st.Losses++
	st.SlicesLost += slices
	s.save(userID)
}

func (s *MudwrestleService) GetStats(userID string) MudwrestleStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.stats[userID]; ok {
		return *st
	}
	return MudwrestleStats{}
}
