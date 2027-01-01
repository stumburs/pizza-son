-- +goose Up
CREATE TABLE activity_baseline_channel_totals (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    activations INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind)
);

CREATE INDEX idx_activity_events_lower_channel_time
    ON activity_events(lower(channel), timestamp_ns);
CREATE INDEX idx_activity_events_lower_channel_kind_time
    ON activity_events(lower(channel), kind, timestamp_ns);
CREATE INDEX idx_activity_events_lower_username
    ON activity_events(lower(username));

-- +goose Down
DROP INDEX IF EXISTS idx_activity_events_lower_username;
DROP INDEX IF EXISTS idx_activity_events_lower_channel_kind_time;
DROP INDEX IF EXISTS idx_activity_events_lower_channel_time;
DROP TABLE IF EXISTS activity_baseline_channel_totals;
