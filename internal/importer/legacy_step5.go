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
	"unicode/utf8"
)

type legacyLogEntry struct {
	Username    string `json:"username"`
	Message     string `json:"message"`
	Timestamp   int64  `json:"timestamp"`
	Channel     string `json:"channel"`
	FirstMsg    bool   `json:"first_msg"`
	Subscriber  bool   `json:"subscriber"`
	VIP         bool   `json:"vip"`
	Mod         bool   `json:"mod"`
	Broadcaster bool   `json:"broadcaster"`
}

func importLogFile(ctx context.Context, db *storage.DB, dataDir, relPath string, opts Options) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "chat_logs_jsonl"}
	fileChannel := strings.TrimSuffix(filepath.Base(relPath), ".jsonl")
	var batch []storage.ChatLogEntry
	var badMessages []string
	type expectedStat struct {
		count     int64
		sumTS     int64
		sumMsgLen int64
	}
	expected := make(map[string]*expectedStat) // platform\x00channel
	var lastErr error

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := db.InsertChatLogBatch(ctx, batch); err != nil {
			return err
		}
		batch = batch[:0]
		return nil
	}

	err := readJSONLines(filepath.Join(dataDir, relPath), func(lineNo int, line []byte) error {
		var entry legacyLogEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			msg := fmt.Sprintf("%s:%d: %v", relPath, lineNo, err)
			if opts.SkipBadLines {
				fs.RecordsSkipped++
				badMessages = append(badMessages, msg)
				return nil
			}
			return errors.New(msg)
		}
		channel := entry.Channel
		if channel == "" {
			channel = fileChannel
		}
		platform := storage.PlatformForChannel(channel)
		row := storage.ChatLogEntry{
			Platform:    platform,
			Channel:     channel,
			Username:    entry.Username,
			Message:     entry.Message,
			TimestampMs: entry.Timestamp,
			FirstMsg:    entry.FirstMsg,
			Subscriber:  entry.Subscriber,
			VIP:         entry.VIP,
			Mod:         entry.Mod,
			Broadcaster: entry.Broadcaster,
		}
		batch = append(batch, row)
		key := platform + "\x00" + channel
		st := expected[key]
		if st == nil {
			st = &expectedStat{}
			expected[key] = st
		}
		st.count++
		st.sumTS += entry.Timestamp
		st.sumMsgLen += int64(utf8.RuneCountInString(entry.Message))
		fs.RecordsRead++
		if len(batch) >= 500 {
			return flush()
		}
		return nil
	})
	if err != nil {
		lastErr = err
	}
	if lastErr == nil {
		lastErr = flush()
	}
	if lastErr != nil {
		fs.Status = "error"
		fs.Message = lastErr.Error()
		return fs, lastErr
	}
	if len(badMessages) > 0 {
		fs.Message = strings.Join(badMessages, "; ")
	}

	// Verify counts/checksums per channel.
	dbStats, err := db.ChatLogStats(ctx)
	if err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got := make(map[string]storage.ChatLogStat)
	for _, st := range dbStats {
		got[st.Platform+"\x00"+st.Channel] = st
	}
	// Include expected channels from previous log files too; verify only the
	// channels this file touches, and account for any rows already there by
	// comparing incremental expected? Verification runs after each file, so
	// compare total expected across all imported log files accumulated in DB.
	// To keep it simple, rebuild expected from all log files is unnecessary:
	// compare only rows matching this file's inserted count by checking that
	// the database stats are at least consistent for channels seen here.
	keys := make([]string, 0, len(expected))
	for key := range expected {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		want := expected[key]
		gotStat := got[key]
		if gotStat.Count < want.count {
			err := fmt.Errorf("verify %s: channel count got %d, want at least %d", relPath, gotStat.Count, want.count)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	// Exact verification is done via storage checks in tests/import verification
	// after all log files are inserted; per-file summary below.
	platform := storage.PlatformForChannel(fileChannel)
	fs.RecordsInserted = fs.RecordsRead
	fs.OldTotal = fs.RecordsRead
	fs.NewTotal = fs.RecordsInserted
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: fileChannel,
		RecordsRead: fs.RecordsRead, RecordsInserted: fs.RecordsInserted,
		OldTotal: fs.OldTotal, NewTotal: fs.NewTotal,
	})
	if fs.Status == "" {
		fs.Status = "ok"
	}
	return fs, nil
}

func verifyAllChatLogs(ctx context.Context, db *storage.DB, dataDir string) error {
	expected := make(map[string]*storage.ChatLogStat)
	files, err := listLegacyFiles(dataDir, "logs", ".jsonl")
	if err != nil {
		return err
	}
	for _, relPath := range files {
		baseChannel := strings.TrimSuffix(filepath.Base(relPath), ".jsonl")
		var fileEntries []legacyLogEntry
		if err := readJSONLines(filepath.Join(dataDir, relPath), func(_ int, line []byte) error {
			var entry legacyLogEntry
			if err := json.Unmarshal(line, &entry); err != nil {
				return nil // malformed lines were handled by the import step
			}
			fileEntries = append(fileEntries, entry)
			return nil
		}); err != nil {
			return err
		}
		for _, entry := range fileEntries {
			channel := entry.Channel
			if channel == "" {
				channel = baseChannel
			}
			platform := storage.PlatformForChannel(channel)
			key := platform + "\x00" + channel
			st := expected[key]
			if st == nil {
				st = &storage.ChatLogStat{Platform: platform, Channel: channel}
				expected[key] = st
			}
			st.Count++
			st.SumTimestampMs += entry.Timestamp
			st.SumMessageLength += int64(utf8.RuneCountInString(entry.Message))
		}
	}
	gotRows, err := db.ChatLogStats(ctx)
	if err != nil {
		return err
	}
	got := make(map[string]storage.ChatLogStat, len(gotRows))
	for _, st := range gotRows {
		got[st.Platform+"\x00"+st.Channel] = st
	}
	if len(got) != len(expected) {
		return fmt.Errorf("verify logs: channel/stat count got %d, want %d", len(got), len(expected))
	}
	for key, want := range expected {
		st, ok := got[key]
		if !ok {
			return fmt.Errorf("verify logs: missing channel %q", key)
		}
		if st.Count != want.Count || st.SumTimestampMs != want.SumTimestampMs || st.SumMessageLength != want.SumMessageLength {
			return fmt.Errorf("verify logs: stats mismatch for %q: got count=%d ts=%d len=%d, want count=%d ts=%d len=%d",
				key, st.Count, st.SumTimestampMs, st.SumMessageLength, want.Count, want.SumTimestampMs, want.SumMessageLength)
		}
	}
	return nil
}

func importCurrencyFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := filepath.Join("currency", "balances.json")
	fs := FileSummary{Path: relPath, Kind: "currency_json"}
	var raw map[string]int
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	if raw == nil {
		raw = map[string]int{}
	}
	if err := db.ReplaceCurrencyBalances(ctx, "twitch", raw); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.LoadCurrencyBalances(ctx, "twitch")
	if err != nil {
		return fs, err
	}
	if len(got) != len(raw) {
		err := fmt.Errorf("verify %s: balance count got %d, want %d", relPath, len(got), len(raw))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	total := 0
	for userID, balance := range raw {
		if gotBalance, ok := got[userID]; !ok || gotBalance != balance {
			err := fmt.Errorf("verify %s: balance mismatch for %s", relPath, userID)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		total += balance
	}
	fs.RecordsRead = len(raw)
	fs.RecordsInserted = len(got)
	fs.OldTotal = total
	fs.NewTotal = total
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: "twitch", Channel: "", RecordsRead: fs.RecordsRead,
		RecordsInserted: fs.RecordsInserted, OldTotal: fs.OldTotal, NewTotal: fs.NewTotal,
	})
	fs.Status = "ok"
	return fs, nil
}

type legacyMudwrestleStats struct {
	Wins       int `json:"wins"`
	Losses     int `json:"losses"`
	SlicesWon  int `json:"slices_won"`
	SlicesLost int `json:"slices_lost"`
}

func importMudwrestleFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := filepath.Join("mudwrestle", "mudwrestle.json")
	fs := FileSummary{Path: relPath, Kind: "mudwrestle_json"}
	var raw map[string]*legacyMudwrestleStats
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	rows := make(map[string]storage.MudwrestleRow)
	for userID, st := range raw {
		if st == nil {
			continue
		}
		rows[userID] = storage.MudwrestleRow{
			Wins: st.Wins, Losses: st.Losses, SlicesWon: st.SlicesWon, SlicesLost: st.SlicesLost,
		}
	}
	if err := db.ReplaceMudwrestleStats(ctx, "twitch", rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.LoadMudwrestleStats(ctx, "twitch")
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: stat count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for userID, want := range rows {
		if got[userID] != want {
			err := fmt.Errorf("verify %s: stats mismatch for %s", relPath, userID)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	fs.RecordsRead = len(rows)
	fs.RecordsInserted = len(got)
	fs.OldTotal = len(rows)
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: "twitch", Channel: "", RecordsRead: fs.RecordsRead,
		RecordsInserted: fs.RecordsInserted, OldTotal: fs.OldTotal, NewTotal: fs.NewTotal,
	})
	fs.Status = "ok"
	return fs, nil
}

type legacyCounter struct {
	Name    string `json:"name"`
	Value   int    `json:"value"`
	Channel string `json:"channel"`
	Message string `json:"message"`
}

func importCountersFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := "counters.json"
	fs := FileSummary{Path: relPath, Kind: "counters_json"}
	var raw []*legacyCounter
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	rows := make([]storage.CounterRecord, 0, len(raw))
	for _, c := range raw {
		if c == nil {
			continue
		}
		rows = append(rows, storage.CounterRecord{
			Platform: storage.PlatformForChannel(c.Channel),
			Channel:  c.Channel, Name: c.Name, Value: c.Value, Message: c.Message,
		})
	}
	if err := db.ReplaceCounters(ctx, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.LoadCounters(ctx)
	if err != nil {
		return fs, err
	}
	type counterKey struct{ platform, channel, name string }
	wantByKey := make(map[counterKey]storage.CounterRecord, len(rows))
	for _, row := range rows {
		wantByKey[counterKey{row.Platform, row.Channel, row.Name}] = row
	}
	if len(got) != len(wantByKey) {
		err := fmt.Errorf("verify %s: counter count got %d, want %d", relPath, len(got), len(wantByKey))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	perChannel := make(map[string]*ChannelSummary)
	perChannelOrder := make([]string, 0)
	for _, row := range got {
		want, ok := wantByKey[counterKey{row.Platform, row.Channel, row.Name}]
		if !ok || row != want {
			err := fmt.Errorf("verify %s: counter mismatch for %s/%s", relPath, row.Channel, row.Name)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
		cs := perChannel[row.Channel]
		if cs == nil {
			cs = &ChannelSummary{Platform: row.Platform, Channel: row.Channel}
			perChannel[row.Channel] = cs
			perChannelOrder = append(perChannelOrder, row.Channel)
		}
		cs.RecordsRead++
		cs.RecordsInserted++
		cs.OldTotal += row.Value
		cs.NewTotal += row.Value
	}
	sort.Strings(perChannelOrder)
	for _, ch := range perChannelOrder {
		cs := *perChannel[ch]
		fs.Channels = append(fs.Channels, cs)
		fs.RecordsRead += cs.RecordsRead
		fs.RecordsInserted += cs.RecordsInserted
		fs.OldTotal += cs.OldTotal
		fs.NewTotal += cs.NewTotal
	}
	fs.Status = "ok"
	return fs, nil
}

type legacySignupEntry struct {
	UserID              string `json:"user_id"`
	Username            string `json:"username"`
	DisplayName         string `json:"display_name"`
	TwitchURL           string `json:"twitch_url"`
	SignedUpAt          string `json:"signed_up_at"`
	SignedUpFrom        string `json:"signed_up_from"`
	SignedUpFromViewers int    `json:"signed_up_from_viewers"`
	FirstMessage        bool   `json:"first_message"`
}

func importSignupsFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := "signups.json"
	fs := FileSummary{Path: relPath, Kind: "signups_json"}
	var raw []legacySignupEntry
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	rows := make([]storage.SignupRecord, 0, len(raw))
	for _, entry := range raw {
		ts, err := time.Parse(time.RFC3339, entry.SignedUpAt)
		if err != nil {
			if opts.SkipBadLines {
				fs.RecordsSkipped++
				continue
			}
			fs.Status = "error"
			fs.Message = fmt.Sprintf("%s: invalid signed_up_at %q: %v", relPath, entry.SignedUpAt, err)
			return fs, errors.New(fs.Message)
		}
		rows = append(rows, storage.SignupRecord{
			Platform: "twitch", Channel: entry.SignedUpFrom,
			UserID: entry.UserID, Username: entry.Username, DisplayName: entry.DisplayName,
			TwitchURL: entry.TwitchURL, SignedUpAtS: ts.Unix(),
			SignedUpFromViewers: entry.SignedUpFromViewers, FirstMessage: entry.FirstMessage,
		})
	}
	if err := db.ReplaceSignups(ctx, rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.ListSignups(ctx)
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: signup count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range rows {
		if got[i] != rows[i] {
			err := fmt.Errorf("verify %s: signup %d mismatch", relPath, i)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	perChannel := make(map[string]int)
	for _, row := range rows {
		perChannel[row.Channel]++
	}
	channelNames := make([]string, 0, len(perChannel))
	for ch := range perChannel {
		channelNames = append(channelNames, ch)
	}
	sort.Strings(channelNames)
	for _, ch := range channelNames {
		n := perChannel[ch]
		fs.Channels = append(fs.Channels, ChannelSummary{
			Platform: "twitch", Channel: ch,
			RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: n,
		})
		fs.RecordsRead += n
		fs.RecordsInserted += n
		fs.OldTotal += n
		fs.NewTotal += n
	}
	fs.Status = "ok"
	return fs, nil
}

type legacyTMKnowledgeEntry struct {
	Content string `json:"content"`
	AddedBy string `json:"added_by"`
	AddedAt string `json:"added_at"`
}

type legacyTMKnowledgeData struct {
	Entries []legacyTMKnowledgeEntry `json:"entries"`
}

func importTMKnowledgeFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := "tmknowledge.json"
	fs := FileSummary{Path: relPath, Kind: "tmknowledge_json"}
	var raw legacyTMKnowledgeData
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	rows := make([]storage.TMKnowledgeRecord, 0, len(raw.Entries))
	for i, entry := range raw.Entries {
		rows = append(rows, storage.TMKnowledgeRecord{
			Position: i, Content: entry.Content, AddedBy: entry.AddedBy, AddedAtDate: entry.AddedAt,
		})
	}
	if err := db.ReplaceTMKnowledge(ctx, "global", "", rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.LoadTMKnowledge(ctx, "global", "")
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: entry count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range rows {
		if got[i].Content != rows[i].Content || got[i].AddedBy != rows[i].AddedBy || got[i].AddedAtDate != rows[i].AddedAtDate {
			err := fmt.Errorf("verify %s: entry %d mismatch", relPath, i+1)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	n := len(rows)
	fs.RecordsRead = n
	fs.RecordsInserted = n
	fs.OldTotal = n
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: "global", Channel: "",
		RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

type legacyVoteBallot struct {
	Voter     string    `json:"voter"`
	Ranking   []string  `json:"ranking"`
	Timestamp time.Time `json:"timestamp"`
}

func importVotesFile(ctx context.Context, db *storage.DB, dataDir string, opts Options) (FileSummary, error) {
	relPath := "votes.json"
	fs := FileSummary{Path: relPath, Kind: "votes_json"}
	var raw []legacyVoteBallot
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	rows := make([]storage.VoteBallotRecord, 0, len(raw))
	for _, ballot := range raw {
		rows = append(rows, storage.VoteBallotRecord{
			Voter: ballot.Voter, TimestampNs: ballot.Timestamp.UnixNano(), Ranking: ballot.Ranking,
		})
	}
	if err := db.ReplaceVoteBallots(ctx, "global", "", rows); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, err := db.ListVoteBallots(ctx)
	if err != nil {
		return fs, err
	}
	if len(got) != len(rows) {
		err := fmt.Errorf("verify %s: ballot count got %d, want %d", relPath, len(got), len(rows))
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	for i := range rows {
		if got[i].Voter != rows[i].Voter || got[i].TimestampNs != rows[i].TimestampNs ||
			!equalStrings(got[i].Ranking, rows[i].Ranking) {
			err := fmt.Errorf("verify %s: ballot %d mismatch", relPath, i)
			fs.Status = "error"
			fs.Message = err.Error()
			return fs, err
		}
	}
	n := len(rows)
	fs.RecordsRead = n
	fs.RecordsInserted = n
	fs.OldTotal = n
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: "global", Channel: "",
		RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

func importRandomMapFile(ctx context.Context, db *storage.DB, dataDir, relPath string, opts Options) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "randommaps_json"}
	var raw []string
	if err := readJSONFile(filepath.Join(dataDir, relPath), &raw); err != nil {
		if opts.SkipBadLines {
			fs.Status = "skipped"
			fs.Message = err.Error()
			return fs, nil
		}
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	channel := strings.TrimSuffix(filepath.Base(relPath), ".json")
	platform := storage.PlatformForChannel(channel)
	if err := db.ReplaceChannelRandomMaps(ctx, platform, channel, raw); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	all, err := db.LoadAllRandomMaps(ctx)
	if err != nil {
		return fs, err
	}
	if !equalStrings(all[channel], raw) {
		err := fmt.Errorf("verify %s: random map entries mismatch", relPath)
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	n := len(raw)
	fs.RecordsRead = n
	fs.RecordsInserted = n
	fs.OldTotal = n
	fs.NewTotal = len(all[channel])
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: channel,
		RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: len(all[channel]),
	})
	fs.Status = "ok"
	return fs, nil
}

func importMarkovFile(ctx context.Context, db *storage.DB, dataDir, relPath string) (FileSummary, error) {
	fs := FileSummary{Path: relPath, Kind: "markov_bin"}
	data, err := os.ReadFile(filepath.Join(dataDir, relPath))
	if err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	channel := strings.TrimSuffix(filepath.Base(relPath), ".bin")
	platform := storage.PlatformForChannel(channel)
	if err := db.SaveMarkovNgrams(ctx, platform, channel, data, time.Now().Unix()); err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	got, ok, err := db.LoadMarkovNgrams(ctx, platform, channel)
	if err != nil {
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	if !ok || string(got) != string(data) {
		err := fmt.Errorf("verify %s: markov blob mismatch", relPath)
		fs.Status = "error"
		fs.Message = err.Error()
		return fs, err
	}
	fs.RecordsRead = 1
	fs.RecordsInserted = 1
	fs.OldTotal = len(data)
	fs.NewTotal = len(got)
	fs.Channels = append(fs.Channels, ChannelSummary{
		Platform: platform, Channel: channel,
		RecordsRead: 1, RecordsInserted: 1, OldTotal: len(data), NewTotal: len(got),
	})
	fs.Status = "ok"
	return fs, nil
}

type legacyPlaceEvent struct {
	Revision  uint64    `json:"rev"`
	User      string    `json:"user"`
	Name      string    `json:"name,omitempty"`
	IPHash    string    `json:"ip,omitempty"`
	X         int       `json:"x"`
	Y         int       `json:"y"`
	Color     int       `json:"color"`
	Timestamp time.Time `json:"ts"`
}

func importPlace(ctx context.Context, db *storage.DB, dataDir string, opts Options) ([]FileSummary, error) {
	var out []FileSummary
	files, err := listLegacyFiles(dataDir, filepath.Join("place"), ".jsonl")
	if err != nil {
		return nil, err
	}
	var maxRev uint64
	var insertedTotal int64
	for _, relPath := range files {
		base := filepath.Base(relPath)
		if !strings.HasPrefix(base, "events-") {
			continue
		}
		fs := FileSummary{Path: relPath, Kind: "place_events_jsonl"}
		var batch []storage.PlaceEvent
		var badMessages []string
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			if err := db.InsertPlaceEventsBatch(ctx, batch); err != nil {
				return err
			}
			batch = batch[:0]
			return nil
		}
		readErr := readJSONLines(filepath.Join(dataDir, relPath), func(lineNo int, line []byte) error {
			var ev legacyPlaceEvent
			if err := json.Unmarshal(line, &ev); err != nil {
				msg := fmt.Sprintf("%s:%d: %v", relPath, lineNo, err)
				if opts.SkipBadLines {
					fs.RecordsSkipped++
					badMessages = append(badMessages, msg)
					return nil
				}
				return errors.New(msg)
			}
			rev := ev.Revision
			if rev != 0 && rev <= maxRev {
				fs.RecordsSkipped++
				return nil
			}
			if rev == 0 {
				rev = maxRev + 1
			}
			if rev > maxRev {
				maxRev = rev
			}
			batch = append(batch, storage.PlaceEvent{
				Revision:    int64(rev),
				Platform:    "global",
				Channel:     "",
				UserID:      ev.User,
				Name:        ev.Name,
				IpHash:      ev.IPHash,
				X:           int64(ev.X),
				Y:           int64(ev.Y),
				Color:       int64(ev.Color),
				TimestampNs: ev.Timestamp.UnixNano(),
			})
			fs.RecordsRead++
			insertedTotal++
			if len(batch) >= 500 {
				return flush()
			}
			return nil
		})
		if readErr != nil {
			fs.Status = "error"
			fs.Message = readErr.Error()
			out = append(out, fs)
			return out, readErr
		}
		if err := flush(); err != nil {
			fs.Status = "error"
			fs.Message = err.Error()
			out = append(out, fs)
			return out, err
		}
		if len(badMessages) > 0 {
			fs.Message = strings.Join(badMessages, "; ")
		}
		fs.RecordsInserted = fs.RecordsRead
		fs.OldTotal = fs.RecordsRead
		fs.NewTotal = fs.RecordsInserted
		fs.Channels = append(fs.Channels, ChannelSummary{
			Platform: "global", Channel: "",
			RecordsRead: fs.RecordsRead, RecordsInserted: fs.RecordsInserted,
			OldTotal: fs.OldTotal, NewTotal: fs.NewTotal,
		})
		fs.Status = "ok"
		out = append(out, fs)
	}

	// users.json
	usersRel := filepath.Join("place", "users.json")
	usersPath := filepath.Join(dataDir, usersRel)
	if _, err := os.Stat(usersPath); err == nil {
		fs := FileSummary{Path: usersRel, Kind: "place_users_json"}
		var raw map[string]string
		if err := readJSONFile(usersPath, &raw); err != nil {
			if opts.SkipBadLines {
				fs.Status = "skipped"
				fs.Message = err.Error()
				out = append(out, fs)
			} else {
				fs.Status = "error"
				fs.Message = err.Error()
				out = append(out, fs)
				return out, err
			}
		} else {
			users := make(map[string]string)
			for id, name := range raw {
				id = strings.TrimSpace(id)
				if id != "" && name != "" {
					users[id] = name
				}
			}
			if err := db.ReplacePlaceUsers(ctx, users); err != nil {
				fs.Status = "error"
				fs.Message = err.Error()
				out = append(out, fs)
				return out, err
			}
			got, err := db.LoadPlaceUsers(ctx)
			if err != nil {
				return out, err
			}
			if len(got) != len(users) {
				err := fmt.Errorf("verify %s: user count got %d, want %d", usersRel, len(got), len(users))
				fs.Status = "error"
				fs.Message = err.Error()
				out = append(out, fs)
				return out, err
			}
			for id, name := range users {
				if got[id] != name {
					err := fmt.Errorf("verify %s: user %q mismatch", usersRel, id)
					fs.Status = "error"
					fs.Message = err.Error()
					out = append(out, fs)
					return out, err
				}
			}
			n := len(users)
			fs.RecordsRead = n
			fs.RecordsInserted = n
			fs.OldTotal = n
			fs.NewTotal = n
			fs.Channels = append(fs.Channels, ChannelSummary{
				Platform: "global", Channel: "",
				RecordsRead: n, RecordsInserted: n, OldTotal: n, NewTotal: n,
			})
			fs.Status = "ok"
			out = append(out, fs)
		}
	}

	// ip-salt
	saltRel := filepath.Join("place", "ip-salt")
	saltPath := filepath.Join(dataDir, saltRel)
	if data, err := os.ReadFile(saltPath); err == nil {
		fs := FileSummary{Path: saltRel, Kind: "place_salt"}
		if len(data) < 16 {
			fs.Status = "skipped"
			fs.Message = "salt shorter than 16 bytes ignored (old loader required >=16 bytes)"
			fs.RecordsSkipped = 1
		} else {
			if err := db.SavePlaceSalt(ctx, data); err != nil {
				fs.Status = "error"
				fs.Message = err.Error()
				out = append(out, fs)
				return out, err
			}
			got, ok, err := db.LoadPlaceSalt(ctx)
			if err != nil || !ok || string(got) != string(data) {
				err := fmt.Errorf("verify %s: salt mismatch", saltRel)
				fs.Status = "error"
				fs.Message = err.Error()
				out = append(out, fs)
				return out, err
			}
			fs.RecordsRead = 1
			fs.RecordsInserted = 1
			fs.OldTotal = len(data)
			fs.NewTotal = len(got)
			fs.Channels = append(fs.Channels, ChannelSummary{
				Platform: "global", Channel: "",
				RecordsRead: 1, RecordsInserted: 1, OldTotal: len(data), NewTotal: len(got),
			})
			fs.Status = "ok"
		}
		out = append(out, fs)
	} else if !os.IsNotExist(err) {
		return out, err
	}

	// Verify event count/max revision.
	count, dbMaxRev, err := db.PlaceEventStats(ctx)
	if err != nil {
		return out, err
	}
	if count != insertedTotal || dbMaxRev != int64(maxRev) {
		err := fmt.Errorf("verify place events: got count=%d max_rev=%d, want count=%d max_rev=%d", count, dbMaxRev, insertedTotal, maxRev)
		if len(out) > 0 {
			out[len(out)-1].Status = "error"
			out[len(out)-1].Message = err.Error()
		}
		return out, err
	}
	return out, nil
}
