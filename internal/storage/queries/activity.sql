-- name: InsertActivityEvent :exec
INSERT INTO activity_events (
    platform, channel, kind, timestamp_ns, user_id, username, target, is_command
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind), sqlc.arg(timestamp_ns),
    sqlc.arg(user_id), sqlc.arg(username), sqlc.arg(target), sqlc.arg(is_command)
);

-- name: ListActivityEvents :many
SELECT platform, channel, kind, timestamp_ns, user_id, username, target, is_command
FROM activity_events
ORDER BY id;

-- name: ListActivityChannels :many
SELECT
    CAST(MIN(platform) AS TEXT) AS platform,
    channel
FROM (
    SELECT activity_events.platform AS platform, lower(activity_events.channel) AS channel
    FROM activity_events
    UNION ALL
    SELECT activity_baseline_channel_totals.platform AS platform,
           lower(activity_baseline_channel_totals.channel) AS channel
    FROM activity_baseline_channel_totals
)
GROUP BY channel
ORDER BY channel;

-- name: GetActivityChannelPlatform :one
SELECT CAST(platform AS TEXT) AS platform
FROM (
    SELECT activity_baseline_channel_totals.platform AS platform, 0 AS ord
    FROM activity_baseline_channel_totals
    WHERE lower(activity_baseline_channel_totals.channel) = sqlc.arg(channel)
    UNION ALL
    SELECT activity_events.platform AS platform, 1 AS ord
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
)
ORDER BY ord
LIMIT 1;

-- name: ListActivityKindTotals :many
SELECT kind, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT activity_events.kind AS kind, COUNT(*) AS count
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
    GROUP BY activity_events.kind
    UNION ALL
    SELECT activity_baseline_channel_totals.kind AS kind,
           activity_baseline_channel_totals.activations AS count
    FROM activity_baseline_channel_totals
    WHERE lower(activity_baseline_channel_totals.channel) = sqlc.arg(channel)
)
GROUP BY kind
ORDER BY kind;

-- name: ListActivityHours :many
SELECT kind, CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT activity_events.kind AS kind,
           pizza_local_hour_ns(activity_events.timestamp_ns) AS key,
           COUNT(*) AS count
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
    GROUP BY activity_events.kind, key
    UNION ALL
    SELECT activity_baseline_channel_hours.kind AS kind,
           pizza_local_hour_s(activity_baseline_channel_hours.hour_start_s) AS key,
           activity_baseline_channel_hours.count AS count
    FROM activity_baseline_channel_hours
    WHERE lower(activity_baseline_channel_hours.channel) = sqlc.arg(channel)
)
GROUP BY kind, key
ORDER BY kind, key;

-- name: ListActivityDays :many
SELECT kind, CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT activity_events.kind AS kind,
           pizza_local_day_ns(activity_events.timestamp_ns) AS key,
           COUNT(*) AS count
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
    GROUP BY activity_events.kind, key
    UNION ALL
    SELECT activity_baseline_channel_days.kind AS kind,
           pizza_local_day_s(activity_baseline_channel_days.day_start_s) AS key,
           activity_baseline_channel_days.count AS count
    FROM activity_baseline_channel_days
    WHERE lower(activity_baseline_channel_days.channel) = sqlc.arg(channel)
    UNION ALL
    SELECT activity_baseline_channel_hours.kind AS kind,
           pizza_local_day_s(activity_baseline_channel_hours.hour_start_s) AS key,
           activity_baseline_channel_hours.count AS count
    FROM activity_baseline_channel_hours
    WHERE lower(activity_baseline_channel_hours.channel) = sqlc.arg(channel)
)
GROUP BY kind, key
ORDER BY kind, key;

-- name: ListActivityUsage :many
SELECT kind, target, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT activity_events.kind AS kind,
           lower(activity_events.target) AS target,
           COUNT(*) AS count
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
      AND activity_events.target <> ''
      AND activity_events.kind IN ('command', 'listener')
    GROUP BY activity_events.kind, lower(activity_events.target)
    UNION ALL
    SELECT activity_baseline_usage.kind AS kind,
           activity_baseline_usage.target AS target,
           activity_baseline_usage.count AS count
    FROM activity_baseline_usage
    WHERE lower(activity_baseline_usage.channel) = sqlc.arg(channel)
)
GROUP BY kind, target
ORDER BY kind, target;

-- name: ListActivityUsers :many
SELECT
    username,
    CAST(SUM(messages) AS INTEGER) AS messages,
    CAST(SUM(commands) AS INTEGER) AS commands,
    CAST(SUM(listener_activations) AS INTEGER) AS listener_activations,
    MIN(first_seen_ns) AS first_seen_ns,
    MAX(last_seen_ns) AS last_seen_ns
FROM (
    SELECT
        lower(activity_events.username) AS username,
        SUM(CASE WHEN activity_events.kind = 'message' THEN 1 ELSE 0 END) AS messages,
        SUM(CASE WHEN activity_events.kind = 'command' THEN 1 ELSE 0 END) AS commands,
        SUM(CASE WHEN activity_events.kind = 'listener' THEN 1 ELSE 0 END) AS listener_activations,
        MIN(activity_events.timestamp_ns) AS first_seen_ns,
        MAX(activity_events.timestamp_ns) AS last_seen_ns
    FROM activity_events
    WHERE lower(activity_events.channel) = sqlc.arg(channel)
      AND lower(activity_events.username) <> ''
    GROUP BY lower(activity_events.username)
    UNION ALL
    SELECT
        lower(activity_baseline_users.username) AS username,
        activity_baseline_users.messages AS messages,
        activity_baseline_users.commands AS commands,
        activity_baseline_users.listener_activations AS listener_activations,
        activity_baseline_users.first_seen_ns AS first_seen_ns,
        activity_baseline_users.last_seen_ns AS last_seen_ns
    FROM activity_baseline_users
    WHERE lower(activity_baseline_users.channel) = sqlc.arg(channel)
)
GROUP BY username
ORDER BY username;

-- Baseline writes.
-- name: InsertActivityBaselineChannelTotal :exec
INSERT INTO activity_baseline_channel_totals (platform, channel, kind, activations)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind), sqlc.arg(activations)
);

-- name: InsertActivityBaselineChannelHour :exec
INSERT INTO activity_baseline_channel_hours (platform, channel, kind, hour_start_s, count)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind),
    sqlc.arg(hour_start_s), sqlc.arg(count)
);

-- name: InsertActivityBaselineChannelDay :exec
INSERT INTO activity_baseline_channel_days (platform, channel, kind, day_start_s, count)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind),
    sqlc.arg(day_start_s), sqlc.arg(count)
);

-- name: InsertActivityBaselineUser :exec
INSERT INTO activity_baseline_users (
    platform, channel, username, messages, commands, listener_activations,
    first_seen_ns, last_seen_ns
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username),
    sqlc.arg(messages), sqlc.arg(commands), sqlc.arg(listener_activations),
    sqlc.narg(first_seen_ns), sqlc.narg(last_seen_ns)
);

-- name: InsertActivityBaselineUsage :exec
INSERT INTO activity_baseline_usage (platform, channel, kind, target, count)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind),
    sqlc.arg(target), sqlc.arg(count)
);

-- name: DeleteActivityBaselineChannelTotals :exec
DELETE FROM activity_baseline_channel_totals
WHERE lower(activity_baseline_channel_totals.channel) = sqlc.arg(channel)
  AND activity_baseline_channel_totals.platform = sqlc.arg(platform);

-- name: DeleteActivityBaselineChannelHours :exec
DELETE FROM activity_baseline_channel_hours
WHERE lower(activity_baseline_channel_hours.channel) = sqlc.arg(channel)
  AND activity_baseline_channel_hours.platform = sqlc.arg(platform);

-- name: DeleteActivityBaselineChannelDays :exec
DELETE FROM activity_baseline_channel_days
WHERE lower(activity_baseline_channel_days.channel) = sqlc.arg(channel)
  AND activity_baseline_channel_days.platform = sqlc.arg(platform);

-- name: DeleteActivityBaselineUsers :exec
DELETE FROM activity_baseline_users
WHERE lower(activity_baseline_users.channel) = sqlc.arg(channel)
  AND activity_baseline_users.platform = sqlc.arg(platform);

-- name: DeleteActivityBaselineUsage :exec
DELETE FROM activity_baseline_usage
WHERE lower(activity_baseline_usage.channel) = sqlc.arg(channel)
  AND activity_baseline_usage.platform = sqlc.arg(platform);
