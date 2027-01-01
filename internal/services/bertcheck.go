package services

import (
	"context"
	"fmt"
	"log"
	"pizza-son/internal/storage"
	"regexp"
	"slices"
	"sync"
	"time"
)

var discordSnowflakeRe = regexp.MustCompile(`^\d{17,20}$`)
var discordEmojiRe = regexp.MustCompile(`^<a?:\w+:\d+>$`)

// IsDiscordChannel reports whether a bert data key is a Discord channel
// (Discord channel IDs are snowflakes). Discord channels are not part of
// the public stats, so every aggregate has to filter them the same way.
func IsDiscordChannel(name string) bool {
	return discordSnowflakeRe.MatchString(name)
}

// IsDiscordBert reports whether a bert name is a Discord custom emoji.
func IsDiscordBert(name string) bool {
	return discordEmojiRe.MatchString(name)
}

type BertRecord struct {
	Count           int       `json:"count"`
	ZazaCount       int       `json:"zaza_count"`
	ZazaLCount      int       `json:"zaza_l_count"`
	DoubleZazaCount int       `json:"double_zaza_count"`
	FirstSeen       time.Time `json:"first_seen"`
	LastSeen        time.Time `json:"last_seen"`
}

type GoldenzazabertEvent struct {
	Username  string    `json:"username"`
	Timestamp time.Time `json:"timestamp"`
}

// BertActivation is one individual bertcheck. Activations are kept in
// ChannelData.ActivationLog so administration tools can roll back a user's
// activity without having to guess from the hourly aggregates.
type BertActivation struct {
	Username   string    `json:"username"`
	Bert       string    `json:"bert"`
	Timestamp  time.Time `json:"timestamp"`
	IsZaza     bool      `json:"is_zaza,omitempty"`
	IsZazaL    bool      `json:"is_zaza_l,omitempty"`
	DoubleZaza bool      `json:"double_zaza,omitempty"`
}

type UserStats struct {
	TotalActivations  int                   `json:"total"`
	TotalZazas        int                   `json:"total_zazas"`
	TotalZazaLs       int                   `json:"total_zaza_ls"`
	TotalDoubleZazas  int                   `json:"total_double_zazas"`
	BertRecords       map[string]BertRecord `json:"bert_records"`
	DailyActivations  map[string]int        `json:"daily_activations"`
	HourlyActivations map[string]int        `json:"hourly_activations"`
	BertCounts        map[string]int        `json:"bert_counts,omitempty"` // legacy support for migrating
}

type ChannelData struct {
	Berts                []string              `json:"berts"`
	UserStats            map[string]UserStats  `json:"user_stats"`
	DailyActivations     map[string]int        `json:"daily_activations"`
	HourlyActivations    map[string]int        `json:"hourly_activations"`
	GoldenzazabertEvents []GoldenzazabertEvent `json:"goldenzazabert_events,omitempty"`
	ActivationLog        []BertActivation      `json:"activation_log,omitempty"`
}

// BertRepository is the small storage interface the bert service depends on.
type BertRepository interface {
	Path() string
	EnsureBertChannel(ctx context.Context, platform, channel string) error
	BertChannelExists(ctx context.Context, platform, channel string) (bool, error)
	ListBertChannels(ctx context.Context) ([]storage.BertChannelRef, error)
	ListBertChannelTotals(ctx context.Context) ([]storage.BertChannelTotal, error)
	ListBertCatalog(ctx context.Context, platform, channel string) ([]string, error)
	AddBertCatalog(ctx context.Context, platform, channel, name string) (bool, error)
	RemoveBertCatalog(ctx context.Context, platform, channel, name string) (bool, error)
	InsertBertActivation(ctx context.Context, platform, channel, username, bert string, timestampNs int64, isZaza, isZazaL, doubleZaza bool) error
	LoadBertChannelSummary(ctx context.Context, platform, channel string) (storage.BertChannelSummary, bool, error)
	LoadBertActivationLog(ctx context.Context, platform, channel string) ([]storage.BertActivationRow, error)
	ReplaceBertChannel(ctx context.Context, platform, channel string, input storage.BertChannelInput) error
	BackupDatabase(ctx context.Context, dest string) error
}

type BertService struct {
	Mu   sync.RWMutex
	repo BertRepository
	Data map[string]*ChannelData // legacy/in-memory test fallback when repo is nil
}

type BertStats struct {
	TotalBertchecks        int // times bertchecked
	MostCommonBert         string
	MostCommonCount        int
	BertsCollectedOutOfAll int // collected out of all berts count
	TotalBerts             int // all bert count
	ChannelTotalBertchecks int // total bertchecks done by all chatters
}

var BertServiceInstance *BertService

func NewBertService(repo BertRepository) *BertService {
	service := &BertService{repo: repo}
	if repo != nil {
		log.Println("[Bert] Service initialized (SQLite)")
	} else {
		log.Println("[Bert] Service initialized")
	}
	return service
}

func (s *BertService) platform(channel string) string {
	return storage.PlatformForChannel(channel)
}

func (s *BertService) GetBerts(channel string) []string {
	if s.repo != nil {
		names, err := s.repo.ListBertCatalog(context.Background(), s.platform(channel), channel)
		if err != nil {
			log.Printf("[Bert] Failed to load berts for %s: %v", channel, err)
			return []string{}
		}
		if names == nil {
			return []string{}
		}
		return names
	}

	s.Mu.RLock()
	defer s.Mu.RUnlock()
	if d, ok := s.Data[channel]; ok {
		return d.Berts
	}
	return []string{}
}

// GlobalTotalLocked returns the total number of bert activations across all
// channels the stats site reports on, i.e. Discord channels are excluded.
// The caller must hold s.Mu when using the in-memory fallback.
func (s *BertService) GlobalTotalLocked() int {
	if s.repo != nil {
		rows, err := s.repo.ListBertChannelTotals(context.Background())
		if err != nil {
			log.Println("[Bert] Failed to load global total:", err)
			return 0
		}
		total := 0
		for _, row := range rows {
			if IsDiscordChannel(row.Channel) {
				continue
			}
			total += int(row.Total)
		}
		return total
	}

	total := 0
	for chName, chData := range s.Data {
		if IsDiscordChannel(chName) || chData == nil {
			continue
		}
		for _, uStats := range chData.UserStats {
			total += uStats.TotalActivations
		}
	}
	return total
}

// RegisterActivation records a bert activation and returns the new global
// total as reported by the stats site.
func (s *BertService) RegisterActivation(channel, user, bert string, isZaza, isZazaL, bothZaza bool) int {
	s.Mu.Lock()
	defer s.Mu.Unlock()

	if s.repo != nil {
		now := time.Now()
		if err := s.repo.InsertBertActivation(context.Background(), s.platform(channel), channel, user, bert, now.UnixNano(), isZaza, isZazaL, bothZaza); err != nil {
			log.Printf("[Bert] Failed to record activation: %v", err)
		}
		s.broadcastActivation(channel, user, bert, isZaza, isZazaL)
		return s.globalTotalNoLock()
	}

	s.ensureChannel(channel)
	now := time.Now()
	dateStr := bertDayKey(now)
	hourStr := bertHourKey(now)

	chData := s.Data[channel]

	if chData.DailyActivations == nil {
		chData.DailyActivations = make(map[string]int)
	}
	chData.DailyActivations[dateStr]++

	if chData.HourlyActivations == nil {
		chData.HourlyActivations = make(map[string]int)
	}
	chData.HourlyActivations[hourStr]++

	stats := chData.UserStats[user]
	if stats.BertRecords == nil {
		stats.BertRecords = make(map[string]BertRecord)
	}
	if stats.DailyActivations == nil {
		stats.DailyActivations = make(map[string]int)
	}
	if stats.HourlyActivations == nil {
		stats.HourlyActivations = make(map[string]int)
	}

	record := stats.BertRecords[bert]
	if record.Count == 0 {
		record.FirstSeen = now
	}
	record.Count++
	record.LastSeen = now

	if isZaza {
		record.ZazaCount++
		stats.TotalZazas++
	}
	if isZazaL {
		record.ZazaLCount++
		stats.TotalZazaLs++
	}
	if bothZaza {
		record.DoubleZazaCount++
		stats.TotalDoubleZazas++
	}

	stats.BertRecords[bert] = record
	stats.TotalActivations++
	stats.DailyActivations[dateStr]++
	stats.HourlyActivations[hourStr]++

	chData.UserStats[user] = stats

	chData.ActivationLog = append(chData.ActivationLog, BertActivation{
		Username:   user,
		Bert:       bert,
		Timestamp:  now,
		IsZaza:     isZaza,
		IsZazaL:    isZazaL,
		DoubleZaza: bothZaza,
	})

	if bert == "goldenzazabert" {
		if chData.GoldenzazabertEvents == nil {
			chData.GoldenzazabertEvents = []GoldenzazabertEvent{}
		}
		chData.GoldenzazabertEvents = append(chData.GoldenzazabertEvents, GoldenzazabertEvent{
			Username:  user,
			Timestamp: now,
		})
	}

	s.broadcastActivation(channel, user, bert, isZaza, isZazaL)
	return s.globalTotalNoLock()
}

func (s *BertService) broadcastActivation(channel, user, bert string, isZaza, isZazaL bool) {
	var emoteID string
	var emoteIDs []string
	if SevenTVServiceInstance != nil {
		emoteID = SevenTVServiceInstance.GetEmoteID(channel, bert)
		if bert == "BigBert" {
			id1 := SevenTVServiceInstance.GetEmoteID(channel, "bigbert1")
			id2 := SevenTVServiceInstance.GetEmoteID(channel, "bigbert2")
			if id1 != "" && id2 != "" {
				emoteIDs = []string{id1, id2}
			}
		}
	}
	LiveFeedInstance.Broadcast(user, channel, bert, emoteID, emoteIDs, isZaza, isZazaL)
}

func (s *BertService) globalTotalNoLock() int {
	if s.repo != nil {
		rows, err := s.repo.ListBertChannelTotals(context.Background())
		if err != nil {
			log.Println("[Bert] Failed to load global total:", err)
			return 0
		}
		total := 0
		for _, row := range rows {
			if IsDiscordChannel(row.Channel) {
				continue
			}
			total += int(row.Total)
		}
		return total
	}
	total := 0
	for chName, chData := range s.Data {
		if IsDiscordChannel(chName) || chData == nil {
			continue
		}
		for _, uStats := range chData.UserStats {
			total += uStats.TotalActivations
		}
	}
	return total
}

func (s *BertService) AddBert(channel, name string) {
	if s.repo != nil {
		if _, err := s.repo.AddBertCatalog(context.Background(), s.platform(channel), channel, name); err != nil {
			log.Printf("[Bert] Failed to add bert %q to %s: %v", name, channel, err)
		}
		return
	}

	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.ensureChannel(channel)
	if slices.Contains(s.Data[channel].Berts, name) {
		return
	}
	s.Data[channel].Berts = append(s.Data[channel].Berts, name)
}

func (s *BertService) RemoveBert(channel, name string) bool {
	if s.repo != nil {
		removed, err := s.repo.RemoveBertCatalog(context.Background(), s.platform(channel), channel, name)
		if err != nil {
			log.Printf("[Bert] Failed to remove bert %q from %s: %v", name, channel, err)
			return false
		}
		return removed
	}

	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.ensureChannel(channel)
	originalLen := len(s.Data[channel].Berts)
	newBerts := []string{}
	for _, b := range s.Data[channel].Berts {
		if b != name {
			newBerts = append(newBerts, b)
		}
	}
	s.Data[channel].Berts = newBerts
	return len(newBerts) < originalLen
}

func (s *BertService) GetUserStats(channel, user string) BertStats {
	if s.repo != nil {
		summary, ok, err := s.repo.LoadBertChannelSummary(context.Background(), s.platform(channel), channel)
		if err != nil {
			log.Printf("[Bert] Failed to load channel %s: %v", channel, err)
			return BertStats{}
		}
		if !ok {
			return BertStats{}
		}
		return bertStatsFromSummary(summary, user)
	}

	s.Mu.RLock()
	defer s.Mu.RUnlock()

	data, ok := s.Data[channel]
	if !ok || data == nil {
		return BertStats{}
	}

	activeBerts := make(map[string]bool, len(data.Berts))
	for _, b := range data.Berts {
		activeBerts[b] = true
	}

	channelTotal := 0
	for _, uStats := range data.UserStats {
		channelTotal += uStats.TotalActivations
	}

	stats, ok := data.UserStats[user]
	if !ok {
		return BertStats{
			TotalBerts:             len(data.Berts),
			ChannelTotalBertchecks: channelTotal,
		}
	}

	bestBert, max := "", -1
	collectedBerts := 0
	for bert, record := range stats.BertRecords {
		if record.Count > max {
			max = record.Count
			bestBert = bert
		}
		if activeBerts[bert] {
			collectedBerts++
		}
	}

	return BertStats{
		TotalBertchecks:        stats.TotalActivations,
		MostCommonBert:         bestBert,
		MostCommonCount:        max,
		BertsCollectedOutOfAll: collectedBerts,
		TotalBerts:             len(data.Berts),
		ChannelTotalBertchecks: channelTotal,
	}
}

func bertStatsFromSummary(summary storage.BertChannelSummary, user string) BertStats {
	activeBerts := make(map[string]bool, len(summary.Berts))
	for _, b := range summary.Berts {
		activeBerts[b] = true
	}

	channelTotal := 0
	found := false
	for _, u := range summary.Users {
		channelTotal += u.TotalActivations
		if u.Username == user {
			found = true
		}
	}
	if !found {
		return BertStats{
			TotalBerts:             len(summary.Berts),
			ChannelTotalBertchecks: channelTotal,
		}
	}
	totalActivations := 0
	for _, u := range summary.Users {
		if u.Username == user {
			totalActivations = u.TotalActivations
			break
		}
	}
	bestBert, max := "", -1
	collected := 0
	for _, rec := range summary.Records {
		if rec.Username != user {
			continue
		}
		if rec.Count > max {
			max = rec.Count
			bestBert = rec.Bert
		}
		if activeBerts[rec.Bert] {
			collected++
		}
	}
	return BertStats{
		TotalBertchecks:        totalActivations,
		MostCommonBert:         bestBert,
		MostCommonCount:        max,
		BertsCollectedOutOfAll: collected,
		TotalBerts:             len(summary.Berts),
		ChannelTotalBertchecks: channelTotal,
	}
}

func (s *BertService) ensureChannel(channel string) {
	if _, ok := s.Data[channel]; !ok {
		s.Data[channel] = &ChannelData{
			Berts:             []string{},
			UserStats:         make(map[string]UserStats),
			DailyActivations:  make(map[string]int),
			HourlyActivations: make(map[string]int),
		}
	}
}

// SnapshotChannels returns all channels as combined ChannelData. The
// production path reads aggregates from SQLite; the in-memory fallback is
// kept for existing tests that construct a service with Data directly.
func (s *BertService) SnapshotChannels() map[string]*ChannelData {
	if s == nil {
		return nil
	}
	if s.repo == nil {
		return s.Data
	}

	ctx := context.Background()
	channels, err := s.repo.ListBertChannels(ctx)
	if err != nil {
		log.Println("[Bert] Failed to list channels:", err)
		return map[string]*ChannelData{}
	}
	out := make(map[string]*ChannelData, len(channels))
	for _, ref := range channels {
		summary, ok, err := s.repo.LoadBertChannelSummary(ctx, ref.Platform, ref.Channel)
		if err != nil {
			log.Printf("[Bert] Failed to load channel %s: %v", ref.Channel, err)
			continue
		}
		if !ok {
			continue
		}
		out[ref.Channel] = channelDataFromSummary(summary, nil)
	}
	return out
}

func (s *BertService) ChannelSnapshot(channel string) (*ChannelData, bool) {
	return s.channelSnapshot(channel, false)
}

func (s *BertService) ChannelSnapshotWithLog(channel string) (*ChannelData, bool) {
	return s.channelSnapshot(channel, true)
}

func (s *BertService) channelSnapshot(channel string, withLog bool) (*ChannelData, bool) {
	if s == nil {
		return nil, false
	}
	if s.repo == nil {
		s.Mu.RLock()
		defer s.Mu.RUnlock()
		ch, ok := s.Data[channel]
		return ch, ok && ch != nil
	}

	ctx := context.Background()
	platform := s.platform(channel)
	summary, ok, err := s.repo.LoadBertChannelSummary(ctx, platform, channel)
	if err != nil {
		log.Printf("[Bert] Failed to load channel %s: %v", channel, err)
		return nil, false
	}
	if !ok {
		return nil, false
	}
	var logRows []storage.BertActivationRow
	if withLog {
		logRows, err = s.repo.LoadBertActivationLog(ctx, platform, channel)
		if err != nil {
			log.Printf("[Bert] Failed to load activation log for %s: %v", channel, err)
			return nil, false
		}
	}
	return channelDataFromSummary(summary, logRows), true
}

func channelDataFromSummary(summary storage.BertChannelSummary, logRows []storage.BertActivationRow) *ChannelData {
	ch := &ChannelData{
		Berts:                append([]string{}, summary.Berts...),
		UserStats:            make(map[string]UserStats),
		DailyActivations:     make(map[string]int, len(summary.ChannelDays)),
		HourlyActivations:    make(map[string]int, len(summary.ChannelHours)),
		GoldenzazabertEvents: make([]GoldenzazabertEvent, 0, len(summary.GoldEvents)),
	}
	if ch.Berts == nil {
		ch.Berts = []string{}
	}
	for key, count := range summary.ChannelDays {
		ch.DailyActivations[key] = count
	}
	for key, count := range summary.ChannelHours {
		ch.HourlyActivations[key] = count
	}
	for _, u := range summary.Users {
		stats := ch.UserStats[u.Username]
		stats.TotalActivations = u.TotalActivations
		stats.TotalZazas = u.TotalZazas
		stats.TotalZazaLs = u.TotalZazaLs
		stats.TotalDoubleZazas = u.TotalDoubleZazas
		if stats.BertRecords == nil {
			stats.BertRecords = make(map[string]BertRecord)
		}
		if stats.DailyActivations == nil {
			stats.DailyActivations = make(map[string]int)
		}
		if stats.HourlyActivations == nil {
			stats.HourlyActivations = make(map[string]int)
		}
		ch.UserStats[u.Username] = stats
	}
	for _, rec := range summary.Records {
		stats := ch.UserStats[rec.Username]
		if stats.BertRecords == nil {
			stats.BertRecords = make(map[string]BertRecord)
		}
		if stats.DailyActivations == nil {
			stats.DailyActivations = make(map[string]int)
		}
		if stats.HourlyActivations == nil {
			stats.HourlyActivations = make(map[string]int)
		}
		stats.BertRecords[rec.Bert] = BertRecord{
			Count:           rec.Count,
			ZazaCount:       rec.ZazaCount,
			ZazaLCount:      rec.ZazaLCount,
			DoubleZazaCount: rec.DoubleZazaCount,
			FirstSeen:       timeFromNsPtr(rec.FirstSeenNs),
			LastSeen:        timeFromNsPtr(rec.LastSeenNs),
		}
		ch.UserStats[rec.Username] = stats
	}
	for username, hours := range summary.UserHours {
		stats := ch.UserStats[username]
		if stats.BertRecords == nil {
			stats.BertRecords = make(map[string]BertRecord)
		}
		if stats.DailyActivations == nil {
			stats.DailyActivations = make(map[string]int)
		}
		if stats.HourlyActivations == nil {
			stats.HourlyActivations = make(map[string]int)
		}
		for key, count := range hours {
			stats.HourlyActivations[key] = count
		}
		ch.UserStats[username] = stats
	}
	for username, days := range summary.UserDays {
		stats := ch.UserStats[username]
		if stats.BertRecords == nil {
			stats.BertRecords = make(map[string]BertRecord)
		}
		if stats.DailyActivations == nil {
			stats.DailyActivations = make(map[string]int)
		}
		if stats.HourlyActivations == nil {
			stats.HourlyActivations = make(map[string]int)
		}
		for key, count := range days {
			stats.DailyActivations[key] = count
		}
		ch.UserStats[username] = stats
	}
	for _, event := range summary.GoldEvents {
		ch.GoldenzazabertEvents = append(ch.GoldenzazabertEvents, GoldenzazabertEvent{
			Username:  event.Username,
			Timestamp: time.Unix(0, event.TimestampNs).In(time.Local),
		})
	}
	if logRows != nil {
		ch.ActivationLog = make([]BertActivation, 0, len(logRows))
		for _, row := range logRows {
			ch.ActivationLog = append(ch.ActivationLog, BertActivation{
				Username:   row.Username,
				Bert:       row.Bert,
				Timestamp:  time.Unix(0, row.TimestampNs).In(time.Local),
				IsZaza:     row.IsZaza,
				IsZazaL:    row.IsZazaL,
				DoubleZaza: row.DoubleZaza,
			})
		}
	}
	return ch
}

func timeFromNsPtr(ns *int64) time.Time {
	if ns == nil {
		return time.Time{}
	}
	return time.Unix(0, *ns).In(time.Local)
}

func nsPtrFromTime(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	ns := t.UnixNano()
	return &ns
}

func bertChannelInputFromData(ch *ChannelData) storage.BertChannelInput {
	input := storage.BertChannelInput{
		Berts:                append([]string{}, ch.Berts...),
		UserStats:            make(map[string]storage.BertUserInput, len(ch.UserStats)),
		DailyActivations:     copyIntMap(ch.DailyActivations),
		HourlyActivations:    copyIntMap(ch.HourlyActivations),
		GoldenzazabertEvents: make([]storage.BertGoldEvent, 0, len(ch.GoldenzazabertEvents)),
		ActivationLog:        make([]storage.BertActivationInput, 0, len(ch.ActivationLog)),
	}
	for user, stats := range ch.UserStats {
		u := storage.BertUserInput{
			TotalActivations:  stats.TotalActivations,
			TotalZazas:        stats.TotalZazas,
			TotalZazaLs:       stats.TotalZazaLs,
			TotalDoubleZazas:  stats.TotalDoubleZazas,
			BertRecords:       make(map[string]storage.BertRecordInput, len(stats.BertRecords)),
			DailyActivations:  copyIntMap(stats.DailyActivations),
			HourlyActivations: copyIntMap(stats.HourlyActivations),
		}
		for bert, rec := range stats.BertRecords {
			u.BertRecords[bert] = storage.BertRecordInput{
				Count:           rec.Count,
				ZazaCount:       rec.ZazaCount,
				ZazaLCount:      rec.ZazaLCount,
				DoubleZazaCount: rec.DoubleZazaCount,
				FirstSeenNs:     nsPtrFromTime(rec.FirstSeen),
				LastSeenNs:      nsPtrFromTime(rec.LastSeen),
			}
		}
		input.UserStats[user] = u
	}
	for _, event := range ch.GoldenzazabertEvents {
		ns := event.Timestamp.UnixNano()
		input.GoldenzazabertEvents = append(input.GoldenzazabertEvents, storage.BertGoldEvent{
			Username: event.Username, TimestampNs: ns,
		})
	}
	for _, activation := range ch.ActivationLog {
		input.ActivationLog = append(input.ActivationLog, storage.BertActivationInput{
			Username:    activation.Username,
			Bert:        activation.Bert,
			TimestampNs: activation.Timestamp.UnixNano(),
			IsZaza:      activation.IsZaza,
			IsZazaL:     activation.IsZazaL,
			DoubleZaza:  activation.DoubleZaza,
		})
	}
	return input
}

func copyIntMap(src map[string]int) map[string]int {
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (s *BertService) persistChannel(channel string, data *ChannelData) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.ReplaceBertChannel(context.Background(), s.platform(channel), channel, bertChannelInputFromData(data))
}

func (s *BertService) adminBackupPath() (string, error) {
	if s.repo == nil {
		return "", nil
	}
	path := s.repo.Path()
	if path == "" {
		return "", nil
	}
	return fmt.Sprintf("%s.bak-%s", path, time.Now().Format("20060102-150405.000000000")), nil
}

func (s *BertService) backupForAdminChange() (string, error) {
	dest, err := s.adminBackupPath()
	if err != nil || dest == "" {
		return dest, err
	}
	if err := s.repo.BackupDatabase(context.Background(), dest); err != nil {
		return "", err
	}
	log.Printf("[Bert] Admin backup written to %s", dest)
	return dest, nil
}
