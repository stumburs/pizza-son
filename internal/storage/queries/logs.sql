-- name: InsertChatLog :exec
INSERT INTO chat_logs (
    platform, channel, username, message, timestamp_ms,
    first_msg, subscriber, vip, mod, broadcaster
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(username), sqlc.arg(message),
    sqlc.arg(timestamp_ms), sqlc.arg(first_msg), sqlc.arg(subscriber),
    sqlc.arg(vip), sqlc.arg(mod), sqlc.arg(broadcaster)
);

-- name: ListChatLogs :many
SELECT platform, channel, username, message, timestamp_ms,
       first_msg, subscriber, vip, mod, broadcaster
FROM chat_logs
WHERE chat_logs.platform = sqlc.arg(platform) AND chat_logs.channel = sqlc.arg(channel)
ORDER BY id;

-- name: ChatLogStats :many
SELECT
    platform,
    channel,
    COUNT(*) AS count,
    CAST(COALESCE(SUM(timestamp_ms), 0) AS INTEGER) AS sum_timestamp_ms,
    CAST(COALESCE(SUM(length(message)), 0) AS INTEGER) AS sum_message_length
FROM chat_logs
GROUP BY platform, channel
ORDER BY platform, channel;
