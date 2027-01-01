-- name: ListStreamActive :many
SELECT platform, channel, started_at_ns, last_seen_ns
FROM stream_active
ORDER BY platform, channel;

-- name: DeleteStreamActive :exec
DELETE FROM stream_active;

-- name: InsertStreamActive :exec
INSERT INTO stream_active (platform, channel, started_at_ns, last_seen_ns)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel),
    sqlc.arg(started_at_ns), sqlc.arg(last_seen_ns)
);

-- name: InsertStreamRecord :exec
INSERT INTO streams (platform, channel, started_at_ns, ended_at_ns, seconds)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel),
    sqlc.arg(started_at_ns), sqlc.arg(ended_at_ns), sqlc.arg(seconds)
);

-- name: ListStreams :many
SELECT platform, channel, started_at_ns, ended_at_ns, seconds
FROM streams
ORDER BY id;

-- name: ListStreamCompletedTotals :many
SELECT platform, channel, CAST(SUM(seconds) AS INTEGER) AS seconds
FROM (
    SELECT streams.platform AS platform, streams.channel AS channel, streams.seconds AS seconds
    FROM streams
    UNION ALL
    SELECT stream_baselines.platform AS platform,
           stream_baselines.channel AS channel,
           stream_baselines.seconds AS seconds
    FROM stream_baselines
)
GROUP BY platform, channel
ORDER BY platform, channel;

-- name: InsertStreamBaseline :exec
INSERT INTO stream_baselines (platform, channel, seconds)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(seconds));

-- name: DeleteAllStreamRecords :exec
DELETE FROM streams;

-- name: DeleteAllStreamBaselines :exec
DELETE FROM stream_baselines;
