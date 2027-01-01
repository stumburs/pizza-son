package storage

import (
	"context"
	"database/sql"
	"errors"
)

type ActivityEventInput struct {
	Platform    string
	Channel     string
	Kind        string
	TimestampNs int64
	UserID      string
	Username    string
	Target      string
	IsCommand   bool
}

type ActivityChannelRef struct {
	Platform string
	Channel  string
}

type ActivityUserState struct {
	Messages            int
	Commands            int
	ListenerActivations int
	FirstSeenNs         *int64
	LastSeenNs          *int64
}

type ActivityChannelSnapshot struct {
	Platform string
	Channel  string
	Totals   map[string]int
	Hours    map[string]map[string]int
	Days     map[string]map[string]int
	Usage    map[string]map[string]int
	Users    map[string]ActivityUserState
}

type ActivityBaselineTotal struct {
	Kind        string
	Activations int
}

type ActivityBaselineHour struct {
	Kind       string
	HourStartS int64
	Count      int
}

type ActivityBaselineDay struct {
	Kind     string
	LocalDay string
	Count    int
}

type ActivityBaselineUserRow struct {
	Username            string
	Messages            int
	Commands            int
	ListenerActivations int
	FirstSeenNs         *int64
	LastSeenNs          *int64
}

type ActivityBaselineUsageRow struct {
	Kind   string
	Target string
	Count  int
}

type ActivityBaselineInput struct {
	Platform string
	Channel  string
	Totals   []ActivityBaselineTotal
	Hours    []ActivityBaselineHour
	Days     []ActivityBaselineDay
	Users    []ActivityBaselineUserRow
	Usage    []ActivityBaselineUsageRow
}

func (db *DB) InsertActivityEvent(ctx context.Context, input ActivityEventInput) error {
	return db.q.InsertActivityEvent(ctx, InsertActivityEventParams{
		Platform:    input.Platform,
		Channel:     input.Channel,
		Kind:        input.Kind,
		TimestampNs: input.TimestampNs,
		UserID:      input.UserID,
		Username:    input.Username,
		Target:      input.Target,
		IsCommand:   boolInt(input.IsCommand),
	})
}

func (db *DB) InsertActivityEventBatch(ctx context.Context, events []ActivityEventInput) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	for _, input := range events {
		if err := q.InsertActivityEvent(ctx, InsertActivityEventParams{
			Platform:    input.Platform,
			Channel:     input.Channel,
			Kind:        input.Kind,
			TimestampNs: input.TimestampNs,
			UserID:      input.UserID,
			Username:    input.Username,
			Target:      input.Target,
			IsCommand:   boolInt(input.IsCommand),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListActivityEvents(ctx context.Context) ([]ActivityEventInput, error) {
	rows, err := db.q.ListActivityEvents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ActivityEventInput, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActivityEventInput{
			Platform:    row.Platform,
			Channel:     row.Channel,
			Kind:        row.Kind,
			TimestampNs: row.TimestampNs,
			UserID:      row.UserID,
			Username:    row.Username,
			Target:      row.Target,
			IsCommand:   row.IsCommand != 0,
		})
	}
	return out, nil
}

func (db *DB) ListActivityChannels(ctx context.Context) ([]ActivityChannelRef, error) {
	rows, err := db.q.ListActivityChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ActivityChannelRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActivityChannelRef{Platform: row.Platform, Channel: row.Channel})
	}
	return out, nil
}

func (db *DB) LoadActivityChannelData(ctx context.Context, channel string) (ActivityChannelSnapshot, bool, error) {
	platform, err := db.q.GetActivityChannelPlatform(ctx, channel)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ActivityChannelSnapshot{}, false, nil
		}
		return ActivityChannelSnapshot{}, false, err
	}
	snapshot := ActivityChannelSnapshot{
		Platform: platform,
		Channel:  channel,
		Totals:   make(map[string]int),
		Hours:    make(map[string]map[string]int),
		Days:     make(map[string]map[string]int),
		Usage:    make(map[string]map[string]int),
		Users:    make(map[string]ActivityUserState),
	}

	totalRows, err := db.q.ListActivityKindTotals(ctx, channel)
	if err != nil {
		return snapshot, false, err
	}
	for _, row := range totalRows {
		snapshot.Totals[row.Kind] = int(row.Count)
	}

	hourRows, err := db.q.ListActivityHours(ctx, channel)
	if err != nil {
		return snapshot, false, err
	}
	for _, row := range hourRows {
		if snapshot.Hours[row.Kind] == nil {
			snapshot.Hours[row.Kind] = make(map[string]int)
		}
		snapshot.Hours[row.Kind][row.Key] = int(row.Count)
	}

	dayRows, err := db.q.ListActivityDays(ctx, channel)
	if err != nil {
		return snapshot, false, err
	}
	for _, row := range dayRows {
		if snapshot.Days[row.Kind] == nil {
			snapshot.Days[row.Kind] = make(map[string]int)
		}
		snapshot.Days[row.Kind][row.Key] = int(row.Count)
	}

	usageRows, err := db.q.ListActivityUsage(ctx, channel)
	if err != nil {
		return snapshot, false, err
	}
	for _, row := range usageRows {
		if snapshot.Usage[row.Kind] == nil {
			snapshot.Usage[row.Kind] = make(map[string]int)
		}
		snapshot.Usage[row.Kind][row.Target] = int(row.Count)
	}

	userRows, err := db.q.ListActivityUsers(ctx, channel)
	if err != nil {
		return snapshot, false, err
	}
	for _, row := range userRows {
		snapshot.Users[row.Username] = ActivityUserState{
			Messages:            int(row.Messages),
			Commands:            int(row.Commands),
			ListenerActivations: int(row.ListenerActivations),
			FirstSeenNs:         anyToInt64Ptr(row.FirstSeenNs),
			LastSeenNs:          anyToInt64Ptr(row.LastSeenNs),
		}
	}
	return snapshot, true, nil
}

func (db *DB) ReplaceActivityChannelBaselines(ctx context.Context, input ActivityBaselineInput) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteActivityBaselineChannelTotals(ctx, DeleteActivityBaselineChannelTotalsParams{
		Channel: input.Channel, Platform: input.Platform,
	}); err != nil {
		return err
	}
	if err := q.DeleteActivityBaselineChannelHours(ctx, DeleteActivityBaselineChannelHoursParams{
		Channel: input.Channel, Platform: input.Platform,
	}); err != nil {
		return err
	}
	if err := q.DeleteActivityBaselineChannelDays(ctx, DeleteActivityBaselineChannelDaysParams{
		Channel: input.Channel, Platform: input.Platform,
	}); err != nil {
		return err
	}
	if err := q.DeleteActivityBaselineUsers(ctx, DeleteActivityBaselineUsersParams{
		Channel: input.Channel, Platform: input.Platform,
	}); err != nil {
		return err
	}
	if err := q.DeleteActivityBaselineUsage(ctx, DeleteActivityBaselineUsageParams{
		Channel: input.Channel, Platform: input.Platform,
	}); err != nil {
		return err
	}
	for _, row := range input.Totals {
		if err := q.InsertActivityBaselineChannelTotal(ctx, InsertActivityBaselineChannelTotalParams{
			Platform: input.Platform, Channel: input.Channel,
			Kind: row.Kind, Activations: int64(row.Activations),
		}); err != nil {
			return err
		}
	}
	for _, row := range input.Hours {
		if err := q.InsertActivityBaselineChannelHour(ctx, InsertActivityBaselineChannelHourParams{
			Platform: input.Platform, Channel: input.Channel,
			Kind: row.Kind, HourStartS: row.HourStartS, Count: int64(row.Count),
		}); err != nil {
			return err
		}
	}
	for _, row := range input.Days {
		if err := q.InsertActivityBaselineChannelDay(ctx, InsertActivityBaselineChannelDayParams{
			Platform: input.Platform, Channel: input.Channel,
			Kind: row.Kind, LocalDay: row.LocalDay, Count: int64(row.Count),
		}); err != nil {
			return err
		}
	}
	for _, row := range input.Users {
		if err := q.InsertActivityBaselineUser(ctx, InsertActivityBaselineUserParams{
			Platform: input.Platform, Channel: input.Channel, Username: row.Username,
			Messages: int64(row.Messages), Commands: int64(row.Commands),
			ListenerActivations: int64(row.ListenerActivations),
			FirstSeenNs:         nullInt64(row.FirstSeenNs),
			LastSeenNs:          nullInt64(row.LastSeenNs),
		}); err != nil {
			return err
		}
	}
	for _, row := range input.Usage {
		if err := q.InsertActivityBaselineUsage(ctx, InsertActivityBaselineUsageParams{
			Platform: input.Platform, Channel: input.Channel,
			Kind: row.Kind, Target: row.Target, Count: int64(row.Count),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
