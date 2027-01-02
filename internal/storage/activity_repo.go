package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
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

// ActivitySiteChannel is the lightweight per-channel data needed by the public
// site summary. It intentionally omits hourly/daily breakdowns and per-user
// counters.
type ActivitySiteChannel struct {
	Platform      string
	Channel       string
	Totals        map[string]int
	CommandUsage  map[string]int
	ListenerUsage map[string]int
	Users         map[string]struct{}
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

// LoadActivitySiteData returns the aggregate activity data needed by the
// public overview in a few whole-table queries rather than six queries per
// channel. This keeps /api/site/summary fast when activity_events is large.
func (db *DB) LoadActivitySiteData(ctx context.Context) (map[string]ActivitySiteChannel, error) {
	channelRows, err := db.sql.QueryContext(ctx, `
SELECT CAST(MIN(platform) AS TEXT) AS platform, channel
FROM (
    SELECT platform, channel FROM activity_event_channel_totals
    UNION ALL
    SELECT platform, lower(channel) AS channel FROM activity_baseline_channel_totals
)
GROUP BY channel
ORDER BY channel`)
	if err != nil {
		return nil, err
	}
	result := make(map[string]ActivitySiteChannel)
	for channelRows.Next() {
		var platform, channel string
		if err := channelRows.Scan(&platform, &channel); err != nil {
			_ = channelRows.Close()
			return nil, err
		}
		name := strings.ToLower(channel)
		result[name] = ActivitySiteChannel{
			Platform:      platform,
			Channel:       name,
			Totals:        make(map[string]int),
			CommandUsage:  make(map[string]int),
			ListenerUsage: make(map[string]int),
			Users:         make(map[string]struct{}),
		}
	}
	if err := channelRows.Close(); err != nil {
		return nil, err
	}
	if err := channelRows.Err(); err != nil {
		return nil, err
	}
	ensureChannel := func(name string) ActivitySiteChannel {
		name = strings.ToLower(name)
		channel, ok := result[name]
		if !ok {
			channel = ActivitySiteChannel{
				Channel:       name,
				Totals:        make(map[string]int),
				CommandUsage:  make(map[string]int),
				ListenerUsage: make(map[string]int),
				Users:         make(map[string]struct{}),
			}
			result[name] = channel
		}
		return channel
	}

	totalRows, err := db.sql.QueryContext(ctx, `
SELECT channel, kind, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT channel, kind, count FROM activity_event_channel_totals
    UNION ALL
    SELECT lower(activity_baseline_channel_totals.channel) AS channel,
           activity_baseline_channel_totals.kind AS kind,
           activity_baseline_channel_totals.activations AS count
    FROM activity_baseline_channel_totals
)
GROUP BY channel, kind`)
	if err != nil {
		return nil, err
	}
	for totalRows.Next() {
		var channel, kind string
		var count int64
		if err := totalRows.Scan(&channel, &kind, &count); err != nil {
			_ = totalRows.Close()
			return nil, err
		}
		ensureChannel(channel).Totals[kind] = int(count)
	}
	if err := totalRows.Close(); err != nil {
		return nil, err
	}
	if err := totalRows.Err(); err != nil {
		return nil, err
	}

	usageRows, err := db.sql.QueryContext(ctx, `
SELECT channel, kind, target, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT channel, kind, target, count FROM activity_event_usage
    UNION ALL
    SELECT lower(activity_baseline_usage.channel) AS channel,
           activity_baseline_usage.kind AS kind,
           activity_baseline_usage.target AS target,
           activity_baseline_usage.count AS count
    FROM activity_baseline_usage
)
GROUP BY channel, kind, target`)
	if err != nil {
		return nil, err
	}
	for usageRows.Next() {
		var channel, kind, target string
		var count int64
		if err := usageRows.Scan(&channel, &kind, &target, &count); err != nil {
			_ = usageRows.Close()
			return nil, err
		}
		snapshot := ensureChannel(channel)
		switch kind {
		case "command":
			snapshot.CommandUsage[target] = int(count)
		case "listener":
			snapshot.ListenerUsage[target] = int(count)
		}
	}
	if err := usageRows.Close(); err != nil {
		return nil, err
	}
	if err := usageRows.Err(); err != nil {
		return nil, err
	}

	userRows, err := db.sql.QueryContext(ctx, `
SELECT channel, username
FROM (
    SELECT channel, username FROM activity_event_users
    UNION ALL
    SELECT lower(activity_baseline_users.channel) AS channel,
           lower(activity_baseline_users.username) AS username
    FROM activity_baseline_users
    WHERE lower(activity_baseline_users.username) <> ''
)
GROUP BY channel, username`)
	if err != nil {
		return nil, err
	}
	for userRows.Next() {
		var channel, username string
		if err := userRows.Scan(&channel, &username); err != nil {
			_ = userRows.Close()
			return nil, err
		}
		ensureChannel(channel).Users[username] = struct{}{}
	}
	if err := userRows.Close(); err != nil {
		return nil, err
	}
	if err := userRows.Err(); err != nil {
		return nil, err
	}
	return result, nil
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
		dayStart, err := parseLocalDayKey(row.LocalDay)
		if err != nil {
			return err
		}
		if err := q.InsertActivityBaselineChannelDay(ctx, InsertActivityBaselineChannelDayParams{
			Platform: input.Platform, Channel: input.Channel,
			Kind: row.Kind, DayStartS: dayStart, Count: int64(row.Count),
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
