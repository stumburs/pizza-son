package services

import (
	"context"
	"log"
	"pizza-son/internal/models"
	"pizza-son/internal/storage"
	"strings"
	"sync"
	"time"
)

const (
	activityDayFormat  = "2006-01-02"
	activityHourFormat = "2006-01-02 15:00"

	// Bump this when the meaning of persisted activity changes.
	activitySchemaVersion = 1
)

type ActivityKind string

const (
	ActivityMessage  ActivityKind = "message"
	ActivityCommand  ActivityKind = "command"
	ActivityListener ActivityKind = "listener"
)

// ActivityEvent is one append-only record in the event log. The event log is
// used for analytics only. Message content and role flags are intentionally
// not stored here: LoggerService already writes those to data/logs.
type ActivityEvent struct {
	Kind      ActivityKind    `json:"kind"`
	Timestamp time.Time       `json:"timestamp"`
	Channel   string          `json:"channel"`
	Platform  models.Platform `json:"platform"`
	UserID    string          `json:"user_id,omitempty"`
	Username  string          `json:"username,omitempty"`
	Target    string          `json:"target,omitempty"` // command or listener name
	IsCommand bool            `json:"is_command,omitempty"`
}

// ActivityMetric holds a total plus the same total broken down by local day
// and hour. Hour keys look like "2006-01-02 15:00".
type ActivityMetric struct {
	Total  int            `json:"total"`
	Daily  map[string]int `json:"daily"`
	Hourly map[string]int `json:"hourly"`
}

func (m *ActivityMetric) ensureMaps() {
	if m.Daily == nil {
		m.Daily = make(map[string]int)
	}
	if m.Hourly == nil {
		m.Hourly = make(map[string]int)
	}
}

func (m *ActivityMetric) add(ts time.Time) {
	m.Total++
	m.ensureMaps()
	m.Daily[ts.Format(activityDayFormat)]++
	m.Hourly[ts.Format(activityHourFormat)]++
}

type ActivityUser struct {
	Messages            int       `json:"messages"`
	Commands            int       `json:"commands"`
	ListenerActivations int       `json:"listener_activations"`
	FirstSeen           time.Time `json:"first_seen"`
	LastSeen            time.Time `json:"last_seen"`
}

type ChannelActivity struct {
	Platform      models.Platform          `json:"platform"`
	Messages      ActivityMetric           `json:"messages"`
	Commands      ActivityMetric           `json:"commands"`
	Listeners     ActivityMetric           `json:"listeners"`
	CommandUsage  map[string]int           `json:"command_usage"`
	ListenerUsage map[string]int           `json:"listener_usage"`
	Users         map[string]*ActivityUser `json:"users"`
}

type ActivityData struct {
	Version  int                         `json:"version"`
	Channels map[string]*ChannelActivity `json:"channels"`
}

// GlobalActivityStats is the aggregate view used by the stats site.
type GlobalActivityStats struct {
	TotalMessages            int                               `json:"total_messages"`
	TotalCommands            int                               `json:"total_commands"`
	TotalListenerActivations int                               `json:"total_listener_activations"`
	UniqueUsers              int                               `json:"unique_users"`
	ChannelCount             int                               `json:"channel_count"`
	Channels                 map[string]ChannelActivitySummary `json:"channels"`
	Commands                 map[string]int                    `json:"commands"`
	Listeners                map[string]int                    `json:"listeners"`
	DailyMessages            map[string]int                    `json:"daily_messages"`
	HourlyMessages           map[string]int                    `json:"hourly_messages"`
	DailyCommands            map[string]int                    `json:"daily_commands"`
	HourlyCommands           map[string]int                    `json:"hourly_commands"`
	DailyListeners           map[string]int                    `json:"daily_listeners"`
	HourlyListeners          map[string]int                    `json:"hourly_listeners"`
}

type ChannelActivitySummary struct {
	Platform            models.Platform `json:"platform"`
	Messages            int             `json:"messages"`
	Commands            int             `json:"commands"`
	ListenerActivations int             `json:"listener_activations"`
	Users               int             `json:"users"`
}

// SiteActivityStats is the lightweight aggregate view used by the public
// overview. It omits hourly/daily breakdowns and per-user counters.
type SiteActivityStats struct {
	Channels map[string]SiteChannelActivity
}

type SiteChannelActivity struct {
	Platform            models.Platform
	Messages            int
	Commands            int
	ListenerActivations int
	Users               int
	CommandUsage        map[string]int
	ListenerUsage       map[string]int
	UserNames           map[string]struct{}
}

// UserActivityStats is the per-user view split by channel.
type UserActivityStats struct {
	Username            string                   `json:"username"`
	Messages            int                      `json:"messages"`
	Commands            int                      `json:"commands"`
	ListenerActivations int                      `json:"listener_activations"`
	Channels            map[string]*ActivityUser `json:"channels"`
}

type ActivityRepository interface {
	InsertActivityEvent(ctx context.Context, input storage.ActivityEventInput) error
	ListActivityChannels(ctx context.Context) ([]storage.ActivityChannelRef, error)
	LoadActivityChannelData(ctx context.Context, channel string) (storage.ActivityChannelSnapshot, bool, error)
	LoadActivitySiteData(ctx context.Context) (map[string]storage.ActivitySiteChannel, error)
}

// ActivityService records every chat message, command invocation and listener
// activation as raw events in SQLite and computes aggregates with queries.
type ActivityService struct {
	repo      ActivityRepository
	now       func() time.Time
	closeOnce sync.Once
}

var ActivityServiceInstance *ActivityService

func NewActivityService(repos ...ActivityRepository) {
	var repo ActivityRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	ActivityServiceInstance = newActivityService(repo)
	log.Println("[Activity] Service initialized")
}

func newActivityService(repo ActivityRepository) *ActivityService {
	return &ActivityService{
		repo: repo,
		now:  time.Now,
	}
}

// LogMessage records an incoming chat message. isCommand reports whether the
// message was a command invocation; the message is still counted as chat.
func (s *ActivityService) LogMessage(msg models.Message, isCommand bool) {
	if s == nil {
		return
	}
	s.record(s.eventFromMessage(msg, ActivityMessage, "", isCommand))
}

// LogCommand records a command that passed all checks and is about to run.
func (s *ActivityService) LogCommand(msg models.Message, name string) {
	if s == nil {
		return
	}
	s.record(s.eventFromMessage(msg, ActivityCommand, name, false))
}

// LogListener records a listener that ran and returned true, meaning it
// actually handled the message rather than just being checked.
func (s *ActivityService) LogListener(msg models.Message, name string) {
	if s == nil {
		return
	}
	s.record(s.eventFromMessage(msg, ActivityListener, name, false))
}

func (s *ActivityService) eventFromMessage(msg models.Message, kind ActivityKind, target string, isCommand bool) ActivityEvent {
	return ActivityEvent{
		Kind:      kind,
		Timestamp: s.now(),
		Channel:   msg.Channel,
		Platform:  msg.Platform,
		UserID:    msg.User.ID,
		Username:  msg.User.Name,
		Target:    target,
		IsCommand: isCommand,
	}
}

func (s *ActivityService) record(ev ActivityEvent) {
	if s == nil || s.repo == nil {
		return
	}
	input := storage.ActivityEventInput{
		Platform:    string(ev.Platform),
		Channel:     ev.Channel,
		Kind:        string(ev.Kind),
		TimestampNs: ev.Timestamp.UnixNano(),
		UserID:      ev.UserID,
		Username:    ev.Username,
		Target:      ev.Target,
		IsCommand:   ev.IsCommand,
	}
	if err := s.repo.InsertActivityEvent(context.Background(), input); err != nil {
		log.Println("[Activity] Failed to write event:", err)
	}
}

func channelActivityFromSnapshot(snapshot storage.ActivityChannelSnapshot) ChannelActivity {
	channel := ChannelActivity{
		Platform:      models.Platform(snapshot.Platform),
		Messages:      metricFromSnapshot(snapshot, "message"),
		Commands:      metricFromSnapshot(snapshot, "command"),
		Listeners:     metricFromSnapshot(snapshot, "listener"),
		CommandUsage:  copyCountMap(snapshot.Usage["command"]),
		ListenerUsage: copyCountMap(snapshot.Usage["listener"]),
		Users:         make(map[string]*ActivityUser, len(snapshot.Users)),
	}
	for username, user := range snapshot.Users {
		channel.Users[username] = &ActivityUser{
			Messages:            user.Messages,
			Commands:            user.Commands,
			ListenerActivations: user.ListenerActivations,
			FirstSeen:           timeFromNsPtr(user.FirstSeenNs),
			LastSeen:            timeFromNsPtr(user.LastSeenNs),
		}
	}
	return channel
}

func metricFromSnapshot(snapshot storage.ActivityChannelSnapshot, kind string) ActivityMetric {
	return ActivityMetric{
		Total:  snapshot.Totals[kind],
		Daily:  copyCountMap(snapshot.Days[kind]),
		Hourly: copyCountMap(snapshot.Hours[kind]),
	}
}

func copyCountMap(src map[string]int) map[string]int {
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// GlobalStats returns totals for every channel. Discord channels are included;
// consumers can filter by platform.
func (s *ActivityService) GlobalStats() GlobalActivityStats {
	stats := GlobalActivityStats{
		Channels:        make(map[string]ChannelActivitySummary),
		Commands:        make(map[string]int),
		Listeners:       make(map[string]int),
		DailyMessages:   make(map[string]int),
		HourlyMessages:  make(map[string]int),
		DailyCommands:   make(map[string]int),
		HourlyCommands:  make(map[string]int),
		DailyListeners:  make(map[string]int),
		HourlyListeners: make(map[string]int),
	}
	if s == nil || s.repo == nil {
		return stats
	}
	channels, err := s.repo.ListActivityChannels(context.Background())
	if err != nil {
		log.Println("[Activity] Failed to list channels:", err)
		return stats
	}
	seenUsers := make(map[string]struct{})
	for _, ref := range channels {
		snapshot, ok, err := s.repo.LoadActivityChannelData(context.Background(), ref.Channel)
		if err != nil {
			log.Printf("[Activity] Failed to load channel %s: %v", ref.Channel, err)
			continue
		}
		if !ok {
			continue
		}
		ch := channelActivityFromSnapshot(snapshot)
		name := strings.ToLower(ref.Channel)
		stats.ChannelCount++
		stats.TotalMessages += ch.Messages.Total
		stats.TotalCommands += ch.Commands.Total
		stats.TotalListenerActivations += ch.Listeners.Total
		stats.Channels[name] = ChannelActivitySummary{
			Platform:            ch.Platform,
			Messages:            ch.Messages.Total,
			Commands:            ch.Commands.Total,
			ListenerActivations: ch.Listeners.Total,
			Users:               len(ch.Users),
		}
		addCounts(stats.Commands, ch.CommandUsage)
		addCounts(stats.Listeners, ch.ListenerUsage)
		addCounts(stats.DailyMessages, ch.Messages.Daily)
		addCounts(stats.HourlyMessages, ch.Messages.Hourly)
		addCounts(stats.DailyCommands, ch.Commands.Daily)
		addCounts(stats.HourlyCommands, ch.Commands.Hourly)
		addCounts(stats.DailyListeners, ch.Listeners.Daily)
		addCounts(stats.HourlyListeners, ch.Listeners.Hourly)
		for username := range ch.Users {
			seenUsers[username] = struct{}{}
		}
	}
	stats.UniqueUsers = len(seenUsers)
	return stats
}

// SiteStats returns the lightweight per-channel aggregates used by the overview.
func (s *ActivityService) SiteStats() SiteActivityStats {
	stats := SiteActivityStats{Channels: make(map[string]SiteChannelActivity)}
	if s == nil || s.repo == nil {
		return stats
	}
	data, err := s.repo.LoadActivitySiteData(context.Background())
	if err != nil {
		log.Println("[Activity] Failed to load site activity data:", err)
		return stats
	}
	for name, channel := range data {
		stats.Channels[strings.ToLower(name)] = SiteChannelActivity{
			Platform:            models.Platform(channel.Platform),
			Messages:            channel.Totals["message"],
			Commands:            channel.Totals["command"],
			ListenerActivations: channel.Totals["listener"],
			Users:               len(channel.Users),
			CommandUsage:        channel.CommandUsage,
			ListenerUsage:       channel.ListenerUsage,
			UserNames:           channel.Users,
		}
	}
	return stats
}

// ChannelStats returns a copy of one channel's aggregate data.
func (s *ActivityService) ChannelStats(channel string) (ChannelActivity, bool) {
	if s == nil || s.repo == nil {
		return ChannelActivity{}, false
	}
	snapshot, ok, err := s.repo.LoadActivityChannelData(context.Background(), strings.ToLower(channel))
	if err != nil {
		log.Printf("[Activity] Failed to load channel %s: %v", channel, err)
		return ChannelActivity{}, false
	}
	if !ok {
		return ChannelActivity{}, false
	}
	return channelActivityFromSnapshot(snapshot), true
}

// UserStats returns one user's activity across every channel.
func (s *ActivityService) UserStats(username string) (UserActivityStats, bool) {
	stats := UserActivityStats{
		Username: strings.ToLower(username),
		Channels: make(map[string]*ActivityUser),
	}
	if s == nil || s.repo == nil {
		return stats, false
	}
	channels, err := s.repo.ListActivityChannels(context.Background())
	if err != nil {
		log.Println("[Activity] Failed to list channels:", err)
		return stats, false
	}
	for _, ref := range channels {
		snapshot, ok, err := s.repo.LoadActivityChannelData(context.Background(), ref.Channel)
		if err != nil || !ok {
			continue
		}
		user, ok := snapshot.Users[stats.Username]
		if !ok {
			continue
		}
		copied := &ActivityUser{
			Messages:            user.Messages,
			Commands:            user.Commands,
			ListenerActivations: user.ListenerActivations,
			FirstSeen:           timeFromNsPtr(user.FirstSeenNs),
			LastSeen:            timeFromNsPtr(user.LastSeenNs),
		}
		name := strings.ToLower(ref.Channel)
		stats.Channels[name] = copied
		stats.Messages += copied.Messages
		stats.Commands += copied.Commands
		stats.ListenerActivations += copied.ListenerActivations
	}
	return stats, len(stats.Channels) > 0
}

func addCounts(dst, src map[string]int) {
	for key, count := range src {
		dst[key] += count
	}
}

// Close is retained for the shutdown path; SQLite writes are committed when
// events are recorded.
func (s *ActivityService) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {})
}
