-- +goose Up
CREATE TABLE activity_event_channel_totals (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind)
);

CREATE TABLE activity_event_usage (
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('command', 'listener')),
    target TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (channel, kind, target)
);

CREATE TABLE activity_event_users (
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    PRIMARY KEY (channel, username)
);

INSERT INTO activity_event_channel_totals (platform, channel, kind, count)
SELECT platform, lower(channel), kind, COUNT(*)
FROM activity_events
GROUP BY platform, lower(channel), kind;

INSERT INTO activity_event_usage (channel, kind, target, count)
SELECT lower(channel), kind, lower(target), COUNT(*)
FROM activity_events
WHERE target <> '' AND kind IN ('command', 'listener')
GROUP BY lower(channel), kind, lower(target);

INSERT INTO activity_event_users (channel, username)
SELECT DISTINCT lower(channel), lower(username)
FROM activity_events
WHERE lower(username) <> '';

-- +goose StatementBegin
CREATE TRIGGER activity_events_summary_after_insert
AFTER INSERT ON activity_events
BEGIN
    INSERT INTO activity_event_channel_totals (platform, channel, kind, count)
    VALUES (NEW.platform, lower(NEW.channel), NEW.kind, 1)
    ON CONFLICT(platform, channel, kind) DO UPDATE SET count = count + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER activity_events_usage_after_insert
AFTER INSERT ON activity_events
WHEN NEW.target <> '' AND NEW.kind IN ('command', 'listener')
BEGIN
    INSERT INTO activity_event_usage (channel, kind, target, count)
    VALUES (lower(NEW.channel), NEW.kind, lower(NEW.target), 1)
    ON CONFLICT(channel, kind, target) DO UPDATE SET count = count + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER activity_events_users_after_insert
AFTER INSERT ON activity_events
WHEN lower(NEW.username) <> ''
BEGIN
    INSERT OR IGNORE INTO activity_event_users (channel, username)
    VALUES (lower(NEW.channel), lower(NEW.username));
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS activity_events_users_after_insert;
DROP TRIGGER IF EXISTS activity_events_usage_after_insert;
DROP TRIGGER IF EXISTS activity_events_summary_after_insert;
DROP TABLE IF EXISTS activity_event_users;
DROP TABLE IF EXISTS activity_event_usage;
DROP TABLE IF EXISTS activity_event_channel_totals;
