package storage

import "context"

type StreamActiveState struct {
	Platform    string
	Channel     string
	StartedAtNs int64
	LastSeenNs  int64
}

type StreamRecordState struct {
	Platform    string
	Channel     string
	StartedAtNs int64
	EndedAtNs   int64
	Seconds     int64
}

type StreamBaselineState struct {
	Platform string
	Channel  string
	Seconds  int64
}

type StreamTotal struct {
	Platform string
	Channel  string
	Seconds  int64
}

func (db *DB) LoadStreamActive(ctx context.Context) ([]StreamActiveState, error) {
	rows, err := db.q.ListStreamActive(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StreamActiveState, 0, len(rows))
	for _, row := range rows {
		out = append(out, StreamActiveState{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, LastSeenNs: row.LastSeenNs,
		})
	}
	return out, nil
}

func (db *DB) SaveStreamTrack(ctx context.Context, active []StreamActiveState, finished []StreamRecordState) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteStreamActive(ctx); err != nil {
		return err
	}
	for _, row := range active {
		if err := q.InsertStreamActive(ctx, InsertStreamActiveParams{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, LastSeenNs: row.LastSeenNs,
		}); err != nil {
			return err
		}
	}
	for _, row := range finished {
		if err := q.InsertStreamRecord(ctx, InsertStreamRecordParams{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, EndedAtNs: row.EndedAtNs, Seconds: row.Seconds,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListStreams(ctx context.Context) ([]StreamRecordState, error) {
	rows, err := db.q.ListStreams(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StreamRecordState, 0, len(rows))
	for _, row := range rows {
		out = append(out, StreamRecordState{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, EndedAtNs: row.EndedAtNs, Seconds: row.Seconds,
		})
	}
	return out, nil
}

func (db *DB) ListStreamCompletedTotals(ctx context.Context) ([]StreamTotal, error) {
	rows, err := db.q.ListStreamCompletedTotals(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StreamTotal, 0, len(rows))
	for _, row := range rows {
		out = append(out, StreamTotal{Platform: row.Platform, Channel: row.Channel, Seconds: row.Seconds})
	}
	return out, nil
}

func (db *DB) ReplaceStreamData(ctx context.Context, active []StreamActiveState, history []StreamRecordState, baselines []StreamBaselineState) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteStreamActive(ctx); err != nil {
		return err
	}
	if err := q.DeleteAllStreamRecords(ctx); err != nil {
		return err
	}
	if err := q.DeleteAllStreamBaselines(ctx); err != nil {
		return err
	}
	for _, row := range active {
		if err := q.InsertStreamActive(ctx, InsertStreamActiveParams{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, LastSeenNs: row.LastSeenNs,
		}); err != nil {
			return err
		}
	}
	for _, row := range history {
		if err := q.InsertStreamRecord(ctx, InsertStreamRecordParams{
			Platform: row.Platform, Channel: row.Channel,
			StartedAtNs: row.StartedAtNs, EndedAtNs: row.EndedAtNs, Seconds: row.Seconds,
		}); err != nil {
			return err
		}
	}
	for _, row := range baselines {
		if err := q.InsertStreamBaseline(ctx, InsertStreamBaselineParams{
			Platform: row.Platform, Channel: row.Channel, Seconds: row.Seconds,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
