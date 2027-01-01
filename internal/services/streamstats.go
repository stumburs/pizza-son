package services

import (
	"context"
	"log"
	"pizza-son/internal/config"
	"pizza-son/internal/storage"
	"strings"
	"sync"
	"time"
)

const (
	streamStatsPollInterval = time.Minute
	streamPlatform          = "twitch"
)

// StreamSession is a stream that is currently being observed. LastSeen keeps
// the session safe across restarts: if the bot goes down mid-stream, the gap
// is only credited when the same stream is seen live again.
type StreamSession struct {
	StartedAt time.Time `json:"started_at"`
	LastSeen  time.Time `json:"last_seen"`
}

type StreamChannelStats struct {
	Seconds int64 `json:"seconds"`
}

// StreamRecord is one completed stream. EndedAt is the last poll where the
// channel was seen live, and Seconds is the time credited to the totals. The
// history is kept so later features can chart months, compare lengths, etc.
type StreamRecord struct {
	Channel   string    `json:"channel"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Seconds   int64     `json:"seconds"`
}

// StreamStatsSnapshot is the read-only view used by the public site.
type StreamStatsSnapshot struct {
	TotalSeconds   int64            `json:"total_seconds"`
	ChannelSeconds map[string]int64 `json:"channel_seconds"`
}

type StreamStatsRepository interface {
	LoadStreamActive(ctx context.Context) ([]storage.StreamActiveState, error)
	SaveStreamTrack(ctx context.Context, active []storage.StreamActiveState, finished []storage.StreamRecordState) error
	ListStreams(ctx context.Context) ([]storage.StreamRecordState, error)
	ListStreamCompletedTotals(ctx context.Context) ([]storage.StreamTotal, error)
}

// StreamStatsService records how long configured channels have been live. It
// polls Twitch once a minute, closes a session when a channel goes offline,
// records the completed stream and persists totals and history in SQLite.
type StreamStatsService struct {
	mu   sync.RWMutex
	repo StreamStatsRepository
}

var StreamStatsInstance *StreamStatsService

func NewStreamStatsService(repos ...StreamStatsRepository) {
	var repo StreamStatsRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	StreamStatsInstance = newStreamStatsService(repo)
	go StreamStatsInstance.run()
	log.Println("[Streams] Service initialized")
}

func newStreamStatsService(repo StreamStatsRepository) *StreamStatsService {
	return &StreamStatsService{repo: repo}
}

func (s *StreamStatsService) run() {
	s.poll()
	ticker := time.NewTicker(streamStatsPollInterval)
	defer ticker.Stop()
	for range ticker.C {
		s.poll()
	}
}

func (s *StreamStatsService) poll() {
	cfg := config.Current()
	if cfg == nil || TwitchServiceInstance == nil {
		return
	}
	channels := cfg.Bot.Channels
	live, err := TwitchServiceInstance.GetLiveStreams(channels)
	if err != nil {
		log.Printf("[Streams] Skipping update, Twitch lookup failed: %v", err)
		return
	}
	s.Track(live, channels, time.Now())
}

// Track updates the accumulators from one live snapshot. channels is the set
// that was polled, so sessions for removed channels can be closed instead of
// staying active forever.
func (s *StreamStatsService) Track(live map[string]StreamInfo, channels []string, now time.Time) {
	if s == nil || s.repo == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	activeRows, err := s.repo.LoadStreamActive(context.Background())
	if err != nil {
		log.Println("[Streams] Failed to load active sessions:", err)
		return
	}
	type activeSession struct {
		platform string
		session  StreamSession
	}
	active := make(map[string]*activeSession, len(activeRows))
	for _, row := range activeRows {
		if row.Channel == "" || row.StartedAtNs == 0 {
			continue
		}
		active[row.Channel] = &activeSession{
			platform: row.Platform,
			session: StreamSession{
				StartedAt: time.Unix(0, row.StartedAtNs).UTC(),
				LastSeen:  time.Unix(0, row.LastSeenNs).UTC(),
			},
		}
	}

	var finished []storage.StreamRecordState
	finish := func(name string, a *activeSession) {
		delete(active, name)
		if a == nil || a.session.LastSeen.IsZero() || a.session.LastSeen.Before(a.session.StartedAt) {
			return
		}
		seconds := int64(a.session.LastSeen.Sub(a.session.StartedAt).Seconds())
		if seconds <= 0 {
			return
		}
		platform := a.platform
		if platform == "" {
			platform = streamPlatform
		}
		finished = append(finished, storage.StreamRecordState{
			Platform:    platform,
			Channel:     name,
			StartedAtNs: a.session.StartedAt.UnixNano(),
			EndedAtNs:   a.session.LastSeen.UnixNano(),
			Seconds:     seconds,
		})
	}

	polled := make(map[string]struct{}, len(channels)+len(live))
	liveByName := make(map[string]StreamInfo, len(live))
	for _, name := range channels {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			polled[name] = struct{}{}
		}
	}
	for name, info := range live {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		polled[name] = struct{}{}
		liveByName[name] = info
	}

	for name, a := range active {
		if _, ok := polled[name]; !ok {
			finish(name, a)
		}
	}

	for name := range polled {
		info, isLive := liveByName[name]
		a := active[name]

		if !isLive {
			if a != nil {
				finish(name, a)
			}
			continue
		}

		started := info.StartedAt
		if started.IsZero() || started.After(now) {
			started = now
		}

		if a == nil {
			active[name] = &activeSession{
				platform: streamPlatform,
				session:  StreamSession{StartedAt: started, LastSeen: now},
			}
			continue
		}
		if !a.session.StartedAt.Equal(started) {
			finish(name, a)
			active[name] = &activeSession{
				platform: streamPlatform,
				session:  StreamSession{StartedAt: started, LastSeen: now},
			}
			continue
		}
		a.session.LastSeen = now
	}

	activeOut := make([]storage.StreamActiveState, 0, len(active))
	for name, a := range active {
		platform := a.platform
		if platform == "" {
			platform = streamPlatform
		}
		activeOut = append(activeOut, storage.StreamActiveState{
			Platform:    platform,
			Channel:     name,
			StartedAtNs: a.session.StartedAt.UnixNano(),
			LastSeenNs:  a.session.LastSeen.UnixNano(),
		})
	}
	if err := s.repo.SaveStreamTrack(context.Background(), activeOut, finished); err != nil {
		log.Println("[Streams] Failed to save stats:", err)
	}
}

// History returns a copy of every completed stream. It is intended for
// future reporting such as monthly averages, graphs, and longest streams.
func (s *StreamStatsService) History() []StreamRecord {
	if s == nil || s.repo == nil {
		return []StreamRecord{}
	}
	rows, err := s.repo.ListStreams(context.Background())
	if err != nil {
		log.Println("[Streams] Failed to load history:", err)
		return []StreamRecord{}
	}
	history := make([]StreamRecord, 0, len(rows))
	for _, row := range rows {
		history = append(history, StreamRecord{
			Channel:   row.Channel,
			StartedAt: time.Unix(0, row.StartedAtNs).UTC(),
			EndedAt:   time.Unix(0, row.EndedAtNs).UTC(),
			Seconds:   row.Seconds,
		})
	}
	return history
}

// Snapshot returns completed time plus the elapsed part of every active
// session. Active sessions use LastSeen instead of the current time so a
// tracker outage cannot balloon the total.
func (s *StreamStatsService) Snapshot() StreamStatsSnapshot {
	snapshot := StreamStatsSnapshot{ChannelSeconds: map[string]int64{}}
	if s == nil || s.repo == nil {
		return snapshot
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	totals, err := s.repo.ListStreamCompletedTotals(context.Background())
	if err != nil {
		log.Println("[Streams] Failed to load totals:", err)
		return snapshot
	}
	for _, total := range totals {
		if total.Seconds <= 0 {
			continue
		}
		snapshot.ChannelSeconds[total.Channel] += total.Seconds
		snapshot.TotalSeconds += total.Seconds
	}
	activeRows, err := s.repo.LoadStreamActive(context.Background())
	if err != nil {
		log.Println("[Streams] Failed to load active sessions:", err)
		return snapshot
	}
	for _, row := range activeRows {
		seconds := int64(time.Unix(0, row.LastSeenNs).Sub(time.Unix(0, row.StartedAtNs)).Seconds())
		if seconds <= 0 {
			continue
		}
		snapshot.ChannelSeconds[row.Channel] += seconds
		snapshot.TotalSeconds += seconds
	}
	return snapshot
}
