-- name: EnsureBertChannel :exec
INSERT OR IGNORE INTO bert_channels (platform, channel)
VALUES (sqlc.arg(platform), sqlc.arg(channel));

-- name: BertChannelExists :one
SELECT COUNT(*) AS count
FROM bert_channels
WHERE bert_channels.platform = sqlc.arg(platform) AND bert_channels.channel = sqlc.arg(channel);

-- name: ListBertChannels :many
SELECT platform, channel
FROM bert_channels
ORDER BY platform, channel;

-- name: ListBertCatalog :many
SELECT name
FROM bert_catalog
WHERE bert_catalog.platform = sqlc.arg(platform) AND bert_catalog.channel = sqlc.arg(channel)
ORDER BY position;

-- name: InsertBertCatalog :exec
INSERT INTO bert_catalog (platform, channel, position, name)
VALUES (
    sqlc.arg(platform),
    sqlc.arg(channel),
    sqlc.arg(position),
    sqlc.arg(name)
);

-- name: DeleteBertCatalog :exec
DELETE FROM bert_catalog
WHERE bert_catalog.platform = sqlc.arg(platform) AND bert_catalog.channel = sqlc.arg(channel);

-- name: GetBertCatalogNextPosition :one
SELECT COALESCE(MAX(position), -1) + 1 AS next_position
FROM bert_catalog
WHERE bert_catalog.platform = sqlc.arg(platform) AND bert_catalog.channel = sqlc.arg(channel);

-- name: DeleteBertCatalogName :execrows
DELETE FROM bert_catalog
WHERE bert_catalog.platform = sqlc.arg(platform)
  AND bert_catalog.channel = sqlc.arg(channel)
  AND bert_catalog.name = sqlc.arg(name);

-- name: InsertBertActivation :exec
INSERT INTO bert_activations (
    platform, channel, username, bert, timestamp_ns, is_zaza, is_zaza_l, double_zaza
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username), sqlc.arg(bert),
    sqlc.arg(timestamp_ns), sqlc.arg(is_zaza), sqlc.arg(is_zaza_l), sqlc.arg(double_zaza)
);

-- name: DeleteBertActivations :exec
DELETE FROM bert_activations
WHERE bert_activations.platform = sqlc.arg(platform) AND bert_activations.channel = sqlc.arg(channel);

-- name: InsertGoldenzazabertEvent :exec
INSERT INTO goldenzazabert_events (platform, channel, username, timestamp_ns)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username), sqlc.arg(timestamp_ns));

-- name: DeleteGoldenzazabertEvents :exec
DELETE FROM goldenzazabert_events
WHERE goldenzazabert_events.platform = sqlc.arg(platform) AND goldenzazabert_events.channel = sqlc.arg(channel);

-- name: ListBertGoldenzazabertEvents :many
SELECT username, timestamp_ns
FROM goldenzazabert_events
WHERE goldenzazabert_events.platform = sqlc.arg(platform) AND goldenzazabert_events.channel = sqlc.arg(channel)
ORDER BY id;

-- name: ListBertActivationLog :many
SELECT username, bert, timestamp_ns, is_zaza, is_zaza_l, double_zaza
FROM bert_activations
WHERE bert_activations.platform = sqlc.arg(platform) AND bert_activations.channel = sqlc.arg(channel)
ORDER BY id;

-- name: ListBertUserTotals :many
SELECT
    username,
    CAST(SUM(activations) AS INTEGER) AS total_activations,
    CAST(SUM(zazas) AS INTEGER) AS total_zazas,
    CAST(SUM(zaza_ls) AS INTEGER) AS total_zaza_ls,
    CAST(SUM(double_zazas) AS INTEGER) AS total_double_zazas
FROM (
    SELECT
        bert_activations.username AS username,
        COUNT(*) AS activations,
        COALESCE(SUM(bert_activations.is_zaza), 0) AS zazas,
        COALESCE(SUM(bert_activations.is_zaza_l), 0) AS zaza_ls,
        COALESCE(SUM(bert_activations.double_zaza), 0) AS double_zazas
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY bert_activations.username
    UNION ALL
    SELECT
        bert_baseline_user_berts.username AS username,
        bert_baseline_user_berts.count AS activations,
        bert_baseline_user_berts.zaza_count AS zazas,
        bert_baseline_user_berts.zaza_l_count AS zaza_ls,
        bert_baseline_user_berts.double_zaza_count AS double_zazas
    FROM bert_baseline_user_berts
    WHERE bert_baseline_user_berts.platform = sqlc.arg(platform)
      AND bert_baseline_user_berts.channel = sqlc.arg(channel)
    UNION ALL
    SELECT
        bert_baseline_user_totals.username AS username,
        bert_baseline_user_totals.activations AS activations,
        bert_baseline_user_totals.zazas AS zazas,
        bert_baseline_user_totals.zaza_ls AS zaza_ls,
        bert_baseline_user_totals.double_zazas AS double_zazas
    FROM bert_baseline_user_totals
    WHERE bert_baseline_user_totals.platform = sqlc.arg(platform)
      AND bert_baseline_user_totals.channel = sqlc.arg(channel)
)
GROUP BY username
ORDER BY username;

-- name: ListBertUserRecords :many
SELECT
    username,
    bert,
    CAST(SUM(record_count) AS INTEGER) AS count,
    CAST(SUM(zaza_count) AS INTEGER) AS zaza_count,
    CAST(SUM(zaza_l_count) AS INTEGER) AS zaza_l_count,
    CAST(SUM(double_zaza_count) AS INTEGER) AS double_zaza_count,
    CASE
        WHEN MAX(is_baseline) = 1 THEN MAX(CASE WHEN is_baseline = 1 THEN first_seen_ns END)
        ELSE MIN(CASE WHEN is_baseline = 0 THEN first_seen_ns END)
    END AS first_seen_ns,
    CASE
        WHEN MAX(is_baseline) = 1 THEN MAX(CASE WHEN is_baseline = 1 THEN last_seen_ns END)
        ELSE MAX(CASE WHEN is_baseline = 0 THEN last_seen_ns END)
    END AS last_seen_ns
FROM (
    SELECT
        bert_activations.username AS username,
        bert_activations.bert AS bert,
        COUNT(*) AS record_count,
        COALESCE(SUM(bert_activations.is_zaza), 0) AS zaza_count,
        COALESCE(SUM(bert_activations.is_zaza_l), 0) AS zaza_l_count,
        COALESCE(SUM(bert_activations.double_zaza), 0) AS double_zaza_count,
        MIN(bert_activations.timestamp_ns) AS first_seen_ns,
        MAX(bert_activations.timestamp_ns) AS last_seen_ns,
        0 AS is_baseline
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY bert_activations.username, bert_activations.bert
    UNION ALL
    SELECT
        bert_baseline_user_berts.username AS username,
        bert_baseline_user_berts.bert AS bert,
        bert_baseline_user_berts.count AS record_count,
        bert_baseline_user_berts.zaza_count AS zaza_count,
        bert_baseline_user_berts.zaza_l_count AS zaza_l_count,
        bert_baseline_user_berts.double_zaza_count AS double_zaza_count,
        bert_baseline_user_berts.first_seen_ns AS first_seen_ns,
        bert_baseline_user_berts.last_seen_ns AS last_seen_ns,
        1 AS is_baseline
    FROM bert_baseline_user_berts
    WHERE bert_baseline_user_berts.platform = sqlc.arg(platform)
      AND bert_baseline_user_berts.channel = sqlc.arg(channel)
)
GROUP BY username, bert
ORDER BY username, bert;

-- name: GetBertBaselineUserBert :one
SELECT count, first_seen_ns, last_seen_ns
FROM bert_baseline_user_berts
WHERE bert_baseline_user_berts.platform = sqlc.arg(platform)
  AND bert_baseline_user_berts.channel = sqlc.arg(channel)
  AND bert_baseline_user_berts.username = sqlc.arg(username)
  AND bert_baseline_user_berts.bert = sqlc.arg(bert);

-- name: CountBertActivationsForUserBert :one
SELECT COUNT(*) AS count
FROM bert_activations
WHERE bert_activations.platform = sqlc.arg(platform)
  AND bert_activations.channel = sqlc.arg(channel)
  AND bert_activations.username = sqlc.arg(username)
  AND bert_activations.bert = sqlc.arg(bert);

-- name: UpdateBertBaselineUserBertTimestamps :exec
UPDATE bert_baseline_user_berts
SET first_seen_ns = sqlc.narg(first_seen_ns),
    last_seen_ns = sqlc.narg(last_seen_ns)
WHERE bert_baseline_user_berts.platform = sqlc.arg(platform)
  AND bert_baseline_user_berts.channel = sqlc.arg(channel)
  AND bert_baseline_user_berts.username = sqlc.arg(username)
  AND bert_baseline_user_berts.bert = sqlc.arg(bert);

-- name: ListBertChannelHours :many
SELECT CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT pizza_local_hour_ns(bert_activations.timestamp_ns) AS key, COUNT(*) AS count
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY key
    UNION ALL
    SELECT pizza_local_hour_s(bert_baseline_channel_hours.hour_start_s) AS key,
           bert_baseline_channel_hours.count AS count
    FROM bert_baseline_channel_hours
    WHERE bert_baseline_channel_hours.platform = sqlc.arg(platform)
      AND bert_baseline_channel_hours.channel = sqlc.arg(channel)
)
GROUP BY key
ORDER BY key;

-- name: ListBertChannelDays :many
SELECT CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT pizza_local_day_ns(bert_activations.timestamp_ns) AS key, COUNT(*) AS count
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY key
    UNION ALL
    SELECT pizza_local_day_s(bert_baseline_channel_days.day_start_s) AS key,
           bert_baseline_channel_days.count AS count
    FROM bert_baseline_channel_days
    WHERE bert_baseline_channel_days.platform = sqlc.arg(platform)
      AND bert_baseline_channel_days.channel = sqlc.arg(channel)
    UNION ALL
    SELECT pizza_local_day_s(bert_baseline_channel_hours.hour_start_s) AS key,
           bert_baseline_channel_hours.count AS count
    FROM bert_baseline_channel_hours
    WHERE bert_baseline_channel_hours.platform = sqlc.arg(platform)
      AND bert_baseline_channel_hours.channel = sqlc.arg(channel)
)
GROUP BY key
ORDER BY key;

-- name: ListBertUserHours :many
SELECT username, CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT
        bert_activations.username AS username,
        pizza_local_hour_ns(bert_activations.timestamp_ns) AS key,
        COUNT(*) AS count
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY bert_activations.username, key
    UNION ALL
    SELECT
        bert_baseline_user_hours.username AS username,
        pizza_local_hour_s(bert_baseline_user_hours.hour_start_s) AS key,
        bert_baseline_user_hours.count AS count
    FROM bert_baseline_user_hours
    WHERE bert_baseline_user_hours.platform = sqlc.arg(platform)
      AND bert_baseline_user_hours.channel = sqlc.arg(channel)
)
GROUP BY username, key
ORDER BY username, key;

-- name: ListBertUserDays :many
SELECT username, CAST(key AS TEXT) AS key, CAST(SUM(count) AS INTEGER) AS count
FROM (
    SELECT
        bert_activations.username AS username,
        pizza_local_day_ns(bert_activations.timestamp_ns) AS key,
        COUNT(*) AS count
    FROM bert_activations
    WHERE bert_activations.platform = sqlc.arg(platform)
      AND bert_activations.channel = sqlc.arg(channel)
    GROUP BY bert_activations.username, key
    UNION ALL
    SELECT
        bert_baseline_user_days.username AS username,
        pizza_local_day_s(bert_baseline_user_days.day_start_s) AS key,
        bert_baseline_user_days.count AS count
    FROM bert_baseline_user_days
    WHERE bert_baseline_user_days.platform = sqlc.arg(platform)
      AND bert_baseline_user_days.channel = sqlc.arg(channel)
    UNION ALL
    SELECT
        bert_baseline_user_hours.username AS username,
        pizza_local_day_s(bert_baseline_user_hours.hour_start_s) AS key,
        bert_baseline_user_hours.count AS count
    FROM bert_baseline_user_hours
    WHERE bert_baseline_user_hours.platform = sqlc.arg(platform)
      AND bert_baseline_user_hours.channel = sqlc.arg(channel)
)
GROUP BY username, key
ORDER BY username, key;

-- name: ListBertChannelTotals :many
SELECT platform, channel, CAST(SUM(total) AS INTEGER) AS total
FROM (
    SELECT bert_activations.platform AS platform, bert_activations.channel AS channel, COUNT(*) AS total
    FROM bert_activations
    GROUP BY bert_activations.platform, bert_activations.channel
    UNION ALL
    SELECT bert_baseline_user_berts.platform AS platform,
           bert_baseline_user_berts.channel AS channel,
           SUM(bert_baseline_user_berts.count) AS total
    FROM bert_baseline_user_berts
    GROUP BY bert_baseline_user_berts.platform, bert_baseline_user_berts.channel
    UNION ALL
    SELECT bert_baseline_user_totals.platform AS platform,
           bert_baseline_user_totals.channel AS channel,
           SUM(bert_baseline_user_totals.activations) AS total
    FROM bert_baseline_user_totals
    GROUP BY bert_baseline_user_totals.platform, bert_baseline_user_totals.channel
)
GROUP BY platform, channel;

-- Baseline writes.
-- name: InsertBertBaselineUserBert :exec
INSERT INTO bert_baseline_user_berts (
    platform, channel, username, bert, count,
    zaza_count, zaza_l_count, double_zaza_count,
    first_seen_ns, last_seen_ns
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username), sqlc.arg(bert),
    sqlc.arg(count), sqlc.arg(zaza_count), sqlc.arg(zaza_l_count),
    sqlc.arg(double_zaza_count), sqlc.narg(first_seen_ns), sqlc.narg(last_seen_ns)
);

-- name: InsertBertBaselineUserTotal :exec
INSERT INTO bert_baseline_user_totals (
    platform, channel, username, activations, zazas, zaza_ls, double_zazas
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username),
    sqlc.arg(activations), sqlc.arg(zazas), sqlc.arg(zaza_ls),
    sqlc.arg(double_zazas)
);

-- name: InsertBertBaselineChannelHour :exec
INSERT INTO bert_baseline_channel_hours (platform, channel, hour_start_s, count)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(hour_start_s), sqlc.arg(count));

-- name: InsertBertBaselineUserHour :exec
INSERT INTO bert_baseline_user_hours (platform, channel, username, hour_start_s, count)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username),
    sqlc.arg(hour_start_s), sqlc.arg(count)
);

-- name: InsertBertBaselineChannelDay :exec
INSERT INTO bert_baseline_channel_days (platform, channel, day_start_s, count)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(day_start_s), sqlc.arg(count));

-- name: InsertBertBaselineUserDay :exec
INSERT INTO bert_baseline_user_days (platform, channel, username, day_start_s, count)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username),
    sqlc.arg(day_start_s), sqlc.arg(count)
);

-- name: DeleteBertBaselines :exec
DELETE FROM bert_baseline_user_berts
WHERE bert_baseline_user_berts.platform = sqlc.arg(platform)
  AND bert_baseline_user_berts.channel = sqlc.arg(channel);

-- name: DeleteBertBaselineUserTotals :exec
DELETE FROM bert_baseline_user_totals
WHERE bert_baseline_user_totals.platform = sqlc.arg(platform)
  AND bert_baseline_user_totals.channel = sqlc.arg(channel);

-- name: DeleteBertBaselineChannelHours :exec
DELETE FROM bert_baseline_channel_hours
WHERE bert_baseline_channel_hours.platform = sqlc.arg(platform)
  AND bert_baseline_channel_hours.channel = sqlc.arg(channel);

-- name: DeleteBertBaselineUserHours :exec
DELETE FROM bert_baseline_user_hours
WHERE bert_baseline_user_hours.platform = sqlc.arg(platform)
  AND bert_baseline_user_hours.channel = sqlc.arg(channel);

-- name: DeleteBertBaselineChannelDays :exec
DELETE FROM bert_baseline_channel_days
WHERE bert_baseline_channel_days.platform = sqlc.arg(platform)
  AND bert_baseline_channel_days.channel = sqlc.arg(channel);

-- name: DeleteBertBaselineUserDays :exec
DELETE FROM bert_baseline_user_days
WHERE bert_baseline_user_days.platform = sqlc.arg(platform)
  AND bert_baseline_user_days.channel = sqlc.arg(channel);
