package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var snowflakeRe = regexp.MustCompile(`^\d{17,20}$`)

// PlatformForChannel preserves the bot's existing convention: numeric
// snowflake-shaped channel keys are treated as Discord-like; everything else
// is Twitch. Fluxer uses the same ID shape and is treated as Discord-like here
// as well (see docs/storage.md open question).
func PlatformForChannel(channel string) string {
	if snowflakeRe.MatchString(channel) {
		return "discord"
	}
	return "twitch"
}

type BertChannelRef struct {
	Platform string
	Channel  string
}

type BertChannelTotal struct {
	Platform string
	Channel  string
	Total    int64
}

type BertRecordInput struct {
	Count           int
	ZazaCount       int
	ZazaLCount      int
	DoubleZazaCount int
	FirstSeenNs     *int64
	LastSeenNs      *int64
}

type BertUserInput struct {
	TotalActivations  int
	TotalZazas        int
	TotalZazaLs       int
	TotalDoubleZazas  int
	BertRecords       map[string]BertRecordInput
	DailyActivations  map[string]int
	HourlyActivations map[string]int
}

type BertActivationInput struct {
	Username    string
	Bert        string
	TimestampNs int64
	IsZaza      bool
	IsZazaL     bool
	DoubleZaza  bool
}

type BertGoldEvent struct {
	Username    string
	TimestampNs int64
}

// BertChannelInput is the legacy in-memory shape of one channel. ReplaceBertChannel
// recomputes raw activation rows plus baseline tables from this combined view.
type BertChannelInput struct {
	Berts                []string
	UserStats            map[string]BertUserInput
	DailyActivations     map[string]int
	HourlyActivations    map[string]int
	GoldenzazabertEvents []BertGoldEvent
	ActivationLog        []BertActivationInput
}

type BertUserTotal struct {
	Username         string
	TotalActivations int
	TotalZazas       int
	TotalZazaLs      int
	TotalDoubleZazas int
}

type BertUserRecord struct {
	Username        string
	Bert            string
	Count           int
	ZazaCount       int
	ZazaLCount      int
	DoubleZazaCount int
	FirstSeenNs     *int64
	LastSeenNs      *int64
}

type BertChannelSummary struct {
	Platform     string
	Channel      string
	Berts        []string
	Users        []BertUserTotal
	Records      []BertUserRecord
	UserHours    map[string]map[string]int
	UserDays     map[string]map[string]int
	ChannelHours map[string]int
	ChannelDays  map[string]int
	GoldEvents   []BertGoldEvent
}

type BertActivationRow struct {
	Username    string
	Bert        string
	TimestampNs int64
	IsZaza      bool
	IsZazaL     bool
	DoubleZaza  bool
}

// BertDiffError reports a legacy aggregate that cannot be represented without
// inventing events or clamping a negative difference.
type BertDiffError struct {
	Platform string
	Channel  string
	User     string
	Bert     string
	Field    string
	Key      string
	Stored   int64
	Derived  int64
}

func (e *BertDiffError) Error() string {
	scope := fmt.Sprintf("channel %q", e.Channel)
	if e.User != "" {
		scope += fmt.Sprintf(" user %q", e.User)
	}
	if e.Bert != "" {
		scope += fmt.Sprintf(" bert %q", e.Bert)
	}
	key := ""
	if e.Key != "" {
		key = fmt.Sprintf(" %q", e.Key)
	}
	return fmt.Sprintf("irreconcilable bert aggregate for %s%s: stored %s=%d, derived from raw/baseline=%d (negative difference)",
		scope, key, e.Field, e.Stored, e.Derived)
}

func (db *DB) EnsureBertChannel(ctx context.Context, platform, channel string) error {
	return db.q.EnsureBertChannel(ctx, EnsureBertChannelParams{Platform: platform, Channel: channel})
}

func (db *DB) BertChannelExists(ctx context.Context, platform, channel string) (bool, error) {
	n, err := db.q.BertChannelExists(ctx, BertChannelExistsParams{Platform: platform, Channel: channel})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (db *DB) ListBertChannels(ctx context.Context) ([]BertChannelRef, error) {
	rows, err := db.q.ListBertChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BertChannelRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, BertChannelRef{Platform: row.Platform, Channel: row.Channel})
	}
	return out, nil
}

func (db *DB) ListBertChannelTotals(ctx context.Context) ([]BertChannelTotal, error) {
	rows, err := db.q.ListBertChannelTotals(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BertChannelTotal, 0, len(rows))
	for _, row := range rows {
		out = append(out, BertChannelTotal{Platform: row.Platform, Channel: row.Channel, Total: row.Total})
	}
	return out, nil
}

func (db *DB) ListBertCatalog(ctx context.Context, platform, channel string) ([]string, error) {
	return db.q.ListBertCatalog(ctx, ListBertCatalogParams{Platform: platform, Channel: channel})
}

func (db *DB) AddBertCatalog(ctx context.Context, platform, channel, name string) (bool, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.EnsureBertChannel(ctx, EnsureBertChannelParams{Platform: platform, Channel: channel}); err != nil {
		return false, err
	}
	names, err := q.ListBertCatalog(ctx, ListBertCatalogParams{Platform: platform, Channel: channel})
	if err != nil {
		return false, err
	}
	for _, existing := range names {
		if existing == name {
			if err := tx.Commit(); err != nil {
				return false, err
			}
			return false, nil
		}
	}
	next, err := q.GetBertCatalogNextPosition(ctx, GetBertCatalogNextPositionParams{Platform: platform, Channel: channel})
	if err != nil {
		return false, err
	}
	if err := q.InsertBertCatalog(ctx, InsertBertCatalogParams{
		Platform: platform, Channel: channel, Position: next, Name: name,
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (db *DB) RemoveBertCatalog(ctx context.Context, platform, channel, name string) (bool, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.EnsureBertChannel(ctx, EnsureBertChannelParams{Platform: platform, Channel: channel}); err != nil {
		return false, err
	}
	removed, err := q.DeleteBertCatalogName(ctx, DeleteBertCatalogNameParams{
		Platform: platform, Channel: channel, Name: name,
	})
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return removed > 0, nil
}

// InsertBertActivation appends one raw activation and, for goldenzazabert, its
// hall-of-fame event in the same transaction.
func (db *DB) InsertBertActivation(ctx context.Context, platform, channel, username, bert string, timestampNs int64, isZaza, isZazaL, doubleZaza bool) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.EnsureBertChannel(ctx, EnsureBertChannelParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	baseline, baselineErr := q.GetBertBaselineUserBert(ctx, GetBertBaselineUserBertParams{
		Platform: platform, Channel: channel, Username: username, Bert: bert,
	})
	hasBaseline := baselineErr == nil
	if baselineErr != nil && !errors.Is(baselineErr, sql.ErrNoRows) {
		return baselineErr
	}
	rawBefore := int64(0)
	if hasBaseline {
		rawBefore, err = q.CountBertActivationsForUserBert(ctx, CountBertActivationsForUserBertParams{
			Platform: platform, Channel: channel, Username: username, Bert: bert,
		})
		if err != nil {
			return err
		}
	}
	if err := q.InsertBertActivation(ctx, InsertBertActivationParams{
		Platform:    platform,
		Channel:     channel,
		Username:    username,
		Bert:        bert,
		TimestampNs: timestampNs,
		IsZaza:      boolInt(isZaza),
		IsZazaL:     boolInt(isZazaL),
		DoubleZaza:  boolInt(doubleZaza),
	}); err != nil {
		return err
	}
	if hasBaseline {
		firstSeen := baseline.FirstSeenNs
		if rawBefore+baseline.Count == 0 {
			firstSeen = sql.NullInt64{Int64: timestampNs, Valid: true}
		}
		if err := q.UpdateBertBaselineUserBertTimestamps(ctx, UpdateBertBaselineUserBertTimestampsParams{
			Platform:    platform,
			Channel:     channel,
			Username:    username,
			Bert:        bert,
			FirstSeenNs: firstSeen,
			LastSeenNs:  sql.NullInt64{Int64: timestampNs, Valid: true},
		}); err != nil {
			return err
		}
	}
	if bert == "goldenzazabert" {
		if err := q.InsertGoldenzazabertEvent(ctx, InsertGoldenzazabertEventParams{
			Platform: platform, Channel: channel, Username: username, TimestampNs: timestampNs,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func (db *DB) LoadBertChannelSummary(ctx context.Context, platform, channel string) (BertChannelSummary, bool, error) {
	exists, err := db.BertChannelExists(ctx, platform, channel)
	if err != nil || !exists {
		return BertChannelSummary{}, exists, err
	}
	summary := BertChannelSummary{
		Platform:     platform,
		Channel:      channel,
		UserHours:    make(map[string]map[string]int),
		UserDays:     make(map[string]map[string]int),
		ChannelHours: make(map[string]int),
		ChannelDays:  make(map[string]int),
	}

	berts, err := db.q.ListBertCatalog(ctx, ListBertCatalogParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	summary.Berts = berts

	userRows, err := db.q.ListBertUserTotals(ctx, ListBertUserTotalsParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range userRows {
		summary.Users = append(summary.Users, BertUserTotal{
			Username:         row.Username,
			TotalActivations: int(row.TotalActivations),
			TotalZazas:       int(row.TotalZazas),
			TotalZazaLs:      int(row.TotalZazaLs),
			TotalDoubleZazas: int(row.TotalDoubleZazas),
		})
	}

	recordRows, err := db.q.ListBertUserRecords(ctx, ListBertUserRecordsParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range recordRows {
		summary.Records = append(summary.Records, BertUserRecord{
			Username:        row.Username,
			Bert:            row.Bert,
			Count:           int(row.Count),
			ZazaCount:       int(row.ZazaCount),
			ZazaLCount:      int(row.ZazaLCount),
			DoubleZazaCount: int(row.DoubleZazaCount),
			FirstSeenNs:     anyToInt64Ptr(row.FirstSeenNs),
			LastSeenNs:      anyToInt64Ptr(row.LastSeenNs),
		})
	}

	hourRows, err := db.q.ListBertChannelHours(ctx, ListBertChannelHoursParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range hourRows {
		summary.ChannelHours[row.Key] = int(row.Count)
	}

	dayRows, err := db.q.ListBertChannelDays(ctx, ListBertChannelDaysParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range dayRows {
		summary.ChannelDays[row.Key] = int(row.Count)
	}

	userHourRows, err := db.q.ListBertUserHours(ctx, ListBertUserHoursParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range userHourRows {
		if summary.UserHours[row.Username] == nil {
			summary.UserHours[row.Username] = make(map[string]int)
		}
		summary.UserHours[row.Username][row.Key] = int(row.Count)
	}

	userDayRows, err := db.q.ListBertUserDays(ctx, ListBertUserDaysParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range userDayRows {
		if summary.UserDays[row.Username] == nil {
			summary.UserDays[row.Username] = make(map[string]int)
		}
		summary.UserDays[row.Username][row.Key] = int(row.Count)
	}

	goldRows, err := db.q.ListBertGoldenzazabertEvents(ctx, ListBertGoldenzazabertEventsParams{Platform: platform, Channel: channel})
	if err != nil {
		return BertChannelSummary{}, false, err
	}
	for _, row := range goldRows {
		summary.GoldEvents = append(summary.GoldEvents, BertGoldEvent{
			Username: row.Username, TimestampNs: row.TimestampNs,
		})
	}

	return summary, true, nil
}

func (db *DB) LoadBertActivationLog(ctx context.Context, platform, channel string) ([]BertActivationRow, error) {
	rows, err := db.q.ListBertActivationLog(ctx, ListBertActivationLogParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, err
	}
	out := make([]BertActivationRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, BertActivationRow{
			Username:    row.Username,
			Bert:        row.Bert,
			TimestampNs: row.TimestampNs,
			IsZaza:      row.IsZaza != 0,
			IsZazaL:     row.IsZazaL != 0,
			DoubleZaza:  row.DoubleZaza != 0,
		})
	}
	return out, nil
}

func (db *DB) BackupDatabase(ctx context.Context, dest string) error {
	if _, err := db.sql.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(dest, "'", "''")+"'"); err != nil {
		return fmt.Errorf("vacuum into %s: %w", dest, err)
	}
	return nil
}

type rawBertRecord struct {
	count, zaza, zazaL, double int
	minNs, maxNs               int64
}

// ReplaceBertChannel rewrites one channel's raw activations, catalog, gold
// events and baseline tables so the combined queries reproduce input exactly.
func (db *DB) ReplaceBertChannel(ctx context.Context, platform, channel string, input BertChannelInput) error {
	_, err := db.ReplaceBertChannelWithWarnings(ctx, platform, channel, input)
	return err
}

// ReplaceBertChannelWithWarnings is ReplaceBertChannel but returns warnings
// for legacy aggregates that were lower than the raw event records. Raw events
// remain authoritative in those cases; baseline rows are not made negative.
func (db *DB) ReplaceBertChannelWithWarnings(ctx context.Context, platform, channel string, input BertChannelInput) ([]string, error) {
	return db.replaceBertChannel(ctx, platform, channel, input)
}

func (db *DB) replaceBertChannel(ctx context.Context, platform, channel string, input BertChannelInput) ([]string, error) {
	var warnings []string
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return warnings, err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)

	if err := q.EnsureBertChannel(ctx, EnsureBertChannelParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertCatalog(ctx, DeleteBertCatalogParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	for i, name := range input.Berts {
		if err := q.InsertBertCatalog(ctx, InsertBertCatalogParams{
			Platform: platform, Channel: channel, Position: int64(i), Name: name,
		}); err != nil {
			return warnings, fmt.Errorf("insert bert catalog %s/%s %q: %w", platform, channel, name, err)
		}
	}

	if err := q.DeleteBertActivations(ctx, DeleteBertActivationsParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteGoldenzazabertEvents(ctx, DeleteGoldenzazabertEventsParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselines(ctx, DeleteBertBaselinesParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselineUserTotals(ctx, DeleteBertBaselineUserTotalsParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselineChannelHours(ctx, DeleteBertBaselineChannelHoursParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselineUserHours(ctx, DeleteBertBaselineUserHoursParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselineChannelDays(ctx, DeleteBertBaselineChannelDaysParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}
	if err := q.DeleteBertBaselineUserDays(ctx, DeleteBertBaselineUserDaysParams{Platform: platform, Channel: channel}); err != nil {
		return warnings, err
	}

	rawRecords := make(map[string]map[string]*rawBertRecord)
	rawUserHours := make(map[string]map[string]int)
	rawUserDays := make(map[string]map[string]int)
	rawChannelHours := make(map[string]int)
	rawChannelDays := make(map[string]int)

	for _, activation := range input.ActivationLog {
		if err := q.InsertBertActivation(ctx, InsertBertActivationParams{
			Platform:    platform,
			Channel:     channel,
			Username:    activation.Username,
			Bert:        activation.Bert,
			TimestampNs: activation.TimestampNs,
			IsZaza:      boolInt(activation.IsZaza),
			IsZazaL:     boolInt(activation.IsZazaL),
			DoubleZaza:  boolInt(activation.DoubleZaza),
		}); err != nil {
			return warnings, err
		}
		recs := rawRecords[activation.Username]
		if recs == nil {
			recs = make(map[string]*rawBertRecord)
			rawRecords[activation.Username] = recs
		}
		rec := recs[activation.Bert]
		if rec == nil {
			rec = &rawBertRecord{minNs: activation.TimestampNs, maxNs: activation.TimestampNs}
			recs[activation.Bert] = rec
		}
		rec.count++
		if activation.IsZaza {
			rec.zaza++
		}
		if activation.IsZazaL {
			rec.zazaL++
		}
		if activation.DoubleZaza {
			rec.double++
		}
		if activation.TimestampNs < rec.minNs {
			rec.minNs = activation.TimestampNs
		}
		if activation.TimestampNs > rec.maxNs {
			rec.maxNs = activation.TimestampNs
		}

		ts := time.Unix(0, activation.TimestampNs).In(time.Local)
		hourKey := ts.Format(localHourFormat)
		dayKey := ts.Format(localDayFormat)
		if rawUserHours[activation.Username] == nil {
			rawUserHours[activation.Username] = make(map[string]int)
		}
		if rawUserDays[activation.Username] == nil {
			rawUserDays[activation.Username] = make(map[string]int)
		}
		rawUserHours[activation.Username][hourKey]++
		rawUserDays[activation.Username][dayKey]++
		rawChannelHours[hourKey]++
		rawChannelDays[dayKey]++
	}

	for _, event := range input.GoldenzazabertEvents {
		if err := q.InsertGoldenzazabertEvent(ctx, InsertGoldenzazabertEventParams{
			Platform: platform, Channel: channel, Username: event.Username, TimestampNs: event.TimestampNs,
		}); err != nil {
			return warnings, err
		}
	}

	// Channel hourly timelines.
	channelHourBase, err := computeHourBaselines(platform, channel, "", input.HourlyActivations, rawChannelHours, &warnings)
	if err != nil {
		return warnings, err
	}
	for key, count := range channelHourBase {
		hourStart, err := parseLocalHourKey(key)
		if err != nil {
			return warnings, err
		}
		if err := q.InsertBertBaselineChannelHour(ctx, InsertBertBaselineChannelHourParams{
			Platform: platform, Channel: channel, HourStartS: hourStart, Count: int64(count),
		}); err != nil {
			return warnings, err
		}
	}
	channelDayBase, err := computeDayBaselines(platform, channel, "", input.DailyActivations, rawChannelDays, channelHourBase, &warnings)
	if err != nil {
		return warnings, err
	}
	for day, count := range channelDayBase {
		dayStart, err := parseLocalDayKey(day)
		if err != nil {
			return warnings, err
		}
		if err := q.InsertBertBaselineChannelDay(ctx, InsertBertBaselineChannelDayParams{
			Platform: platform, Channel: channel, DayStartS: dayStart, Count: int64(count),
		}); err != nil {
			return warnings, err
		}
	}

	users := make([]string, 0, len(input.UserStats))
	for user := range input.UserStats {
		users = append(users, user)
	}
	sort.Strings(users)

	for _, user := range users {
		st := input.UserStats[user]

		// Per-user hourly/day timelines.
		userHourBase, err := computeHourBaselines(platform, channel, user, st.HourlyActivations, rawUserHours[user], &warnings)
		if err != nil {
			return warnings, err
		}
		for key, count := range userHourBase {
			hourStart, err := parseLocalHourKey(key)
			if err != nil {
				return warnings, err
			}
			if err := q.InsertBertBaselineUserHour(ctx, InsertBertBaselineUserHourParams{
				Platform: platform, Channel: channel, Username: user, HourStartS: hourStart, Count: int64(count),
			}); err != nil {
				return warnings, err
			}
		}
		userDayBase, err := computeDayBaselines(platform, channel, user, st.DailyActivations, rawUserDays[user], userHourBase, &warnings)
		if err != nil {
			return warnings, err
		}
		for day, count := range userDayBase {
			dayStart, err := parseLocalDayKey(day)
			if err != nil {
				return warnings, err
			}
			if err := q.InsertBertBaselineUserDay(ctx, InsertBertBaselineUserDayParams{
				Platform: platform, Channel: channel, Username: user, DayStartS: dayStart, Count: int64(count),
			}); err != nil {
				return warnings, err
			}
		}

		// Per-user/bert records.
		bertNames := make([]string, 0, len(st.BertRecords))
		for bert := range st.BertRecords {
			bertNames = append(bertNames, bert)
		}
		sort.Strings(bertNames)
		sumCount, sumZaza, sumZazaL, sumDouble := 0, 0, 0, 0
		for _, bert := range bertNames {
			record := st.BertRecords[bert]
			sumCount += record.Count
			sumZaza += record.ZazaCount
			sumZazaL += record.ZazaLCount
			sumDouble += record.DoubleZazaCount

			var raw rawBertRecord
			if recs := rawRecords[user]; recs != nil {
				if found := recs[bert]; found != nil {
					raw = *found
				}
			}
			diffCount := record.Count - raw.count
			diffZaza := record.ZazaCount - raw.zaza
			diffZazaL := record.ZazaLCount - raw.zazaL
			diffDouble := record.DoubleZazaCount - raw.double
			if diffCount < 0 {
				warnings = append(warnings, negativeBertWarning(platform, channel, user, bert, "count", int64(record.Count), int64(raw.count)))
				diffCount = 0
			}
			if diffZaza < 0 {
				warnings = append(warnings, negativeBertWarning(platform, channel, user, bert, "zaza_count", int64(record.ZazaCount), int64(raw.zaza)))
				diffZaza = 0
			}
			if diffZazaL < 0 {
				warnings = append(warnings, negativeBertWarning(platform, channel, user, bert, "zaza_l_count", int64(record.ZazaLCount), int64(raw.zazaL)))
				diffZazaL = 0
			}
			if diffDouble < 0 {
				warnings = append(warnings, negativeBertWarning(platform, channel, user, bert, "double_zaza_count", int64(record.DoubleZazaCount), int64(raw.double)))
				diffDouble = 0
			}

			// Always keep a baseline row per legacy record. Besides the count
			// surplus, it carries the legacy FirstSeen/LastSeen exactly (even
			// when zero or different from raw event timestamps).
			if err := q.InsertBertBaselineUserBert(ctx, InsertBertBaselineUserBertParams{
				Platform:        platform,
				Channel:         channel,
				Username:        user,
				Bert:            bert,
				Count:           int64(diffCount),
				ZazaCount:       int64(diffZaza),
				ZazaLCount:      int64(diffZazaL),
				DoubleZazaCount: int64(diffDouble),
				FirstSeenNs:     nullInt64(record.FirstSeenNs),
				LastSeenNs:      nullInt64(record.LastSeenNs),
			}); err != nil {
				return warnings, err
			}
		}

		// Stored total counters can exceed the sum of per-bert records; keep the
		// remainder in its own baseline so totals stay exact.
		residualActivations := st.TotalActivations - sumCount
		residualZazas := st.TotalZazas - sumZaza
		residualZazaLs := st.TotalZazaLs - sumZazaL
		residualDouble := st.TotalDoubleZazas - sumDouble
		if residualActivations < 0 {
			warnings = append(warnings, negativeBertWarning(platform, channel, user, "", "total_activations", int64(st.TotalActivations), int64(sumCount)))
			residualActivations = 0
		}
		if residualZazas < 0 {
			warnings = append(warnings, negativeBertWarning(platform, channel, user, "", "total_zazas", int64(st.TotalZazas), int64(sumZaza)))
			residualZazas = 0
		}
		if residualZazaLs < 0 {
			warnings = append(warnings, negativeBertWarning(platform, channel, user, "", "total_zaza_ls", int64(st.TotalZazaLs), int64(sumZazaL)))
			residualZazaLs = 0
		}
		if residualDouble < 0 {
			warnings = append(warnings, negativeBertWarning(platform, channel, user, "", "total_double_zazas", int64(st.TotalDoubleZazas), int64(sumDouble)))
			residualDouble = 0
		}
		if err := q.InsertBertBaselineUserTotal(ctx, InsertBertBaselineUserTotalParams{
			Platform:    platform,
			Channel:     channel,
			Username:    user,
			Activations: int64(residualActivations),
			Zazas:       int64(residualZazas),
			ZazaLs:      int64(residualZazaLs),
			DoubleZazas: int64(residualDouble),
		}); err != nil {
			return warnings, err
		}
	}

	// Any activation rows for users missing from input.UserStats would make
	// totals inconsistent; check raw users were covered.
	for user := range rawRecords {
		if _, ok := input.UserStats[user]; !ok {
			warnings = append(warnings, negativeBertWarning(platform, channel, user, "", "total_activations", 0, int64(countRawUserRecords(rawRecords[user]))))
		}
	}

	return warnings, tx.Commit()
}

func negativeBertWarning(platform, channel, user, bert, field string, stored, derived int64) string {
	e := &BertDiffError{Platform: platform, Channel: channel, User: user, Bert: bert, Field: field, Stored: stored, Derived: derived}
	return e.Error() + "; using raw events for this aggregate instead of clamping"
}

func countRawUserRecords(recs map[string]*rawBertRecord) int {
	total := 0
	for _, rec := range recs {
		total += rec.count
	}
	return total
}

func computeHourBaselines(platform, channel, user string, combined, raw map[string]int, warnings *[]string) (map[string]int, error) {
	keys := make(map[string]struct{}, len(combined)+len(raw))
	for key := range combined {
		keys[key] = struct{}{}
	}
	for key := range raw {
		keys[key] = struct{}{}
	}
	base := make(map[string]int)
	for key := range keys {
		stored := combined[key]
		derived := raw[key]
		if stored < derived {
			e := &BertDiffError{Platform: platform, Channel: channel, User: user, Field: "hourly_activations", Key: key, Stored: int64(stored), Derived: int64(derived)}
			*warnings = append(*warnings, e.Error()+"; using raw events for this aggregate instead of clamping")
			continue
		}
		if stored > derived {
			base[key] = stored - derived
		}
	}
	return base, nil
}

func computeDayBaselines(platform, channel, user string, combined, raw, hourBase map[string]int, warnings *[]string) (map[string]int, error) {
	hourByDay := make(map[string]int)
	for key, count := range hourBase {
		if len(key) < 10 {
			return nil, fmt.Errorf("invalid legacy bert hour key %q for %s/%s", key, platform, channel)
		}
		hourByDay[key[:10]] += count
	}
	keys := make(map[string]struct{}, len(combined)+len(raw)+len(hourByDay))
	for key := range combined {
		keys[key] = struct{}{}
	}
	for key := range raw {
		keys[key] = struct{}{}
	}
	for key := range hourByDay {
		keys[key] = struct{}{}
	}
	base := make(map[string]int)
	for key := range keys {
		stored := combined[key]
		derived := raw[key] + hourByDay[key]
		if stored < derived {
			e := &BertDiffError{Platform: platform, Channel: channel, User: user, Field: "daily_activations", Key: key, Stored: int64(stored), Derived: int64(derived)}
			*warnings = append(*warnings, e.Error()+"; using raw events for this aggregate instead of clamping")
			continue
		}
		if stored > derived {
			base[key] = stored - derived
		}
	}
	return base, nil
}

func parseLocalHourKey(key string) (int64, error) {
	if key == "" {
		return 0, errors.New("empty bert hour key")
	}
	t, err := time.ParseInLocation(localHourFormat, key, time.Local)
	if err != nil {
		return 0, fmt.Errorf("invalid bert hour key %q: %w", key, err)
	}
	return t.Unix(), nil
}

func parseLocalDayKey(key string) (int64, error) {
	if key == "" {
		return 0, errors.New("empty local day key")
	}
	t, err := time.ParseInLocation(localDayFormat, key, time.Local)
	if err != nil {
		return 0, fmt.Errorf("invalid local day key %q: %w", key, err)
	}
	return t.Unix(), nil
}

func nullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func anyToInt64Ptr(v any) *int64 {
	if v == nil {
		return nil
	}
	var n int64
	switch x := v.(type) {
	case int64:
		n = x
	case int32:
		n = int64(x)
	case float64:
		n = int64(x)
	case []byte:
		parsed, err := strconv.ParseInt(string(x), 10, 64)
		if err != nil {
			return nil
		}
		n = parsed
	case string:
		parsed, err := strconv.ParseInt(x, 10, 64)
		if err != nil {
			return nil
		}
		n = parsed
	default:
		return nil
	}
	return &n
}
