-- name: InsertImportRun :one
INSERT INTO import_runs (
    data_dir, started_at_s, completed_at_s, tool_version, summary_json
) VALUES (
    sqlc.arg(data_dir), sqlc.arg(started_at_s), sqlc.arg(completed_at_s),
    sqlc.arg(tool_version), sqlc.arg(summary_json)
)
RETURNING id;

-- name: InsertImportRunFile :exec
INSERT INTO import_run_files (
    run_id, path, kind, records_read, records_inserted, records_skipped, status, message
) VALUES (
    sqlc.arg(run_id), sqlc.arg(path), sqlc.arg(kind),
    sqlc.arg(records_read), sqlc.arg(records_inserted), sqlc.arg(records_skipped),
    sqlc.arg(status), sqlc.arg(message)
);

-- name: CountCompletedImportRuns :one
SELECT COUNT(*) AS count
FROM import_runs
WHERE completed_at_s IS NOT NULL;
