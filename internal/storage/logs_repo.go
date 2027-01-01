package storage

import "context"

type ChatLogEntry struct {
	Platform    string
	Channel     string
	Username    string
	Message     string
	TimestampMs int64
	FirstMsg    bool
	Subscriber  bool
	VIP         bool
	Mod         bool
	Broadcaster bool
}

type ChatLogStat struct {
	Platform         string
	Channel          string
	Count            int64
	SumTimestampMs   int64
	SumMessageLength int64
}

func (db *DB) InsertChatLog(ctx context.Context, entry ChatLogEntry) error {
	return db.q.InsertChatLog(ctx, InsertChatLogParams{
		Platform:    entry.Platform,
		Channel:     entry.Channel,
		Username:    entry.Username,
		Message:     entry.Message,
		TimestampMs: entry.TimestampMs,
		FirstMsg:    boolInt(entry.FirstMsg),
		Subscriber:  boolInt(entry.Subscriber),
		Vip:         boolInt(entry.VIP),
		Mod:         boolInt(entry.Mod),
		Broadcaster: boolInt(entry.Broadcaster),
	})
}

func (db *DB) InsertChatLogBatch(ctx context.Context, entries []ChatLogEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	for _, entry := range entries {
		if err := q.InsertChatLog(ctx, InsertChatLogParams{
			Platform:    entry.Platform,
			Channel:     entry.Channel,
			Username:    entry.Username,
			Message:     entry.Message,
			TimestampMs: entry.TimestampMs,
			FirstMsg:    boolInt(entry.FirstMsg),
			Subscriber:  boolInt(entry.Subscriber),
			Vip:         boolInt(entry.VIP),
			Mod:         boolInt(entry.Mod),
			Broadcaster: boolInt(entry.Broadcaster),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListChatLogs(ctx context.Context, platform, channel string) ([]ChatLogEntry, error) {
	rows, err := db.q.ListChatLogs(ctx, ListChatLogsParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, err
	}
	out := make([]ChatLogEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, ChatLogEntry{
			Platform:    row.Platform,
			Channel:     row.Channel,
			Username:    row.Username,
			Message:     row.Message,
			TimestampMs: row.TimestampMs,
			FirstMsg:    row.FirstMsg != 0,
			Subscriber:  row.Subscriber != 0,
			VIP:         row.Vip != 0,
			Mod:         row.Mod != 0,
			Broadcaster: row.Broadcaster != 0,
		})
	}
	return out, nil
}

func (db *DB) ChatLogStats(ctx context.Context) ([]ChatLogStat, error) {
	rows, err := db.q.ChatLogStats(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ChatLogStat, 0, len(rows))
	for _, row := range rows {
		out = append(out, ChatLogStat{
			Platform:         row.Platform,
			Channel:          row.Channel,
			Count:            row.Count,
			SumTimestampMs:   row.SumTimestampMs,
			SumMessageLength: row.SumMessageLength,
		})
	}
	return out, nil
}
