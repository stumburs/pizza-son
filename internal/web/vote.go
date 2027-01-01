package web

import (
	"context"
	"encoding/json"
	"net/http"
	"pizza-son/internal/storage"
	"sort"
	"strings"
	"sync"
	"time"
)

// VoteBallot is one ranked round, ordered best -> worst.
type VoteBallot struct {
	Voter     string    `json:"voter"`
	Ranking   []string  `json:"ranking"`
	Timestamp time.Time `json:"timestamp"`
}

type VoteRepository interface {
	AddVoteBallot(ctx context.Context, platform, channel, voter string, ranking []string, timestampNs int64) error
	ListVoteBallots(ctx context.Context) ([]storage.VoteBallotRecord, error)
}

// VoteStore persists ballots in SQLite so results survive restarts.
type VoteStore struct {
	mu      sync.Mutex
	repo    VoteRepository
	ballots []VoteBallot // in-memory fallback when repo is nil
}

var voteStoreInstance *VoteStore
var voteStoreOnce sync.Once
var voteRepo VoteRepository

func SetVoteRepository(repo VoteRepository) {
	voteRepo = repo
	voteStoreInstance = nil
	voteStoreOnce = sync.Once{}
}

func GetVoteStore() *VoteStore {
	voteStoreOnce.Do(func() {
		voteStoreInstance = NewVoteStore(voteRepo)
	})
	return voteStoreInstance
}

func NewVoteStore(repos ...VoteRepository) *VoteStore {
	var repo VoteRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	return &VoteStore{repo: repo}
}

// AddBallot validates and stores a ballot. Ranking must be best -> worst,
// contain at least 2 distinct non-empty names. Voter is required.
func (s *VoteStore) AddBallot(voter string, ranking []string) (VoteBallot, error) {
	voter = strings.TrimSpace(voter)
	if voter == "" {
		return VoteBallot{}, errInvalidVote("voter name is required")
	}
	if len(voter) > 40 {
		return VoteBallot{}, errInvalidVote("voter name too long")
	}
	cleaned := make([]string, 0, len(ranking))
	seen := make(map[string]bool)
	for _, name := range ranking {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if seen[name] {
			return VoteBallot{}, errDuplicateVoteName(name)
		}
		seen[name] = true
		cleaned = append(cleaned, name)
	}
	if len(cleaned) < 2 {
		return VoteBallot{}, errInvalidVote("ranking must contain at least 2 berts")
	}

	ballot := VoteBallot{
		Voter:     voter,
		Ranking:   cleaned,
		Timestamp: time.Now().UTC(),
	}

	if s.repo != nil {
		if err := s.repo.AddVoteBallot(context.Background(), "global", "", voter, cleaned, ballot.Timestamp.UnixNano()); err != nil {
			return VoteBallot{}, err
		}
		return ballot, nil
	}

	s.mu.Lock()
	s.ballots = append(s.ballots, ballot)
	s.mu.Unlock()
	return ballot, nil
}

type voteResults struct {
	TotalBallots int            `json:"total_ballots"`
	Totals       map[string]int `json:"totals"`
	Appearances  map[string]int `json:"appearances"`
	Voters       []string       `json:"voters"`
}

// Results tallies Borda points: in a ballot of n names, position i
// (0 = best) scores n-1-i points.
func (s *VoteStore) Results() voteResults {
	ballots := s.ballots
	if s.repo != nil {
		rows, err := s.repo.ListVoteBallots(context.Background())
		if err != nil {
			ballots = []VoteBallot{}
		} else {
			ballots = make([]VoteBallot, 0, len(rows))
			for _, row := range rows {
				ballots = append(ballots, VoteBallot{
					Voter:     row.Voter,
					Ranking:   row.Ranking,
					Timestamp: time.Unix(0, row.TimestampNs).UTC(),
				})
			}
		}
	} else {
		s.mu.Lock()
		ballots = append([]VoteBallot{}, s.ballots...)
		s.mu.Unlock()
	}

	totals := make(map[string]int)
	appearances := make(map[string]int)
	voterSet := make(map[string]bool)
	for _, b := range ballots {
		n := len(b.Ranking)
		for i, name := range b.Ranking {
			totals[name] += n - 1 - i
			appearances[name]++
		}
		if strings.TrimSpace(b.Voter) != "" {
			voterSet[strings.TrimSpace(b.Voter)] = true
		}
	}
	voters := make([]string, 0, len(voterSet))
	for v := range voterSet {
		voters = append(voters, v)
	}
	sort.Strings(voters)

	return voteResults{
		TotalBallots: len(ballots),
		Totals:       totals,
		Appearances:  appearances,
		Voters:       voters,
	}
}

func (ws *WebService) handleVoteSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Voter   string   `json:"voter"`
		Ranking []string `json:"ranking"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if len(req.Ranking) > 32 {
		http.Error(w, "Ranking too large", http.StatusBadRequest)
		return
	}

	ballot, err := GetVoteStore().AddBallot(req.Voter, req.Ranking)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(ballot)
}

func (ws *WebService) handleVoteResults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(GetVoteStore().Results())
}

type voteError string

func (e voteError) Error() string { return string(e) }

func errInvalidVote(msg string) error {
	return voteError(msg)
}

func errDuplicateVoteName(name string) error {
	return voteError("duplicate bert in ranking: " + name)
}
