-- +goose Up
-- Quotes: created_at (YYYY-MM-DD / display date) -> Unix seconds (UTC midnight).
ALTER TABLE quotes RENAME TO quotes_old;
CREATE TABLE quotes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    text TEXT NOT NULL,
    added_by TEXT NOT NULL DEFAULT '',
    created_at_s INTEGER NOT NULL DEFAULT 0,
    UNIQUE (platform, channel, position)
);
INSERT INTO quotes (id, platform, channel, position, text, added_by, created_at_s)
SELECT id, platform, channel, position, text, added_by,
       COALESCE(pizza_date_to_unix_s(created_at), 0)
FROM quotes_old;
DROP TABLE quotes_old;
CREATE INDEX idx_quotes_channel_position
    ON quotes(platform, channel, position);

-- TM knowledge: added_at_date (YYYY-MM-DD) -> Unix seconds (local midnight).
ALTER TABLE tm_knowledge RENAME TO tm_knowledge_old;
CREATE TABLE tm_knowledge (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL DEFAULT 'global',
    channel TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL,
    content TEXT NOT NULL,
    added_by TEXT NOT NULL DEFAULT '',
    added_at_s INTEGER NOT NULL DEFAULT 0,
    UNIQUE (platform, channel, position)
);
INSERT INTO tm_knowledge (id, platform, channel, position, content, added_by, added_at_s)
SELECT id, platform, channel, position, content, added_by,
       COALESCE(pizza_local_day_to_unix_s(added_at_date), 0)
FROM tm_knowledge_old;
DROP TABLE tm_knowledge_old;

-- Bert baseline days: local_day (YYYY-MM-DD) -> Unix seconds (local midnight).
ALTER TABLE bert_baseline_channel_days RENAME TO bert_baseline_channel_days_old;
CREATE TABLE bert_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    day_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, day_start_s)
);
INSERT INTO bert_baseline_channel_days (platform, channel, day_start_s, count)
SELECT platform, channel, COALESCE(pizza_local_day_to_unix_s(local_day), 0), count
FROM bert_baseline_channel_days_old;
DROP TABLE bert_baseline_channel_days_old;

ALTER TABLE bert_baseline_user_days RENAME TO bert_baseline_user_days_old;
CREATE TABLE bert_baseline_user_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    day_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, username, day_start_s)
);
INSERT INTO bert_baseline_user_days (platform, channel, username, day_start_s, count)
SELECT platform, channel, username, COALESCE(pizza_local_day_to_unix_s(local_day), 0), count
FROM bert_baseline_user_days_old;
DROP TABLE bert_baseline_user_days_old;

-- Activity baseline days: local_day (YYYY-MM-DD) -> Unix seconds (local midnight).
ALTER TABLE activity_baseline_channel_days RENAME TO activity_baseline_channel_days_old;
CREATE TABLE activity_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    day_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind, day_start_s)
);
INSERT INTO activity_baseline_channel_days (platform, channel, kind, day_start_s, count)
SELECT platform, channel, kind, COALESCE(pizza_local_day_to_unix_s(local_day), 0), count
FROM activity_baseline_channel_days_old;
DROP TABLE activity_baseline_channel_days_old;

-- +goose Down
ALTER TABLE activity_baseline_channel_days RENAME TO activity_baseline_channel_days_old;
CREATE TABLE activity_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind, local_day)
);
INSERT INTO activity_baseline_channel_days (platform, channel, kind, local_day, count)
SELECT platform, channel, kind,
       CASE WHEN day_start_s > 0 THEN pizza_local_day_s(day_start_s) ELSE '' END, count
FROM activity_baseline_channel_days_old;
DROP TABLE activity_baseline_channel_days_old;

ALTER TABLE bert_baseline_user_days RENAME TO bert_baseline_user_days_old;
CREATE TABLE bert_baseline_user_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, username, local_day)
);
INSERT INTO bert_baseline_user_days (platform, channel, username, local_day, count)
SELECT platform, channel, username,
       CASE WHEN day_start_s > 0 THEN pizza_local_day_s(day_start_s) ELSE '' END, count
FROM bert_baseline_user_days_old;
DROP TABLE bert_baseline_user_days_old;

ALTER TABLE bert_baseline_channel_days RENAME TO bert_baseline_channel_days_old;
CREATE TABLE bert_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, local_day)
);
INSERT INTO bert_baseline_channel_days (platform, channel, local_day, count)
SELECT platform, channel,
       CASE WHEN day_start_s > 0 THEN pizza_local_day_s(day_start_s) ELSE '' END, count
FROM bert_baseline_channel_days_old;
DROP TABLE bert_baseline_channel_days_old;

ALTER TABLE tm_knowledge RENAME TO tm_knowledge_old;
CREATE TABLE tm_knowledge (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL DEFAULT 'global',
    channel TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL,
    content TEXT NOT NULL,
    added_by TEXT NOT NULL DEFAULT '',
    added_at_date TEXT NOT NULL DEFAULT '',
    UNIQUE (platform, channel, position)
);
INSERT INTO tm_knowledge (id, platform, channel, position, content, added_by, added_at_date)
SELECT id, platform, channel, position, content, added_by,
       CASE WHEN added_at_s > 0 THEN pizza_local_day_s(added_at_s) ELSE '' END
FROM tm_knowledge_old;
DROP TABLE tm_knowledge_old;

ALTER TABLE quotes RENAME TO quotes_old;
CREATE TABLE quotes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    text TEXT NOT NULL,
    added_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT '',
    UNIQUE (platform, channel, position)
);
INSERT INTO quotes (id, platform, channel, position, text, added_by, created_at)
SELECT id, platform, channel, position, text, added_by,
       CASE WHEN created_at_s > 0
            THEN strftime('%Y-%m-%d', created_at_s, 'unixepoch')
            ELSE '' END
FROM quotes_old;
DROP TABLE quotes_old;
CREATE INDEX idx_quotes_channel_position
    ON quotes(platform, channel, position);
