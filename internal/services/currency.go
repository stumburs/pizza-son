package services

import (
	"context"
	"log"
	"sort"
	"sync"
)

type CurrencyRepository interface {
	LoadCurrencyBalances(ctx context.Context, platform string) (map[string]int, error)
	UpsertCurrencyBalances(ctx context.Context, platform string, balances map[string]int) error
}

type CurrencyService struct {
	mu       sync.Mutex
	repo     CurrencyRepository
	balances map[string]int // key - user ID
}

type UserBalance struct {
	UserID  string
	Balance int
}

var CurrencyServiceInstance *CurrencyService

func NewCurrencyService(repos ...CurrencyRepository) {
	var repo CurrencyRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &CurrencyService{
		repo:     repo,
		balances: make(map[string]int),
	}
	if repo != nil {
		balances, err := repo.LoadCurrencyBalances(context.Background(), "twitch")
		if err != nil {
			log.Println("[Currency] Failed to load balances:", err)
		} else {
			svc.balances = balances
			log.Printf("[Currency] Loaded %d balances", len(balances))
		}
	}
	CurrencyServiceInstance = svc
	log.Println("[Currency] Service initialized")
}

func (s *CurrencyService) save(updates map[string]int) {
	if s.repo == nil || len(updates) == 0 {
		return
	}
	if err := s.repo.UpsertCurrencyBalances(context.Background(), "twitch", updates); err != nil {
		log.Println("[Currency] Failed to save balances:", err)
	}
}

func (s *CurrencyService) Balance(userID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[userID]
}

func (s *CurrencyService) Add(userID string, amount int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[userID] += amount
	s.save(map[string]int{userID: s.balances[userID]})
	return s.balances[userID]
}

// Returns new balance, and false if failed to deduct
func (s *CurrencyService) Deduct(userID string, amount int) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.balances[userID] < amount {
		return s.balances[userID], false
	}
	s.balances[userID] -= amount
	if s.balances[userID] < 0 {
		s.balances[userID] = 0
	}
	s.save(map[string]int{userID: s.balances[userID]})
	return s.balances[userID], true
}

func (s *CurrencyService) Set(userID string, amount int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[userID] = amount
	s.save(map[string]int{userID: amount})
}

func (s *CurrencyService) Give(fromID, toID string, amount int) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.balances[fromID] < amount {
		return s.balances[fromID], false
	}
	s.balances[fromID] -= amount
	s.balances[toID] += amount
	s.save(map[string]int{fromID: s.balances[fromID], toID: s.balances[toID]})
	return s.balances[fromID], true
}

func (s *CurrencyService) TopBalances(n int) []UserBalance {
	s.mu.Lock()
	defer s.mu.Unlock()

	all := make([]UserBalance, 0, len(s.balances))
	for id, bal := range s.balances {
		all = append(all, UserBalance{UserID: id, Balance: bal})
	}

	sort.Slice(all, func(i, j int) bool {
		return all[i].Balance > all[j].Balance
	})

	if n > len(all) {
		n = len(all)
	}

	return all[:n]
}
