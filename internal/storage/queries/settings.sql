-- name: ListChannelSettings :many
SELECT platform, channel, has_toggle_snapshot
FROM channel_settings
ORDER BY platform, channel;

-- name: ListAllChannelSettingSwitches :many
SELECT platform, channel, kind, name
FROM channel_setting_switches
ORDER BY platform, channel, kind, name;

-- name: ListAllChannelSettingSnapshotSwitches :many
SELECT platform, channel, kind, name
FROM channel_setting_snapshot_switches
ORDER BY platform, channel, kind, name;

-- name: UpsertChannelSettings :exec
INSERT INTO channel_settings (platform, channel, has_toggle_snapshot)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(has_toggle_snapshot))
ON CONFLICT(platform, channel) DO UPDATE SET
    has_toggle_snapshot = excluded.has_toggle_snapshot;

-- name: DeleteChannelSettingSwitches :exec
DELETE FROM channel_setting_switches
WHERE channel_setting_switches.platform = sqlc.arg(platform)
  AND channel_setting_switches.channel = sqlc.arg(channel);

-- name: InsertChannelSettingSwitch :exec
INSERT INTO channel_setting_switches (platform, channel, kind, name)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind), sqlc.arg(name));

-- name: DeleteChannelSettingSnapshotSwitches :exec
DELETE FROM channel_setting_snapshot_switches
WHERE channel_setting_snapshot_switches.platform = sqlc.arg(platform)
  AND channel_setting_snapshot_switches.channel = sqlc.arg(channel);

-- name: InsertChannelSettingSnapshotSwitch :exec
INSERT INTO channel_setting_snapshot_switches (platform, channel, kind, name)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(kind), sqlc.arg(name));
