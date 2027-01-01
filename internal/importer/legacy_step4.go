package importer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"pizza-son/internal/storage"
	"sort"
	"strings"
	"time"
)

type legacyActivityMetric struct {
	Total  int            `json:"total"`
	Daily  map[string]int `json:"daily"`
	Hourly map[string]int `json:"hourly"`
}

type legacyActivityUser struct {
	Messages            int       `json:"messages"`
	Commands            int       `json:"commands"`
	ListenerActivations int       `json:"listener_activations"`
	FirstSeen           time.Time `json:"first_seen"`
	LastSeen            time.Time `json:"last_seen"`
}

type legacyChannelActivity struct {
	Platform      string                         `json:"platform"`
	Messages      legacyActivityMetric           `json:"messages"`
	Commands      legacyActivityMetric           `json:"commands"`
	Listeners     legacyActivityMetric           `json:"listeners"`
	CommandUsage  map[string]int                 `json:"command_usage"`
	ListenerUsage map[string]int                 `json:"listener_usage"`
	Users         map[string]*legacyActivityUser `json:"users"`
}

type legacyActivityData struct {
	Version  int                               `json:"version"`
	Channels map[string]*legacyChannelActivity `json:"channels"`
}

type legacyActivityEvent struct {
	Kind      string    `json:"kind"`
	Timestamp time.Time `json:"timestamp"`
	Channel   string    `json:"channel"`
	Platform  string    `json:"platform"`
	UserID    string    `json:"user_id,omitempty"`
	Username  string    `json:"username,omitempty"`
	Target    string    `json:"target,omitempty"`
	IsCommand bool      `json:"is_command,omitempty"`
}

type legacyStreamChannelStats struct {
	Seconds int64 `json:"seconds"`
}

type legacyStreamSession struct {
	StartedAt time.Time `json:"started_at"`
	LastSeen  time.Time `json:"last_seen"`
}

type legacyStreamRecord struct {
	Channel   string    `json:"channel"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Seconds   int64     `json:"seconds"`
}

type legacyStreamStatsData struct {
	Channels map[string]*legacyStreamChannelStats `json:"channels"`
	Active   map[string]*legacyStreamSession      `json:"active"`
	Streams  []legacyStreamRecord                 `json:"streams"`
}

func importStreamsFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := filepath.Join("streams", "stats.json")
	fs := FileSummary{Path: relPath, Kind: "streams_json"}
	var raw legacyStreamStatsData
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, err
	}

	history := make([]storage.StreamRecordState, 0, len(raw.Streams))
	historySeconds := make(map[string]int64)
	for _, rec := range raw.Streams {
		row := storage.StreamRecordState{
			Platform:    "twitch",
			Channel:     rec.Channel,
			StartedAtNs: rec.StartedAt.UnixNano(),
			EndedAtNs:   rec.EndedAt.UnixNano(),
			Seconds:     rec.Seconds,
		}
		history = append(history, row)
		historySeconds[rec.Channel] += rec.Seconds
	}

	channelNames := make([]string, 0, len(raw.Channels))
	for name, stats := range raw.Channels {
		if stats == nil || name == "" {
			continue
		}
		channelNames = append(channelNames, name)
	}
	sort.Strings(channelNames)
	channelStored := make(map[string]int64, len(channelNames))
	baselines := make([]storage.StreamBaselineState, 0, len(channelNames))
	for _, name := range channelNames {
		stats := raw.Channels[name]
		channelStored[name] = stats.Seconds
		derived := historySeconds[name]
		if stats.Seconds < derived {
			fs.Warnings = append(fs.Warnings, fmt.Sprintf(
				"irreconcilable stream aggregate for channel %q: stored seconds=%d, derived from history=%d (negative difference); using stream history instead of clamping",
				name, stats.Seconds, derived))
		} else if stats.Seconds > derived {
			baselines = append(baselines, storage.StreamBaselineState{
				Platform: "twitch", Channel: name, Seconds: stats.Seconds - derived,
			})
		}
	}
	historyChannels := make([]string, 0, len(historySeconds))
	for channel := range historySeconds {
		historyChannels = append(historyChannels, channel)
	}
	sort.Strings(historyChannels)
	for _, channel := range historyChannels {
		derived := historySeconds[channel]
		if _, ok := channelStored[channel]; !ok && derived > 0 {
			fs.Warnings = append(fs.Warnings, fmt.Sprintf(
				"irreconcilable stream aggregate for channel %q: stored seconds=0, derived from history=%d (negative difference); using stream history instead of clamping",
				channel, derived))
		}
	}

	activeNames := make([]string, 0, len(raw.Active))
	for name, session := range raw.Active {
		if session == nil || name == "" || session.StartedAt.IsZero() {
			continue
		}
		activeNames = append(activeNames, name)
	}
	sort.Strings(activeNames)
	active := make([]storage.StreamActiveState, 0, len(activeNames))
	for _, name := range activeNames {
		session := raw.Active[name]
		active = append(active, storage.StreamActiveState{
			Platform:    "twitch",
			Channel:     name,
			StartedAtNs: session.StartedAt.UnixNano(),
			LastSeenNs:  session.LastSeen.UnixNano(),
		})
	}

	if err := db.ReplaceStreamData(ctx, active, history, baselines); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}

	// Verify history, active sessions, and completed totals round-trip.
	gotHistory, err := db.ListStreams(ctx)
	if err != nil {
		return fs, err
	}
	if len(gotHistory) != len(history) {
		err := fmt.Errorf("verify %s: stream history count got %d, want %d", relPath, len(gotHistory), len(history))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range history {
		if gotHistory[i] != history[i] {
			err := fmt.Errorf("verify %s: stream history %d mismatch", relPath, i)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	gotActive, err := db.LoadStreamActive(ctx)
	if err != nil {
		return fs, err
	}
	if len(gotActive) != len(active) {
		err := fmt.Errorf("verify %s: active session count got %d, want %d", relPath, len(gotActive), len(active))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range active {
		if gotActive[i] != active[i] {
			err := fmt.Errorf("verify %s: active session %d mismatch", relPath, i)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	gotTotals, err := db.ListStreamCompletedTotals(ctx)
	if err != nil {
		return fs, err
	}
	gotByChannel := make(map[string]int64)
	for _, total := range gotTotals {
		gotByChannel[total.Channel] += total.Seconds
	}
	channelNamesAll := make(map[string]struct{})
	for _, name := range channelNames {
		channelNamesAll[name] = struct{}{}
	}
	for _, rec := range history {
		channelNamesAll[rec.Channel] = struct{}{}
	}
	allChannels := make([]string, 0, len(channelNamesAll))
	for name := range channelNamesAll {
		allChannels = append(allChannels, name)
	}
	sort.Strings(allChannels)
	for _, name := range allChannels {
		want := channelStored[name]
		if historySeconds[name] > want {
			want = historySeconds[name]
		}
		if gotByChannel[name] != want {
			err := fmt.Errorf("verify %s channel %s: completed seconds got %d, want %d", relPath, name, gotByChannel[name], want)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		read := int64(0)
		for _, rec := range history {
			if rec.Channel == name {
				read++
			}
		}
		cs := ChannelSummary{
			Platform:        "twitch",
			Channel:         name,
			RecordsRead:     int(read),
			RecordsInserted: int(read),
			OldTotal:        int(channelStored[name]),
			NewTotal:        int(gotByChannel[name]),
		}
		for _, b := range baselines {
			if b.Channel == name {
				cs.Baseline = int(b.Seconds)
			}
		}
		cs.RawEvents = len(history)
		fs.Channels = append(fs.Channels, cs)
		fs.RecordsRead += cs.RecordsRead
		fs.RecordsInserted += cs.RecordsInserted
		fs.OldTotal += cs.OldTotal
		fs.NewTotal += cs.NewTotal
	}
	fs.Status = "ok"
	return fs, nil
}

type rawActivityUser struct {
	messages, commands, listenerActivations int
	firstNs, lastNs                         int64
	hasTime                                 bool
}

type rawActivityAgg struct {
	channelTotals map[string]map[string]int
	channelHours  map[string]map[string]map[string]int
	channelDays   map[string]map[string]map[string]int
	legacyHours   map[string]map[string]map[string]map[string]int
	usage         map[string]map[string]map[string]int
	users         map[string]map[string]*rawActivityUser
	zoneResolver  *legacyZoneResolver
}

func newRawActivityAgg() *rawActivityAgg {
	return &rawActivityAgg{
		channelTotals: make(map[string]map[string]int),
		channelHours:  make(map[string]map[string]map[string]int),
		channelDays:   make(map[string]map[string]map[string]int),
		legacyHours:   make(map[string]map[string]map[string]map[string]int),
		usage:         make(map[string]map[string]map[string]int),
		users:         make(map[string]map[string]*rawActivityUser),
		zoneResolver:  newLegacyZoneResolver(),
	}
}

func (a *rawActivityAgg) add(ev legacyActivityEvent) error {
	if ev.Kind != "message" && ev.Kind != "command" && ev.Kind != "listener" {
		return fmt.Errorf("unknown activity kind %q", ev.Kind)
	}
	channel := strings.ToLower(ev.Channel)
	if channel == "" {
		return errors.New("activity event has empty channel")
	}
	if a.channelTotals[channel] == nil {
		a.channelTotals[channel] = make(map[string]int)
		a.channelHours[channel] = make(map[string]map[string]int)
		a.channelDays[channel] = make(map[string]map[string]int)
		a.legacyHours[channel] = make(map[string]map[string]map[string]int)
		a.usage[channel] = make(map[string]map[string]int)
		a.users[channel] = make(map[string]*rawActivityUser)
	}
	a.channelTotals[channel][ev.Kind]++
	if a.zoneResolver != nil {
		a.zoneResolver.add(ev.Timestamp)
	}

	local := ev.Timestamp.In(time.Local)
	hourKey := local.Format("2006-01-02 15:00")
	dayKey := local.Format("2006-01-02")
	if a.channelHours[channel][ev.Kind] == nil {
		a.channelHours[channel][ev.Kind] = make(map[string]int)
	}
	if a.channelDays[channel][ev.Kind] == nil {
		a.channelDays[channel][ev.Kind] = make(map[string]int)
	}
	a.channelHours[channel][ev.Kind][hourKey]++
	a.channelDays[channel][ev.Kind][dayKey]++
	if a.legacyHours[channel][ev.Kind] == nil {
		a.legacyHours[channel][ev.Kind] = make(map[string]map[string]int)
	}
	legacyHour := legacyHourKey(ev.Timestamp)
	if a.legacyHours[channel][ev.Kind][legacyHour] == nil {
		a.legacyHours[channel][ev.Kind][legacyHour] = make(map[string]int)
	}
	a.legacyHours[channel][ev.Kind][legacyHour][hourKey]++

	if (ev.Kind == "command" || ev.Kind == "listener") && ev.Target != "" {
		if a.usage[channel][ev.Kind] == nil {
			a.usage[channel][ev.Kind] = make(map[string]int)
		}
		a.usage[channel][ev.Kind][strings.ToLower(ev.Target)]++
	}

	username := strings.ToLower(ev.Username)
	if username != "" {
		user := a.users[channel][username]
		if user == nil {
			user = &rawActivityUser{}
			a.users[channel][username] = user
		}
		switch ev.Kind {
		case "message":
			user.messages++
		case "command":
			user.commands++
		case "listener":
			user.listenerActivations++
		}
		ns := ev.Timestamp.UnixNano()
		if !user.hasTime {
			user.firstNs = ns
			user.lastNs = ns
			user.hasTime = true
		} else {
			if ns < user.firstNs {
				user.firstNs = ns
			}
			if ns > user.lastNs {
				user.lastNs = ns
			}
		}
	}
	return nil
}

func readJSONLines(path string, fn func(lineNo int, line []byte) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, 64*1024)
	lineNo := 0
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				if err := fn(lineNo, trimmed); err != nil {
					return err
				}
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func importActivity(ctx context.Context, db *storage.DB, dataDir string, opts Options) ([]FileSummary, error) {
	statsRel := filepath.Join("activity", "stats.json")
	statsPath := filepath.Join(dataDir, statsRel)
	hasStats := false
	if _, err := os.Stat(statsPath); err == nil {
		hasStats = true
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	eventFiles, err := listLegacyFiles(dataDir, filepath.Join("activity", "events"), ".jsonl")
	if err != nil {
		return nil, err
	}
	if !hasStats && len(eventFiles) == 0 {
		return nil, nil
	}

	var legacyStats *legacyActivityData
	statsFS := FileSummary{Path: statsRel, Kind: "activity_stats_json"}
	statsSkipped := false
	if hasStats {
		var raw legacyActivityData
		if err := readJSONFile(statsPath, &raw); err != nil {
			if opts.SkipBadLines {
				statsFS.Status = "skipped"
				statsFS.Message = err.Error()
				statsSkipped = true
			} else {
				statsFS.Status = "error"
				statsFS.Message = err.Error()
				return []FileSummary{statsFS}, err
			}
		} else {
			if raw.Version < 1 {
				for _, ch := range raw.Channels {
					if ch == nil {
						continue
					}
					ch.Listeners = legacyActivityMetric{}
					ch.ListenerUsage = make(map[string]int)
					for _, user := range ch.Users {
						if user != nil {
							user.ListenerActivations = 0
						}
					}
				}
			}
			legacyStats = &raw
		}
	}

	rawAgg := newRawActivityAgg()
	eventSummaries := make([]FileSummary, 0, len(eventFiles))
	for _, relPath := range eventFiles {
		fs := FileSummary{Path: relPath, Kind: "activity_events_jsonl"}
		perChannel := make(map[string]int)
		var batch []storage.ActivityEventInput
		var badMessages []string
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			if err := db.InsertActivityEventBatch(ctx, batch); err != nil {
				return err
			}
			batch = batch[:0]
			return nil
		}
		readErr := readJSONLines(filepath.Join(dataDir, relPath), func(lineNo int, line []byte) error {
			var ev legacyActivityEvent
			if err := json.Unmarshal(line, &ev); err != nil {
				msg := fmt.Sprintf("%s:%d: %v", relPath, lineNo, err)
				if opts.SkipBadLines {
					fs.RecordsSkipped++
					badMessages = append(badMessages, msg)
					return nil
				}
				return errors.New(msg)
			}
			platform := ev.Platform
			if platform == "" {
				platform = storage.PlatformForChannel(ev.Channel)
			}
			normalized := ev
			normalized.Platform = platform
			if err := rawAgg.add(normalized); err != nil {
				msg := fmt.Sprintf("%s:%d: %v", relPath, lineNo, err)
				if opts.SkipBadLines {
					fs.RecordsSkipped++
					badMessages = append(badMessages, msg)
					return nil
				}
				return errors.New(msg)
			}
			fs.RecordsRead++
			perChannel[strings.ToLower(ev.Channel)]++
			batch = append(batch, storage.ActivityEventInput{
				Platform:    platform,
				Channel:     ev.Channel,
				Kind:        ev.Kind,
				TimestampNs: ev.Timestamp.UnixNano(),
				UserID:      ev.UserID,
				Username:    ev.Username,
				Target:      ev.Target,
				IsCommand:   ev.IsCommand,
			})
			if len(batch) >= 500 {
				return flush()
			}
			return nil
		})
		if readErr != nil {
			fs.Status = "error"
			fs.Message = readErr.Error()
			out := []FileSummary{}
			if hasStats && !statsSkipped {
				out = append(out, statsFS)
			}
			out = append(out, eventSummaries...)
			fs.Status = "error"
			fs.Message = readErr.Error()
			out = append(out, fs)
			return out, readErr
		}
		if err := flush(); err != nil {
			fs.Status = "error"
			fs.Message = err.Error()
			out := eventSummaries
			out = append(out, fs)
			return out, err
		}
		if len(badMessages) > 0 {
			fs.Message = strings.Join(badMessages, "; ")
		}
		channelNames := make([]string, 0, len(perChannel))
		for channel := range perChannel {
			channelNames = append(channelNames, channel)
		}
		sort.Strings(channelNames)
		for _, channel := range channelNames {
			count := perChannel[channel]
			fs.RecordsInserted += count
			fs.Channels = append(fs.Channels, ChannelSummary{
				Platform:        storage.PlatformForChannel(channel),
				Channel:         channel,
				RecordsRead:     count,
				RecordsInserted: count,
				OldTotal:        count,
				NewTotal:        count,
			})
		}
		fs.OldTotal = fs.RecordsRead
		fs.NewTotal = fs.RecordsInserted
		if fs.Status == "" {
			fs.Status = "ok"
		}
		eventSummaries = append(eventSummaries, fs)
	}

	if rawAgg.zoneResolver != nil {
		if legacyStats != nil {
			for _, ch := range legacyStats.Channels {
				if ch == nil {
					continue
				}
				for _, user := range ch.Users {
					if user != nil {
						rawAgg.zoneResolver.add(user.FirstSeen)
						rawAgg.zoneResolver.add(user.LastSeen)
					}
				}
			}
		}
		rawAgg.zoneResolver.finalize()
	}
	if legacyStats != nil {
		statsFS.Status = "ok"
		statsFS.Message = ""
		if err := importActivityBaselines(ctx, db, rawAgg, legacyStats, &statsFS); err != nil {
			statsFS.Status = "error"
			if statsFS.Message == "" {
				statsFS.Message = err.Error()
			}
			out := []FileSummary{statsFS}
			out = append(out, eventSummaries...)
			return out, err
		}
	} else if hasStats && !statsSkipped {
		statsFS.Status = "ok"
	}

	out := make([]FileSummary, 0, len(eventSummaries)+1)
	if hasStats {
		out = append(out, statsFS)
	}
	out = append(out, eventSummaries...)
	return out, nil
}

func importActivityBaselines(ctx context.Context, db *storage.DB, raw *rawActivityAgg, legacy *legacyActivityData, fs *FileSummary) error {
	channelNames := make([]string, 0, len(legacy.Channels))
	for channel := range legacy.Channels {
		if legacy.Channels[channel] != nil {
			channelNames = append(channelNames, channel)
		}
	}
	sort.Strings(channelNames)

	legacyChannels := make(map[string]struct{}, len(channelNames))
	for _, rawChannel := range channelNames {
		legacyChannels[strings.ToLower(rawChannel)] = struct{}{}
	}
	for rawChannel := range raw.channelTotals {
		if _, ok := legacyChannels[strings.ToLower(rawChannel)]; !ok {
			fs.Warnings = append(fs.Warnings, fmt.Sprintf(
				"irreconcilable activity aggregate for channel %q: raw events exist but stored aggregates are missing; keeping raw events",
				rawChannel))
		}
	}
	for _, rawChannel := range channelNames {
		channel := strings.ToLower(rawChannel)
		ch := legacy.Channels[rawChannel]
		warningsBeforeChannel := len(fs.Warnings)
		platform := ch.Platform
		if platform == "" {
			platform = storage.PlatformForChannel(channel)
		}
		input := storage.ActivityBaselineInput{Platform: platform, Channel: channel}

		type kindSpec struct {
			kind      string
			metric    legacyActivityMetric
			usage     map[string]int
			usageKind string
		}
		specs := []kindSpec{
			{kind: "message", metric: ch.Messages},
			{kind: "command", metric: ch.Commands, usage: ch.CommandUsage, usageKind: "command"},
			{kind: "listener", metric: ch.Listeners, usage: ch.ListenerUsage, usageKind: "listener"},
		}

		hourByDay := make(map[string]map[string]int)
		for _, spec := range specs {
			rawTotal := raw.channelTotals[channel][spec.kind]
			baselineTotal := spec.metric.Total - rawTotal
			if baselineTotal < 0 {
				fs.Warnings = append(fs.Warnings, fmt.Sprintf(
					"irreconcilable activity aggregate for channel %q %s total: stored=%d, derived from events=%d (negative difference); using events instead of clamping",
					channel, spec.kind, spec.metric.Total, rawTotal))
				baselineTotal = 0
			}
			input.Totals = append(input.Totals, storage.ActivityBaselineTotal{
				Kind: spec.kind, Activations: baselineTotal,
			})

			scope := fmt.Sprintf("activity aggregate for channel %q %s", channel, spec.kind)
			rawHourDist := raw.legacyHours[channel][spec.kind]
			convertedHourly, err := convertLegacyHourlyMap(spec.metric.Hourly, rawHourDist, raw.zoneResolver, scope, &fs.Warnings)
			if err != nil {
				return err
			}
			convertedDaily, err := convertLegacyDailyMap(
				spec.metric.Daily, spec.metric.Hourly, convertedHourly, rawHourDist, raw.zoneResolver, scope, &fs.Warnings)
			if err != nil {
				return err
			}
			switch spec.kind {
			case "message":
				ch.Messages.Hourly = convertedHourly
				ch.Messages.Daily = convertedDaily
			case "command":
				ch.Commands.Hourly = convertedHourly
				ch.Commands.Daily = convertedDaily
			case "listener":
				ch.Listeners.Hourly = convertedHourly
				ch.Listeners.Daily = convertedDaily
			}

			rawHours := raw.channelHours[channel][spec.kind]
			hourKeys := make(map[string]struct{})
			for key := range convertedHourly {
				hourKeys[key] = struct{}{}
			}
			for key := range rawHours {
				hourKeys[key] = struct{}{}
			}
			hourKeysSorted := make([]string, 0, len(hourKeys))
			for key := range hourKeys {
				hourKeysSorted = append(hourKeysSorted, key)
			}
			sort.Strings(hourKeysSorted)
			if hourByDay[spec.kind] == nil {
				hourByDay[spec.kind] = make(map[string]int)
			}
			for _, key := range hourKeysSorted {
				stored := convertedHourly[key]
				derived := rawHours[key]
				if stored < derived {
					fs.Warnings = append(fs.Warnings, fmt.Sprintf(
						"irreconcilable activity aggregate for channel %q %s hourly %q: stored=%d, derived from events=%d (negative difference); using events instead of clamping",
						channel, spec.kind, key, stored, derived))
				}
				if stored > derived {
					hourStart, err := parseActivityHourKey(key)
					if err != nil {
						return fmt.Errorf("channel %q %s: %w", channel, spec.kind, err)
					}
					input.Hours = append(input.Hours, storage.ActivityBaselineHour{
						Kind: spec.kind, HourStartS: hourStart, Count: stored - derived,
					})
					if len(key) < 10 {
						return fmt.Errorf("invalid activity hour key %q", key)
					}
					hourByDay[spec.kind][key[:10]] += stored - derived
				}
			}

			rawDays := raw.channelDays[channel][spec.kind]
			dayKeys := make(map[string]struct{})
			for key := range convertedDaily {
				dayKeys[key] = struct{}{}
			}
			for key := range rawDays {
				dayKeys[key] = struct{}{}
			}
			for key := range hourByDay[spec.kind] {
				dayKeys[key] = struct{}{}
			}
			dayKeysSorted := make([]string, 0, len(dayKeys))
			for key := range dayKeys {
				dayKeysSorted = append(dayKeysSorted, key)
			}
			sort.Strings(dayKeysSorted)
			for _, key := range dayKeysSorted {
				stored := convertedDaily[key]
				derived := rawDays[key] + hourByDay[spec.kind][key]
				if stored < derived {
					fs.Warnings = append(fs.Warnings, fmt.Sprintf(
						"irreconcilable activity aggregate for channel %q %s daily %q: stored=%d, derived from events/baseline=%d (negative difference); using events instead of clamping",
						channel, spec.kind, key, stored, derived))
				}
				if stored > derived {
					input.Days = append(input.Days, storage.ActivityBaselineDay{
						Kind: spec.kind, LocalDay: key, Count: stored - derived,
					})
				}
			}

			if spec.usageKind != "" {
				legacyUsage := make(map[string]int, len(spec.usage))
				for key, value := range spec.usage {
					legacyUsage[strings.ToLower(key)] += value
				}
				rawUsage := raw.usage[channel][spec.usageKind]
				usageKeys := make(map[string]struct{})
				for key := range legacyUsage {
					usageKeys[key] = struct{}{}
				}
				for key := range rawUsage {
					usageKeys[key] = struct{}{}
				}
				usageKeysSorted := make([]string, 0, len(usageKeys))
				for key := range usageKeys {
					usageKeysSorted = append(usageKeysSorted, key)
				}
				sort.Strings(usageKeysSorted)
				for _, key := range usageKeysSorted {
					stored := legacyUsage[key]
					derived := rawUsage[key]
					if stored < derived {
						fs.Warnings = append(fs.Warnings, fmt.Sprintf(
							"irreconcilable activity aggregate for channel %q %s usage %q: stored=%d, derived from events=%d (negative difference); using events instead of clamping",
							channel, spec.usageKind, key, stored, derived))
					}
					if stored > derived {
						input.Usage = append(input.Usage, storage.ActivityBaselineUsageRow{
							Kind: spec.usageKind, Target: key, Count: stored - derived,
						})
					}
				}
			}
		}

		userNames := make([]string, 0, len(ch.Users))
		for username, user := range ch.Users {
			if user != nil {
				userNames = append(userNames, username)
			}
		}
		sort.Strings(userNames)
		legacyUsers := make(map[string]*legacyActivityUser, len(userNames))
		for _, rawUser := range userNames {
			username := strings.ToLower(rawUser)
			user := ch.Users[rawUser]
			legacyUsers[username] = user
			rawUserStats := raw.users[channel][username]
			rawMessages, rawCommands, rawListeners := 0, 0, 0
			if rawUserStats != nil {
				rawMessages = rawUserStats.messages
				rawCommands = rawUserStats.commands
				rawListeners = rawUserStats.listenerActivations
			}
			baseMessages := user.Messages - rawMessages
			baseCommands := user.Commands - rawCommands
			baseListeners := user.ListenerActivations - rawListeners
			if baseMessages < 0 || baseCommands < 0 || baseListeners < 0 {
				fs.Warnings = append(fs.Warnings, fmt.Sprintf(
					"irreconcilable activity aggregate for channel %q user %q: stored=%d/%d/%d, derived from events=%d/%d/%d (negative difference); using events instead of clamping",
					channel, username, user.Messages, user.Commands, user.ListenerActivations, rawMessages, rawCommands, rawListeners))
				if baseMessages < 0 {
					baseMessages = 0
				}
				if baseCommands < 0 {
					baseCommands = 0
				}
				if baseListeners < 0 {
					baseListeners = 0
				}
			}
			first := timeNsPtr(user.FirstSeen)
			last := timeNsPtr(user.LastSeen)
			input.Users = append(input.Users, storage.ActivityBaselineUserRow{
				Username:            username,
				Messages:            baseMessages,
				Commands:            baseCommands,
				ListenerActivations: baseListeners,
				FirstSeenNs:         first,
				LastSeenNs:          last,
			})
		}
		rawUserNames := make([]string, 0, len(raw.users[channel]))
		for username := range raw.users[channel] {
			rawUserNames = append(rawUserNames, username)
		}
		sort.Strings(rawUserNames)
		for _, username := range rawUserNames {
			if _, ok := legacyUsers[username]; !ok {
				fs.Warnings = append(fs.Warnings, fmt.Sprintf(
					"irreconcilable activity aggregate for channel %q: raw events contain user %q missing from stored aggregates; keeping raw events",
					channel, username))
			}
		}

		if err := db.ReplaceActivityChannelBaselines(ctx, input); err != nil {
			return err
		}
		snapshot, ok, err := db.LoadActivityChannelData(ctx, channel)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("verify activity channel %q: missing after import", channel)
		}
		if len(fs.Warnings) == warningsBeforeChannel {
			if err := verifyActivitySnapshot(snapshot, ch); err != nil {
				return fmt.Errorf("verify activity channel %q: %w", channel, err)
			}
		}

		read := ch.Messages.Total + ch.Commands.Total + ch.Listeners.Total
		newTotal := snapshot.Totals["message"] + snapshot.Totals["command"] + snapshot.Totals["listener"]
		cs := ChannelSummary{
			Platform:        platform,
			Channel:         channel,
			RecordsRead:     read,
			RecordsInserted: newTotal,
			OldTotal:        read,
			NewTotal:        newTotal,
		}
		fs.Channels = append(fs.Channels, cs)
		fs.RecordsRead += cs.RecordsRead
		fs.RecordsInserted += cs.RecordsInserted
		fs.OldTotal += cs.OldTotal
		fs.NewTotal += cs.NewTotal
	}
	return nil
}

func parseActivityHourKey(key string) (int64, error) {
	if key == "" {
		return 0, errors.New("empty activity hour key")
	}
	t, err := time.ParseInLocation("2006-01-02 15:00", key, time.Local)
	if err != nil {
		return 0, fmt.Errorf("invalid activity hour key %q: %w", key, err)
	}
	return t.Unix(), nil
}

func verifyActivitySnapshot(snapshot storage.ActivityChannelSnapshot, ch *legacyChannelActivity) error {
	kinds := map[string]legacyActivityMetric{
		"message":  ch.Messages,
		"command":  ch.Commands,
		"listener": ch.Listeners,
	}
	for kind, metric := range kinds {
		if snapshot.Totals[kind] != metric.Total {
			return fmt.Errorf("%s total got %d, want %d", kind, snapshot.Totals[kind], metric.Total)
		}
		if !equalIntMapIgnoringZero(snapshot.Hours[kind], metric.Hourly) {
			return fmt.Errorf("%s hourly got %v, want %v", kind, snapshot.Hours[kind], metric.Hourly)
		}
		if !equalIntMapIgnoringZero(snapshot.Days[kind], metric.Daily) {
			return fmt.Errorf("%s daily got %v, want %v", kind, snapshot.Days[kind], metric.Daily)
		}
	}
	legacyCommands := make(map[string]int)
	for key, value := range ch.CommandUsage {
		legacyCommands[strings.ToLower(key)] += value
	}
	if !equalIntMapIgnoringZero(snapshot.Usage["command"], legacyCommands) {
		return fmt.Errorf("command usage got %v, want %v", snapshot.Usage["command"], legacyCommands)
	}
	legacyListeners := make(map[string]int)
	for key, value := range ch.ListenerUsage {
		legacyListeners[strings.ToLower(key)] += value
	}
	if !equalIntMapIgnoringZero(snapshot.Usage["listener"], legacyListeners) {
		return fmt.Errorf("listener usage got %v, want %v", snapshot.Usage["listener"], legacyListeners)
	}

	wantUsers := make(map[string]*legacyActivityUser)
	for username, user := range ch.Users {
		if user != nil {
			wantUsers[strings.ToLower(username)] = user
		}
	}
	if len(snapshot.Users) != len(wantUsers) {
		return fmt.Errorf("user count got %d, want %d", len(snapshot.Users), len(wantUsers))
	}
	for username, want := range wantUsers {
		got, ok := snapshot.Users[username]
		if !ok {
			return fmt.Errorf("missing user %q", username)
		}
		if got.Messages != want.Messages || got.Commands != want.Commands || got.ListenerActivations != want.ListenerActivations {
			return fmt.Errorf("user %q counts got %d/%d/%d, want %d/%d/%d", username,
				got.Messages, got.Commands, got.ListenerActivations,
				want.Messages, want.Commands, want.ListenerActivations)
		}
		if !sameNsPtr(got.FirstSeenNs, timeNsPtr(want.FirstSeen)) || !sameNsPtr(got.LastSeenNs, timeNsPtr(want.LastSeen)) {
			return fmt.Errorf("user %q timestamps mismatch", username)
		}
	}
	return nil
}
