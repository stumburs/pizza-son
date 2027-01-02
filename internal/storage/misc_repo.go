package storage

import (
	"context"
	"database/sql"
	"errors"
	"sort"
)

// Currency.
func (db *DB) LoadCurrencyBalances(ctx context.Context, platform string) (map[string]int, error) {
	rows, err := db.q.ListCurrencyBalances(ctx, platform)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.UserID] = int(row.Balance)
	}
	return out, nil
}

func (db *DB) UpsertCurrencyBalances(ctx context.Context, platform string, balances map[string]int) error {
	if len(balances) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	keys := sortedMapKeys(balances)
	for _, userID := range keys {
		if err := q.UpsertCurrencyBalance(ctx, UpsertCurrencyBalanceParams{
			Platform: platform, UserID: userID, Balance: int64(balances[userID]),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ReplaceCurrencyBalances(ctx context.Context, platform string, balances map[string]int) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteCurrencyBalances(ctx, platform); err != nil {
		return err
	}
	for _, userID := range sortedMapKeys(balances) {
		if err := q.UpsertCurrencyBalance(ctx, UpsertCurrencyBalanceParams{
			Platform: platform, UserID: userID, Balance: int64(balances[userID]),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Mudwrestle.
type MudwrestleRow struct {
	Wins       int
	Losses     int
	SlicesWon  int
	SlicesLost int
}

func (db *DB) LoadMudwrestleStats(ctx context.Context, platform string) (map[string]MudwrestleRow, error) {
	rows, err := db.q.ListMudwrestleStats(ctx, platform)
	if err != nil {
		return nil, err
	}
	out := make(map[string]MudwrestleRow, len(rows))
	for _, row := range rows {
		out[row.UserID] = MudwrestleRow{
			Wins:       int(row.Wins),
			Losses:     int(row.Losses),
			SlicesWon:  int(row.SlicesWon),
			SlicesLost: int(row.SlicesLost),
		}
	}
	return out, nil
}

func (db *DB) UpsertMudwrestleStats(ctx context.Context, platform, userID string, row MudwrestleRow) error {
	return db.q.UpsertMudwrestleStats(ctx, UpsertMudwrestleStatsParams{
		Platform:   platform,
		UserID:     userID,
		Wins:       int64(row.Wins),
		Losses:     int64(row.Losses),
		SlicesWon:  int64(row.SlicesWon),
		SlicesLost: int64(row.SlicesLost),
	})
}

func (db *DB) ReplaceMudwrestleStats(ctx context.Context, platform string, rows map[string]MudwrestleRow) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteMudwrestleStats(ctx, platform); err != nil {
		return err
	}
	for _, userID := range sortedMapKeys(rows) {
		row := rows[userID]
		if err := q.UpsertMudwrestleStats(ctx, UpsertMudwrestleStatsParams{
			Platform: platform, UserID: userID,
			Wins: int64(row.Wins), Losses: int64(row.Losses),
			SlicesWon: int64(row.SlicesWon), SlicesLost: int64(row.SlicesLost),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Counters.
type CounterRecord struct {
	Platform string
	Channel  string
	Name     string
	Value    int
	Message  string
}

func (db *DB) LoadCounters(ctx context.Context) ([]CounterRecord, error) {
	rows, err := db.q.ListCounters(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CounterRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, CounterRecord{
			Platform: row.Platform,
			Channel:  row.Channel,
			Name:     row.Name,
			Value:    int(row.Value),
			Message:  row.Message,
		})
	}
	return out, nil
}

func (db *DB) UpsertCounter(ctx context.Context, row CounterRecord) error {
	return db.q.UpsertCounter(ctx, UpsertCounterParams{
		Platform: row.Platform, Channel: row.Channel, Name: row.Name,
		Value: int64(row.Value), Message: row.Message,
	})
}

func (db *DB) DeleteCounter(ctx context.Context, platform, channel, name string) error {
	return db.q.DeleteCounter(ctx, DeleteCounterParams{Platform: platform, Channel: channel, Name: name})
}

func (db *DB) ReplaceCounters(ctx context.Context, rows []CounterRecord) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllCounters(ctx); err != nil {
		return err
	}
	for _, row := range rows {
		if err := q.UpsertCounter(ctx, UpsertCounterParams{
			Platform: row.Platform, Channel: row.Channel, Name: row.Name,
			Value: int64(row.Value), Message: row.Message,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Signups.
type SignupRecord struct {
	Platform            string
	Channel             string
	UserID              string
	Username            string
	DisplayName         string
	TwitchURL           string
	SignedUpAtS         int64
	SignedUpFromViewers int
	FirstMessage        bool
}

func (db *DB) ListSignups(ctx context.Context) ([]SignupRecord, error) {
	rows, err := db.q.ListSignups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SignupRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, SignupRecord{
			Platform:            row.Platform,
			Channel:             row.Channel,
			UserID:              row.UserID,
			Username:            row.Username,
			DisplayName:         row.DisplayName,
			TwitchURL:           row.TwitchUrl,
			SignedUpAtS:         row.SignedUpAtS,
			SignedUpFromViewers: int(row.SignedUpFromViewers),
			FirstMessage:        row.FirstMessage != 0,
		})
	}
	return out, nil
}

func (db *DB) InsertSignup(ctx context.Context, row SignupRecord) error {
	return db.q.InsertSignup(ctx, InsertSignupParams{
		Platform:            row.Platform,
		Channel:             row.Channel,
		UserID:              row.UserID,
		Username:            row.Username,
		DisplayName:         row.DisplayName,
		TwitchUrl:           row.TwitchURL,
		SignedUpAtS:         row.SignedUpAtS,
		SignedUpFromViewers: int64(row.SignedUpFromViewers),
		FirstMessage:        boolInt(row.FirstMessage),
	})
}

func (db *DB) ReplaceSignups(ctx context.Context, rows []SignupRecord) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllSignups(ctx); err != nil {
		return err
	}
	for _, row := range rows {
		if err := q.InsertSignup(ctx, InsertSignupParams{
			Platform:            row.Platform,
			Channel:             row.Channel,
			UserID:              row.UserID,
			Username:            row.Username,
			DisplayName:         row.DisplayName,
			TwitchUrl:           row.TwitchURL,
			SignedUpAtS:         row.SignedUpAtS,
			SignedUpFromViewers: int64(row.SignedUpFromViewers),
			FirstMessage:        boolInt(row.FirstMessage),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TM knowledge.
type TMKnowledgeRecord struct {
	Position    int
	Content     string
	AddedBy     string
	AddedAtDate string
}

func (db *DB) LoadTMKnowledge(ctx context.Context, platform, channel string) ([]TMKnowledgeRecord, error) {
	rows, err := db.q.ListTMKnowledge(ctx, ListTMKnowledgeParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, err
	}
	out := make([]TMKnowledgeRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, TMKnowledgeRecord{
			Position:    int(row.Position),
			Content:     row.Content,
			AddedBy:     row.AddedBy,
			AddedAtDate: unixToLocalDay(row.AddedAtS),
		})
	}
	return out, nil
}

func (db *DB) ReplaceTMKnowledge(ctx context.Context, platform, channel string, rows []TMKnowledgeRecord) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllTMKnowledge(ctx); err != nil {
		return err
	}
	for i, row := range rows {
		if err := q.InsertTMKnowledge(ctx, InsertTMKnowledgeParams{
			Platform: platform, Channel: channel, Position: int64(i),
			Content: row.Content, AddedBy: row.AddedBy, AddedAtS: dateTextToUnixLocal(row.AddedAtDate),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Votes.
type VoteBallotRecord struct {
	Voter       string
	TimestampNs int64
	Ranking     []string
}

func (db *DB) AddVoteBallot(ctx context.Context, platform, channel, voter string, ranking []string, timestampNs int64) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	id, err := q.InsertVoteBallot(ctx, InsertVoteBallotParams{
		Platform: platform, Channel: channel, Voter: voter, TimestampNs: timestampNs,
	})
	if err != nil {
		return err
	}
	for i, name := range ranking {
		if err := q.InsertVoteBallotEntry(ctx, InsertVoteBallotEntryParams{
			BallotID: id, Position: int64(i), Name: name,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListVoteBallots(ctx context.Context) ([]VoteBallotRecord, error) {
	ballots, err := db.q.ListVoteBallots(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := db.q.ListVoteBallotEntries(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*VoteBallotRecord, len(ballots))
	out := make([]VoteBallotRecord, 0, len(ballots))
	for _, row := range ballots {
		rec := VoteBallotRecord{Voter: row.Voter, TimestampNs: row.TimestampNs}
		out = append(out, rec)
		byID[row.ID] = &out[len(out)-1]
	}
	for _, entry := range entries {
		if rec := byID[entry.BallotID]; rec != nil {
			rec.Ranking = append(rec.Ranking, entry.Name)
		}
	}
	return out, nil
}

func (db *DB) ReplaceVoteBallots(ctx context.Context, platform, channel string, ballots []VoteBallotRecord) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllVoteBallots(ctx); err != nil {
		return err
	}
	for _, ballot := range ballots {
		id, err := q.InsertVoteBallot(ctx, InsertVoteBallotParams{
			Platform: platform, Channel: channel, Voter: ballot.Voter, TimestampNs: ballot.TimestampNs,
		})
		if err != nil {
			return err
		}
		for i, name := range ballot.Ranking {
			if err := q.InsertVoteBallotEntry(ctx, InsertVoteBallotEntryParams{
				BallotID: id, Position: int64(i), Name: name,
			}); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Random maps.
func (db *DB) LoadAllRandomMaps(ctx context.Context) (map[string][]string, error) {
	rows, err := db.q.ListAllRandomMaps(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string)
	for _, row := range rows {
		out[row.Channel] = append(out[row.Channel], row.Entry)
	}
	return out, nil
}

func (db *DB) ReplaceChannelRandomMaps(ctx context.Context, platform, channel string, entries []string) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteChannelRandomMaps(ctx, DeleteChannelRandomMapsParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	for i, entry := range entries {
		if err := q.InsertRandomMap(ctx, InsertRandomMapParams{
			Platform: platform, Channel: channel, Position: int64(i), Entry: entry,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Markov.
func (db *DB) LoadMarkovNgrams(ctx context.Context, platform, channel string) ([]byte, bool, error) {
	data, err := db.q.GetMarkovNgrams(ctx, GetMarkovNgramsParams{Platform: platform, Channel: channel})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

func (db *DB) SaveMarkovNgrams(ctx context.Context, platform, channel string, data []byte, updatedAtS int64) error {
	return db.q.UpsertMarkovNgrams(ctx, UpsertMarkovNgramsParams{
		Platform: platform, Channel: channel, Ngrams: data, UpdatedAtS: updatedAtS,
	})
}

// Place canvas.
func (db *DB) LoadPlaceSalt(ctx context.Context) ([]byte, bool, error) {
	data, err := db.q.GetMeta(ctx, "place_ip_salt")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

func (db *DB) SavePlaceSalt(ctx context.Context, salt []byte) error {
	return db.q.UpsertMeta(ctx, UpsertMetaParams{Key: "place_ip_salt", Value: salt})
}

func (db *DB) LoadPlaceUsers(ctx context.Context) (map[string]string, error) {
	rows, err := db.q.ListPlaceUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.UserID] = row.Name
	}
	return out, nil
}

func (db *DB) ReplacePlaceUsers(ctx context.Context, users map[string]string) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllPlaceUsers(ctx); err != nil {
		return err
	}
	for _, userID := range sortedMapKeys(users) {
		name := users[userID]
		if name == "" {
			continue
		}
		if err := q.InsertPlaceUser(ctx, InsertPlaceUserParams{UserID: userID, Name: name}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) SetPlaceUserName(ctx context.Context, userID, name string) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeletePlaceUser(ctx, userID); err != nil {
		return err
	}
	if name != "" {
		if err := q.InsertPlaceUser(ctx, InsertPlaceUserParams{UserID: userID, Name: name}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListPlaceEvents(ctx context.Context) ([]PlaceEvent, error) {
	return db.q.ListPlaceEvents(ctx)
}

func (db *DB) InsertPlaceEvent(ctx context.Context, event PlaceEvent) error {
	return db.q.InsertPlaceEvent(ctx, InsertPlaceEventParams{
		Revision:    event.Revision,
		Platform:    event.Platform,
		Channel:     event.Channel,
		UserID:      event.UserID,
		Name:        event.Name,
		IpHash:      event.IpHash,
		X:           event.X,
		Y:           event.Y,
		Color:       event.Color,
		TimestampNs: event.TimestampNs,
	})
}

func (db *DB) InsertPlaceEventsBatch(ctx context.Context, events []PlaceEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	for _, event := range events {
		if err := q.InsertPlaceEvent(ctx, InsertPlaceEventParams{
			Revision:    event.Revision,
			Platform:    event.Platform,
			Channel:     event.Channel,
			UserID:      event.UserID,
			Name:        event.Name,
			IpHash:      event.IpHash,
			X:           event.X,
			Y:           event.Y,
			Color:       event.Color,
			TimestampNs: event.TimestampNs,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ReplacePlaceData(ctx context.Context, events []PlaceEvent, users map[string]string, salt []byte) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllPlaceEvents(ctx); err != nil {
		return err
	}
	if err := q.DeleteAllPlaceUsers(ctx); err != nil {
		return err
	}
	for _, event := range events {
		if err := q.InsertPlaceEvent(ctx, InsertPlaceEventParams{
			Revision:    event.Revision,
			Platform:    event.Platform,
			Channel:     event.Channel,
			UserID:      event.UserID,
			Name:        event.Name,
			IpHash:      event.IpHash,
			X:           event.X,
			Y:           event.Y,
			Color:       event.Color,
			TimestampNs: event.TimestampNs,
		}); err != nil {
			return err
		}
	}
	for _, userID := range sortedMapKeys(users) {
		name := users[userID]
		if name == "" {
			continue
		}
		if err := q.InsertPlaceUser(ctx, InsertPlaceUserParams{UserID: userID, Name: name}); err != nil {
			return err
		}
	}
	if len(salt) > 0 {
		if err := q.UpsertMeta(ctx, UpsertMetaParams{Key: "place_ip_salt", Value: salt}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) PlaceEventStats(ctx context.Context) (int64, int64, error) {
	row, err := db.q.PlaceEventStats(ctx)
	if err != nil {
		return 0, 0, err
	}
	return row.Count, row.MaxRevision, nil
}
