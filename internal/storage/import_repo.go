package storage

import (
	"context"

	"database/sql"
)

type ImportFileRecord struct {
	Path            string
	Kind            string
	RecordsRead     int
	RecordsInserted int
	RecordsSkipped  int
	Status          string
	Message         string
}

func (db *DB) RecordCompletedImportRun(ctx context.Context, dataDir string, startedAtS, completedAtS int64, toolVersion, summaryJSON string, files []ImportFileRecord) (int64, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)

	id, err := q.InsertImportRun(ctx, InsertImportRunParams{
		DataDir:      dataDir,
		StartedAtS:   startedAtS,
		CompletedAtS: sql.NullInt64{Int64: completedAtS, Valid: true},
		ToolVersion:  toolVersion,
		SummaryJson:  summaryJSON,
	})
	if err != nil {
		return 0, err
	}
	for _, f := range files {
		if err := q.InsertImportRunFile(ctx, InsertImportRunFileParams{
			RunID:           id,
			Path:            f.Path,
			Kind:            f.Kind,
			RecordsRead:     int64(f.RecordsRead),
			RecordsInserted: int64(f.RecordsInserted),
			RecordsSkipped:  int64(f.RecordsSkipped),
			Status:          f.Status,
			Message:         f.Message,
		}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (db *DB) HasCompletedImport(ctx context.Context) (bool, error) {
	n, err := db.q.CountCompletedImportRuns(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (db *DB) Checkpoint(ctx context.Context) error {
	_, err := db.sql.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
