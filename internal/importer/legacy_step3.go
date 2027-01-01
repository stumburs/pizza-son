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

type legacyQuote struct {
	Text      string `json:"text"`
	AddedBy   string `json:"added_by"`
	CreatedAt string `json:"created_at"`
}

type legacyEmote struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type legacyConversationPair struct {
	Input    string `json:"input"`
	Response string `json:"response"`
}

type legacyToggleSnapshot struct {
	DisabledCommands  map[string]bool `json:"disabled_commands"`
	DisabledListeners map[string]bool `json:"disabled_listeners"`
}

type legacyChannelSettings struct {
	DisabledCommands  map[string]bool       `json:"disabled_commands"`
	DisabledListeners map[string]bool       `json:"disabled_listeners"`
	ToggleOffSnapshot *legacyToggleSnapshot `json:"toggle_off_snapshot,omitempty"`
}

type legacyStreamInfo struct {
	GameName     string
	StreamTitle  string
	ChannelName  string
	ViewerCount  int
	ChannelTags  []string
	ThumbnailURL string
	StartedAt    time.Time
}

type legacyNotificationRecord struct {
	Channel    string           `json:"channel"`
	Webhook    string           `json:"webhook"`
	MessageID  string           `json:"message_id"`
	Message    string           `json:"message"`
	StartedAt  time.Time        `json:"started_at"`
	LastLiveAt time.Time        `json:"last_live_at"`
	Info       legacyStreamInfo `json:"info"`
}

type legacyNotificationState struct {
	Records map[string]legacyNotificationRecord `json:"records"`
}

func listLegacyFiles(dataDir, subdir, suffix string) ([]string, error) {
	dir := filepath.Join(dataDir, subdir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rels []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), suffix) {
			continue
		}
		rels = append(rels, filepath.Join(subdir, entry.Name()))
	}
	sort.Strings(rels)
	return rels, nil
}

func readJSONFile(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dest); err != nil {
		line, col := jsonErrorPosition(data, err)
		return fmt.Errorf("%s:%d:%d: %w", filepath.Base(path), line, col, err)
	}
	return nil
}

func importQuoteFile(ctx context.Context, db *storage.DB, dataDir, relPath string, opts Options) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "quotes_json"}
	fullPath := filepath.Join(dataDir, relPath)
	var raw []legacyQuote
	if err := readJSONFile(fullPath, &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	channel := strings.TrimSuffix(filepath.Base(relPath), ".json")
	platform := storage.PlatformForChannel(channel)
	rows := make([]storage.QuoteRow, 0, len(raw))
	for _, q := range raw {
		rows = append(rows, storage.QuoteRow{Text: q.Text, AddedBy: q.AddedBy, CreatedAt: q.CreatedAt})
	}
	if err := db.ReplaceChannelQuotes(ctx, platform, channel, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	got, err := db.ListQuotes(ctx, platform, channel)
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: quote count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range rows {
		if got[i].Text != rows[i].Text || got[i].AddedBy != rows[i].AddedBy || got[i].CreatedAt != rows[i].CreatedAt {
			err := fmt.Errorf("verify %s: quote %d mismatch", relPath, i+1)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	read := len(rows)
	fs.RecordsRead = read
	fs.RecordsInserted = read
	fs.OldTotal = read
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: channel,
		RecordsRead: read, RecordsInserted: read,
		OldTotal: read, NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

func importEmoteFile(ctx context.Context, db *storage.DB, dataDir, relPath string, opts Options) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "7tv_json"}
	fullPath := filepath.Join(dataDir, relPath)
	var raw []legacyEmote
	if err := readJSONFile(fullPath, &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	channel := strings.TrimSuffix(filepath.Base(relPath), ".json")
	platform := storage.PlatformForChannel(channel)
	rows := make([]storage.EmoteRow, 0, len(raw))
	for i, e := range raw {
		rows = append(rows, storage.EmoteRow{Position: i, Name: e.Name, ID: e.ID})
	}
	if err := db.ReplaceChannelEmotes(ctx, platform, channel, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	got, err := db.ListChannelEmotes(ctx, platform, channel)
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: emote count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range rows {
		if got[i].Name != rows[i].Name || got[i].ID != rows[i].ID {
			err := fmt.Errorf("verify %s: emote %d mismatch", relPath, i)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	read := len(rows)
	fs.RecordsRead = read
	fs.RecordsInserted = read
	fs.OldTotal = read
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: channel,
		RecordsRead: read, RecordsInserted: read,
		OldTotal: read, NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

func importConversationFile(ctx context.Context, db *storage.DB, dataDir, relPath string, opts Options) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "ada_json"}
	fullPath := filepath.Join(dataDir, relPath)
	var raw []legacyConversationPair
	if err := readJSONFile(fullPath, &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	channel := strings.TrimSuffix(filepath.Base(relPath), ".json")
	platform := storage.PlatformForChannel(channel)
	rows := make([]storage.ConversationPairRow, 0, len(raw))
	for _, pair := range raw {
		rows = append(rows, storage.ConversationPairRow{Input: pair.Input, Response: pair.Response})
	}
	if err := db.ReplaceConversationPairs(ctx, platform, channel, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, fmt.Errorf("%s: %w", relPath, err)
	}
	got, exists, err := db.LoadConversationPairs(ctx, platform, channel)
	if err != nil {
		return fs, err
	}
	if !exists {
		err := fmt.Errorf("verify %s: channel header missing", relPath)
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	if err := equalConversationRows(got, rows); err != nil {
		err := fmt.Errorf("verify %s: %w", relPath, err)
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	read := len(rows)
	fs.RecordsRead = read
	fs.RecordsInserted = read
	fs.OldTotal = read
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: channel,
		RecordsRead: read, RecordsInserted: read,
		OldTotal: read, NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

func equalConversationRows(got, want []storage.ConversationPairRow) error {
	if len(got) != len(want) {
		return fmt.Errorf("pair count got %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Input != want[i].Input || got[i].Response != want[i].Response {
			return fmt.Errorf("pair %d mismatch", i)
		}
	}
	return nil
}

func importChannelSettingsFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := filepath.Join("channel_settings.json")
	fs := FileSummary{Path: relPath, Kind: "channel_settings_json"}
	var raw map[string]*legacyChannelSettings
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, err
	}
	channels := make([]string, 0, len(raw))
	for channel := range raw {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	for _, channel := range channels {
		settings := raw[channel]
		if settings == nil {
			settings = &legacyChannelSettings{}
		}
		platform := storage.PlatformForChannel(channel)
		state := storage.ChannelSettingsState{
			Platform:          platform,
			Channel:           channel,
			DisabledCommands:  trueMap(settings.DisabledCommands),
			DisabledListeners: trueMap(settings.DisabledListeners),
		}
		if snap := settings.ToggleOffSnapshot; snap != nil {
			state.HasToggleSnapshot = true
			state.SnapshotCommands = trueMap(snap.DisabledCommands)
			state.SnapshotListeners = trueMap(snap.DisabledListeners)
		}
		if err := db.ReplaceChannelSettings(ctx, state); err != nil {
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, fmt.Errorf("%s channel %s: %w", relPath, channel, err)
		}
		all, err := db.LoadAllChannelSettings(ctx)
		if err != nil {
			return fs, err
		}
		found := false
		for _, got := range all {
			if got.Platform == platform && got.Channel == channel {
				found = true
				if err := equalSettingsState(got, state); err != nil {
					err := fmt.Errorf("verify %s channel %s: %w", relPath, channel, err)
					fs.Status = "error"
					fs.Message = err.Error()
					return fs, err
				}
				break
			}
		}
		if !found {
			err := fmt.Errorf("verify %s channel %s: missing", relPath, channel)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		read := len(state.DisabledCommands) + len(state.DisabledListeners)
		fs.RecordsRead += read
		fs.RecordsInserted += read
		fs.OldTotal += read
		fs.NewTotal += read
		fs.Channels = append(fs.Channels, ChannelSummary{
			Platform: platform, Channel: channel,
			RecordsRead: read, RecordsInserted: read,
			OldTotal: read, NewTotal: read,
		})
	}
	fs.Status = "ok"
	return fs, nil
}

func trueMap(m map[string]bool) map[string]bool {
	out := make(map[string]bool)
	for key, value := range m {
		if value {
			out[key] = true
		}
	}
	return out
}

func equalSettingsState(got, want storage.ChannelSettingsState) error {
	if got.HasToggleSnapshot != want.HasToggleSnapshot {
		return fmt.Errorf("snapshot presence got %v, want %v", got.HasToggleSnapshot, want.HasToggleSnapshot)
	}
	if !equalBoolMaps(got.DisabledCommands, want.DisabledCommands) {
		return fmt.Errorf("disabled commands got %v, want %v", got.DisabledCommands, want.DisabledCommands)
	}
	if !equalBoolMaps(got.DisabledListeners, want.DisabledListeners) {
		return fmt.Errorf("disabled listeners got %v, want %v", got.DisabledListeners, want.DisabledListeners)
	}
	if want.HasToggleSnapshot {
		if !equalBoolMaps(got.SnapshotCommands, want.SnapshotCommands) {
			return fmt.Errorf("snapshot commands got %v, want %v", got.SnapshotCommands, want.SnapshotCommands)
		}
		if !equalBoolMaps(got.SnapshotListeners, want.SnapshotListeners) {
			return fmt.Errorf("snapshot listeners got %v, want %v", got.SnapshotListeners, want.SnapshotListeners)
		}
	}
	return nil
}

func equalBoolMaps(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range b {
		if a[key] != value {
			return false
		}
	}
	return true
}

func importNotificationsFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := filepath.Join("notifications", "state.json")
	fs := FileSummary{Path: relPath, Kind: "notifications_json"}
	var raw legacyNotificationState
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		return fs, err
	}
	keys := make([]string, 0, len(raw.Records))
	for key := range raw.Records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]storage.NotificationState, 0, len(keys))
	for _, key := range keys {
		rec := raw.Records[key]
		tagsJSON := "null"
		if rec.Info.ChannelTags != nil {
			if b, err := json.Marshal(rec.Info.ChannelTags); err == nil {
				tagsJSON = string(b)
			}
		}
		state := storage.NotificationState{
			Platform:            "twitch",
			Channel:             rec.Channel,
			Webhook:             rec.Webhook,
			MessageID:           rec.MessageID,
			Message:             rec.Message,
			StartedAtNs:         timeNsPtr(rec.StartedAt),
			LastLiveAtNs:        timeNsPtr(rec.LastLiveAt),
			InfoGameName:        rec.Info.GameName,
			InfoStreamTitle:     rec.Info.StreamTitle,
			InfoChannelName:     rec.Info.ChannelName,
			InfoViewerCount:     rec.Info.ViewerCount,
			InfoChannelTagsJSON: tagsJSON,
			InfoThumbnailURL:    rec.Info.ThumbnailURL,
			InfoStartedAtNs:     timeNsPtr(rec.Info.StartedAt),
		}
		if legacyNotificationKey(rec.Channel, rec.Webhook) != key {
			err := fmt.Errorf("%s: notification key %q does not match record channel/webhook", relPath, key)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		rows = append(rows, state)
	}
	if err := db.ReplaceNotifications(ctx, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.LoadNotifications(ctx)
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: record count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	gotByKey := make(map[string]storage.NotificationState, len(got))
	for _, row := range got {
		gotByKey[legacyNotificationKey(row.Channel, row.Webhook)] = row
	}
	perChannel := make(map[string]int)
	for _, want := range rows {
		key := legacyNotificationKey(want.Channel, want.Webhook)
		gotRow, ok := gotByKey[key]
		if !ok {
			err := fmt.Errorf("verify %s: missing notification for channel %s", relPath, want.Channel)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		if err := equalNotificationState(gotRow, want); err != nil {
			err := fmt.Errorf("verify %s channel %s: %w", relPath, want.Channel, err)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		perChannel[want.Channel]++
	}
	channelNames := make([]string, 0, len(perChannel))
	for ch := range perChannel {
		channelNames = append(channelNames, ch)
	}
	sort.Strings(channelNames)
	for _, ch := range channelNames {
		n := perChannel[ch]
		fs.RecordsRead += n
		fs.RecordsInserted += n
		fs.OldTotal += n
		fs.NewTotal += n
		fs.Channels = append(fs.Channels, ChannelSummary{
			Platform: "twitch", Channel: ch,
			RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: n,
		})
	}
	fs.Status = "ok"
	return fs, nil
}

func legacyNotificationKey(channel, webhook string) string {
	return strings.ToLower(strings.TrimSpace(channel)) + "|" + strings.TrimSpace(webhook)
}

func equalNotificationState(got, want storage.NotificationState) error {
	if got.Channel != want.Channel || got.Webhook != want.Webhook ||
		got.MessageID != want.MessageID || got.Message != want.Message ||
		got.InfoGameName != want.InfoGameName || got.InfoStreamTitle != want.InfoStreamTitle ||
		got.InfoChannelName != want.InfoChannelName || got.InfoViewerCount != want.InfoViewerCount ||
		got.InfoChannelTagsJSON != want.InfoChannelTagsJSON ||
		got.InfoThumbnailURL != want.InfoThumbnailURL {
		return errors.New("notification fields mismatch")
	}
	if !sameNsPtr(got.StartedAtNs, want.StartedAtNs) || !sameNsPtr(got.LastLiveAtNs, want.LastLiveAtNs) ||
		!sameNsPtr(got.InfoStartedAtNs, want.InfoStartedAtNs) {
		return errors.New("notification timestamps mismatch")
	}
	return nil
}
