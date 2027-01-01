package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pizza-son/internal/storage"
	"sort"
	"strings"
	"time"
)

type legacyBertRecord struct {
	Count           int       `json:"count"`
	ZazaCount       int       `json:"zaza_count"`
	ZazaLCount      int       `json:"zaza_l_count"`
	DoubleZazaCount int       `json:"double_zaza_count"`
	FirstSeen       time.Time `json:"first_seen"`
	LastSeen        time.Time `json:"last_seen"`
}

type legacyGoldEvent struct {
	Username  string    `json:"username"`
	Timestamp time.Time `json:"timestamp"`
}

type legacyBertActivation struct {
	Username   string    `json:"username"`
	Bert       string    `json:"bert"`
	Timestamp  time.Time `json:"timestamp"`
	IsZaza     bool      `json:"is_zaza,omitempty"`
	IsZazaL    bool      `json:"is_zaza_l,omitempty"`
	DoubleZaza bool      `json:"double_zaza,omitempty"`
}

type legacyUserStats struct {
	TotalActivations  int                         `json:"total"`
	TotalZazas        int                         `json:"total_zazas"`
	TotalZazaLs       int                         `json:"total_zaza_ls"`
	TotalDoubleZazas  int                         `json:"total_double_zazas"`
	BertRecords       map[string]legacyBertRecord `json:"bert_records"`
	DailyActivations  map[string]int              `json:"daily_activations"`
	HourlyActivations map[string]int              `json:"hourly_activations"`
	BertCounts        map[string]int              `json:"bert_counts,omitempty"`
}

type legacyBertChannel struct {
	Berts                []string                   `json:"berts"`
	UserStats            map[string]legacyUserStats `json:"user_stats"`
	DailyActivations     map[string]int             `json:"daily_activations"`
	HourlyActivations    map[string]int             `json:"hourly_activations"`
	GoldenzazabertEvents []legacyGoldEvent          `json:"goldenzazabert_events,omitempty"`
	ActivationLog        []legacyBertActivation     `json:"activation_log,omitempty"`
}

func importBertFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	fs := FileSummary{Kind: "bert_stats_json"}
	fullPath := filepath.Join(dataDir, "bertcheck", "stats.json")
	data, err := os.ReadFile(fullPath)
	if err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, fmt.Errorf("read %s: %w", fullPath, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		fs.Status = "ok"
		return fs, nil
	}

	var legacy map[string]*legacyBertChannel
	if err := json.Unmarshal(data, &legacy); err != nil {
		line, col := jsonErrorPosition(data, err)
		msg := fmt.Sprintf("%s:%d:%d: %v", filepath.Join("bertcheck", "stats.json"), line, col, err)
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = msg
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = msg
		return fs, errors.New(msg)
	}

	channels := make([]string, 0, len(legacy))
	for channel := range legacy {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	resolver := buildLegacyBertZoneResolver(legacy)
	now := time.Now()
	for _, channel := range channels {
		ch := legacy[channel]
		if ch == nil {
			continue
		}
		migrateLegacyBertCounts(ch, now)
		platform := storage.PlatformForChannel(channel)
		channelWarnings, err := prepareLegacyBertTimelines(channel, ch, resolver)
		if err != nil {
			fs.Status = "error"
			fs.Message = fmt.Sprintf("%s channel %s: %v", filepath.Join("bertcheck", "stats.json"), channel, err)
			return fs, fmt.Errorf("%s channel %s: %w", filepath.Join("bertcheck", "stats.json"), channel, err)
		}
		input := bertInputFromLegacy(ch)
		dbWarnings, err := db.ReplaceBertChannelWithWarnings(ctx, platform, channel, input)
		if err != nil {
			fs.Status = "error"
			fs.Message = fmt.Sprintf("%s channel %s: %v", filepath.Join("bertcheck", "stats.json"), channel, err)
			return fs, fmt.Errorf("%s channel %s: %w", filepath.Join("bertcheck", "stats.json"), channel, err)
		}
		channelWarnings = append(channelWarnings, dbWarnings...)
		fs.Warnings = append(fs.Warnings, channelWarnings...)
		summary, ok, err := db.LoadBertChannelSummary(ctx, platform, channel)
		if err != nil || !ok {
			fs.Status = "error"
			msg := fmt.Sprintf("verify channel %s: not found or load failed: %v", channel, err)
			fs.Message = msg
			return fs, errors.New(msg)
		}
		logRows, err := db.LoadBertActivationLog(ctx, platform, channel)
		if err != nil {
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, fmt.Errorf("verify channel %s activation log: %w", channel, err)
		}
		if len(channelWarnings) == 0 {
			if err := verifyBertChannel(summary, logRows, ch); err != nil {
				fs.Status = "error"
				fs.Message = fmt.Sprintf("verify channel %s: %v", channel, err)
				return fs, fmt.Errorf("verify channel %s: %w", channel, err)
			}
		} else if err := verifyBertActivationLog(logRows, ch.ActivationLog); err != nil {
			fs.Status = "error"
			fs.Message = fmt.Sprintf("verify channel %s: %v", channel, err)
			return fs, fmt.Errorf("verify channel %s: %w", channel, err)
		}

		oldTotal := 0
		for _, st := range ch.UserStats {
			oldTotal += st.TotalActivations
		}
		newTotal := 0
		for _, u := range summary.Users {
			newTotal += u.TotalActivations
		}
		rawEvents := len(logRows)
		baseline := newTotal - rawEvents
		if baseline < 0 {
			baseline = 0
		}
		recCount := oldTotal
		cs := ChannelSummary{
			Platform:        platform,
			Channel:         channel,
			RecordsRead:     recCount,
			RecordsInserted: newTotal,
			RecordsSkipped:  0,
			OldTotal:        oldTotal,
			NewTotal:        newTotal,
			RawEvents:       rawEvents,
			Baseline:        baseline,
		}
		fs.Channels = append(fs.Channels, cs)
		fs.RecordsRead += cs.RecordsRead
		fs.RecordsInserted += cs.RecordsInserted
		fs.RecordsSkipped += cs.RecordsSkipped
		fs.OldTotal += cs.OldTotal
		fs.NewTotal += cs.NewTotal
	}
	fs.Status = "ok"
	return fs, nil
}

func buildLegacyBertZoneResolver(legacy map[string]*legacyBertChannel) *legacyZoneResolver {
	resolver := newLegacyZoneResolver()
	for _, ch := range legacy {
		if ch == nil {
			continue
		}
		for _, act := range ch.ActivationLog {
			resolver.add(act.Timestamp)
		}
		for _, ev := range ch.GoldenzazabertEvents {
			resolver.add(ev.Timestamp)
		}
		for _, st := range ch.UserStats {
			for _, rec := range st.BertRecords {
				resolver.add(rec.FirstSeen)
				resolver.add(rec.LastSeen)
			}
		}
	}
	resolver.finalize()
	return resolver
}

func prepareLegacyBertTimelines(channel string, ch *legacyBertChannel, resolver *legacyZoneResolver) ([]string, error) {
	if !resolver.active() {
		return nil, nil
	}
	rawChannelDist := make(map[string]map[string]int)
	rawUserDist := make(map[string]map[string]map[string]int)
	for _, act := range ch.ActivationLog {
		if act.Timestamp.IsZero() {
			continue
		}
		oldKey := legacyHourKey(act.Timestamp)
		newKey := currentHourKey(act.Timestamp)
		if rawChannelDist[oldKey] == nil {
			rawChannelDist[oldKey] = make(map[string]int)
		}
		rawChannelDist[oldKey][newKey]++
		if rawUserDist[act.Username] == nil {
			rawUserDist[act.Username] = make(map[string]map[string]int)
		}
		if rawUserDist[act.Username][oldKey] == nil {
			rawUserDist[act.Username][oldKey] = make(map[string]int)
		}
		rawUserDist[act.Username][oldKey][newKey]++
	}

	var warnings []string
	scope := fmt.Sprintf("bert aggregate for channel %q", channel)
	oldChannelHourly := ch.HourlyActivations
	convertedChannelHourly, err := convertLegacyHourlyMap(oldChannelHourly, rawChannelDist, resolver, scope, &warnings)
	if err != nil {
		return warnings, err
	}
	convertedChannelDaily, err := convertLegacyDailyMap(
		ch.DailyActivations, oldChannelHourly, convertedChannelHourly, rawChannelDist, resolver, scope, &warnings)
	if err != nil {
		return warnings, err
	}
	ch.HourlyActivations = convertedChannelHourly
	ch.DailyActivations = convertedChannelDaily

	for user, st := range ch.UserStats {
		userScope := fmt.Sprintf("bert aggregate for channel %q user %q", channel, user)
		oldUserHourly := st.HourlyActivations
		convertedUserHourly, err := convertLegacyHourlyMap(oldUserHourly, rawUserDist[user], resolver, userScope, &warnings)
		if err != nil {
			return warnings, err
		}
		convertedUserDaily, err := convertLegacyDailyMap(
			st.DailyActivations, oldUserHourly, convertedUserHourly, rawUserDist[user], resolver, userScope, &warnings)
		if err != nil {
			return warnings, err
		}
		st.HourlyActivations = convertedUserHourly
		st.DailyActivations = convertedUserDaily
		ch.UserStats[user] = st
	}
	return warnings, nil
}

func migrateLegacyBertCounts(ch *legacyBertChannel, now time.Time) {
	for username, stats := range ch.UserStats {
		if len(stats.BertCounts) == 0 {
			continue
		}
		if stats.BertRecords == nil {
			stats.BertRecords = make(map[string]legacyBertRecord)
		}
		for bert, count := range stats.BertCounts {
			stats.BertRecords[bert] = legacyBertRecord{
				Count:     count,
				FirstSeen: now,
				LastSeen:  now,
			}
		}
		stats.BertCounts = nil
		ch.UserStats[username] = stats
	}
}

func bertInputFromLegacy(ch *legacyBertChannel) storage.BertChannelInput {
	input := storage.BertChannelInput{
		Berts:                append([]string{}, ch.Berts...),
		UserStats:            make(map[string]storage.BertUserInput, len(ch.UserStats)),
		DailyActivations:     copyIntMap(ch.DailyActivations),
		HourlyActivations:    copyIntMap(ch.HourlyActivations),
		GoldenzazabertEvents: make([]storage.BertGoldEvent, 0, len(ch.GoldenzazabertEvents)),
		ActivationLog:        make([]storage.BertActivationInput, 0, len(ch.ActivationLog)),
	}
	for user, st := range ch.UserStats {
		u := storage.BertUserInput{
			TotalActivations:  st.TotalActivations,
			TotalZazas:        st.TotalZazas,
			TotalZazaLs:       st.TotalZazaLs,
			TotalDoubleZazas:  st.TotalDoubleZazas,
			BertRecords:       make(map[string]storage.BertRecordInput, len(st.BertRecords)),
			DailyActivations:  copyIntMap(st.DailyActivations),
			HourlyActivations: copyIntMap(st.HourlyActivations),
		}
		for bert, rec := range st.BertRecords {
			u.BertRecords[bert] = storage.BertRecordInput{
				Count:           rec.Count,
				ZazaCount:       rec.ZazaCount,
				ZazaLCount:      rec.ZazaLCount,
				DoubleZazaCount: rec.DoubleZazaCount,
				FirstSeenNs:     timeNsPtr(rec.FirstSeen),
				LastSeenNs:      timeNsPtr(rec.LastSeen),
			}
		}
		input.UserStats[user] = u
	}
	for _, ev := range ch.GoldenzazabertEvents {
		input.GoldenzazabertEvents = append(input.GoldenzazabertEvents, storage.BertGoldEvent{
			Username: ev.Username, TimestampNs: ev.Timestamp.UnixNano(),
		})
	}
	for _, act := range ch.ActivationLog {
		input.ActivationLog = append(input.ActivationLog, storage.BertActivationInput{
			Username:    act.Username,
			Bert:        act.Bert,
			TimestampNs: act.Timestamp.UnixNano(),
			IsZaza:      act.IsZaza,
			IsZazaL:     act.IsZazaL,
			DoubleZaza:  act.DoubleZaza,
		})
	}
	return input
}

func timeNsPtr(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	ns := t.UnixNano()
	return &ns
}

func copyIntMap(src map[string]int) map[string]int {
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func verifyBertChannel(summary storage.BertChannelSummary, logRows []storage.BertActivationRow, ch *legacyBertChannel) error {
	if !equalStrings(summary.Berts, ch.Berts) {
		return fmt.Errorf("berts mismatch: got %v, want %v", summary.Berts, ch.Berts)
	}

	// Users/totals.
	gotUsers := make(map[string]storage.BertUserTotal, len(summary.Users))
	for _, u := range summary.Users {
		gotUsers[u.Username] = u
	}
	if len(gotUsers) != len(ch.UserStats) {
		return fmt.Errorf("user count mismatch: got %d, want %d", len(gotUsers), len(ch.UserStats))
	}
	for user, want := range ch.UserStats {
		got, ok := gotUsers[user]
		if !ok {
			return fmt.Errorf("missing user %q", user)
		}
		if got.TotalActivations != want.TotalActivations ||
			got.TotalZazas != want.TotalZazas ||
			got.TotalZazaLs != want.TotalZazaLs ||
			got.TotalDoubleZazas != want.TotalDoubleZazas {
			return fmt.Errorf("user %q totals mismatch: got %+v, want total=%d zazas=%d zaza_ls=%d double=%d",
				user, got, want.TotalActivations, want.TotalZazas, want.TotalZazaLs, want.TotalDoubleZazas)
		}
	}

	// Records.
	gotRecords := make(map[string]storage.BertUserRecord, len(summary.Records))
	for _, rec := range summary.Records {
		gotRecords[rec.Username+"\x00"+rec.Bert] = rec
	}
	wantRecordCount := 0
	for _, st := range ch.UserStats {
		wantRecordCount += len(st.BertRecords)
	}
	if len(gotRecords) != wantRecordCount {
		return fmt.Errorf("bert record count mismatch: got %d, want %d", len(gotRecords), wantRecordCount)
	}
	for user, st := range ch.UserStats {
		for bert, want := range st.BertRecords {
			got, ok := gotRecords[user+"\x00"+bert]
			if !ok {
				return fmt.Errorf("missing bert record %s/%s", user, bert)
			}
			if got.Count != want.Count || got.ZazaCount != want.ZazaCount ||
				got.ZazaLCount != want.ZazaLCount || got.DoubleZazaCount != want.DoubleZazaCount {
				return fmt.Errorf("bert record %s/%s mismatch: got %+v, want %+v", user, bert, got, want)
			}
			if !sameNsPtr(got.FirstSeenNs, timeNsPtr(want.FirstSeen)) || !sameNsPtr(got.LastSeenNs, timeNsPtr(want.LastSeen)) {
				return fmt.Errorf("bert record %s/%s timestamps mismatch", user, bert)
			}
		}
	}

	// Timelines.
	if !equalIntMapIgnoringZero(summary.ChannelHours, ch.HourlyActivations) {
		return fmt.Errorf("channel hourly timeline mismatch: got %v, want %v", summary.ChannelHours, ch.HourlyActivations)
	}
	if !equalIntMapIgnoringZero(summary.ChannelDays, ch.DailyActivations) {
		return fmt.Errorf("channel daily timeline mismatch: got %v, want %v", summary.ChannelDays, ch.DailyActivations)
	}
	for user, st := range ch.UserStats {
		if !equalIntMapIgnoringZero(summary.UserHours[user], st.HourlyActivations) {
			return fmt.Errorf("user %q hourly timeline mismatch: got %v, want %v", user, summary.UserHours[user], st.HourlyActivations)
		}
		if !equalIntMapIgnoringZero(summary.UserDays[user], st.DailyActivations) {
			return fmt.Errorf("user %q daily timeline mismatch: got %v, want %v", user, summary.UserDays[user], st.DailyActivations)
		}
	}

	// Gold events.
	if len(summary.GoldEvents) != len(ch.GoldenzazabertEvents) {
		return fmt.Errorf("goldenzazabert event count mismatch: got %d, want %d", len(summary.GoldEvents), len(ch.GoldenzazabertEvents))
	}
	for i, want := range ch.GoldenzazabertEvents {
		got := summary.GoldEvents[i]
		if got.Username != want.Username || got.TimestampNs != want.Timestamp.UnixNano() {
			return fmt.Errorf("goldenzazabert event %d mismatch: got %+v, want %s %s", i, got, want.Username, want.Timestamp)
		}
	}

	// Activation log.
	return verifyBertActivationLog(logRows, ch.ActivationLog)
}

func verifyBertActivationLog(logRows []storage.BertActivationRow, want []legacyBertActivation) error {
	if len(logRows) != len(want) {
		return fmt.Errorf("activation log count mismatch: got %d, want %d", len(logRows), len(want))
	}
	for i, expected := range want {
		got := logRows[i]
		if got.Username != expected.Username || got.Bert != expected.Bert ||
			got.TimestampNs != expected.Timestamp.UnixNano() ||
			got.IsZaza != expected.IsZaza || got.IsZazaL != expected.IsZazaL || got.DoubleZaza != expected.DoubleZaza {
			return fmt.Errorf("activation log row %d mismatch: got %+v, want %+v", i, got, expected)
		}
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameNsPtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func equalIntMapIgnoringZero(got, want map[string]int) bool {
	normalize := func(m map[string]int) map[string]int {
		out := make(map[string]int, len(m))
		for k, v := range m {
			if v != 0 {
				out[k] = v
			}
		}
		return out
	}
	g := normalize(got)
	w := normalize(want)
	if len(g) != len(w) {
		return false
	}
	for k, v := range w {
		if g[k] != v {
			return false
		}
	}
	return true
}

func jsonErrorPosition(data []byte, err error) (int, int) {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		offset := int(syn.Offset)
		if offset > len(data) {
			offset = len(data)
		}
		if offset < 0 {
			offset = 0
		}
		line := 1 + strings.Count(string(data[:offset]), "\n")
		lastNL := strings.LastIndex(string(data[:offset]), "\n")
		col := offset - lastNL
		if col < 1 {
			col = 1
		}
		return line, col
	}
	var typ *json.UnmarshalTypeError
	if errors.As(err, &typ) {
		offset := int(typ.Offset)
		if offset > len(data) {
			offset = len(data)
		}
		line := 1 + strings.Count(string(data[:offset]), "\n")
		lastNL := strings.LastIndex(string(data[:offset]), "\n")
		col := offset - lastNL
		if col < 1 {
			col = 1
		}
		return line, col
	}
	return 1, 1
}
