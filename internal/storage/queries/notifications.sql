-- name: ListNotifications :many
SELECT
    platform, channel, webhook, message_id, message,
    started_at_ns, last_live_at_ns,
    info_game_name, info_stream_title, info_channel_name,
    info_viewer_count, info_channel_tags_json, info_thumbnail_url,
    info_started_at_ns
FROM notifications
ORDER BY id;

-- name: DeleteAllNotifications :exec
DELETE FROM notifications;

-- name: InsertNotification :exec
INSERT INTO notifications (
    platform, channel, webhook, message_id, message,
    started_at_ns, last_live_at_ns,
    info_game_name, info_stream_title, info_channel_name,
    info_viewer_count, info_channel_tags_json, info_thumbnail_url,
    info_started_at_ns
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(webhook),
    sqlc.arg(message_id), sqlc.arg(message),
    sqlc.narg(started_at_ns), sqlc.narg(last_live_at_ns),
    sqlc.arg(info_game_name), sqlc.arg(info_stream_title),
    sqlc.arg(info_channel_name), sqlc.arg(info_viewer_count),
    sqlc.arg(info_channel_tags_json), sqlc.arg(info_thumbnail_url),
    sqlc.narg(info_started_at_ns)
);
