-- +goose Up
-- Control and import metadata.
CREATE TABLE import_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    data_dir TEXT NOT NULL,
    started_at_s INTEGER NOT NULL,
    completed_at_s INTEGER,
    tool_version TEXT NOT NULL DEFAULT '',
    summary_json TEXT NOT NULL DEFAULT ''
);

CREATE TABLE import_run_files (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id INTEGER NOT NULL REFERENCES import_runs(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    kind TEXT NOT NULL,
    records_read INTEGER NOT NULL DEFAULT 0,
    records_inserted INTEGER NOT NULL DEFAULT 0,
    records_skipped INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_import_run_files_run_id ON import_run_files(run_id);

CREATE TABLE meta (
    key TEXT PRIMARY KEY,
    value BLOB NOT NULL
);

-- Bert statistics.
CREATE TABLE bert_channels (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    PRIMARY KEY (platform, channel)
);

CREATE TABLE bert_catalog (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (platform, channel, name),
    UNIQUE (platform, channel, position)
);

CREATE TABLE bert_activations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    bert TEXT NOT NULL,
    timestamp_ns INTEGER NOT NULL,
    is_zaza INTEGER NOT NULL DEFAULT 0,
    is_zaza_l INTEGER NOT NULL DEFAULT 0,
    double_zaza INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_bert_activations_channel_time
    ON bert_activations(platform, channel, timestamp_ns);
CREATE INDEX idx_bert_activations_user_bert
    ON bert_activations(platform, channel, username, bert);

CREATE TABLE goldenzazabert_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    timestamp_ns INTEGER NOT NULL
);

CREATE INDEX idx_goldenzazabert_channel_user_time
    ON goldenzazabert_events(platform, channel, username, timestamp_ns);

CREATE TABLE bert_baseline_user_berts (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    bert TEXT NOT NULL,
    count INTEGER NOT NULL,
    zaza_count INTEGER NOT NULL DEFAULT 0,
    zaza_l_count INTEGER NOT NULL DEFAULT 0,
    double_zaza_count INTEGER NOT NULL DEFAULT 0,
    first_seen_ns INTEGER,
    last_seen_ns INTEGER,
    PRIMARY KEY (platform, channel, username, bert)
);

CREATE TABLE bert_baseline_channel_hours (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    hour_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, hour_start_s)
);

CREATE TABLE bert_baseline_user_hours (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    hour_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, username, hour_start_s)
);

CREATE TABLE bert_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, local_day)
);

CREATE TABLE bert_baseline_user_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, username, local_day)
);

-- Activity statistics.
CREATE TABLE activity_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    timestamp_ns INTEGER NOT NULL,
    user_id TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',
    is_command INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_activity_events_channel_time
    ON activity_events(platform, channel, timestamp_ns);
CREATE INDEX idx_activity_events_channel_kind_time
    ON activity_events(platform, channel, kind, timestamp_ns);
CREATE INDEX idx_activity_events_username
    ON activity_events(platform, username);

CREATE TABLE activity_baseline_channel_hours (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    hour_start_s INTEGER NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind, hour_start_s)
);

CREATE TABLE activity_baseline_channel_days (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'command', 'listener')),
    local_day TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind, local_day)
);

CREATE TABLE activity_baseline_users (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    messages INTEGER NOT NULL DEFAULT 0,
    commands INTEGER NOT NULL DEFAULT 0,
    listener_activations INTEGER NOT NULL DEFAULT 0,
    first_seen_ns INTEGER,
    last_seen_ns INTEGER,
    PRIMARY KEY (platform, channel, username)
);

CREATE TABLE activity_baseline_usage (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('command', 'listener')),
    target TEXT NOT NULL,
    count INTEGER NOT NULL,
    PRIMARY KEY (platform, channel, kind, target)
);

-- Stream statistics.
CREATE TABLE streams (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    started_at_ns INTEGER NOT NULL,
    ended_at_ns INTEGER NOT NULL,
    seconds INTEGER NOT NULL
);

CREATE INDEX idx_streams_channel_started
    ON streams(platform, channel, started_at_ns);

CREATE TABLE stream_active (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    started_at_ns INTEGER NOT NULL,
    last_seen_ns INTEGER NOT NULL,
    PRIMARY KEY (platform, channel)
);

CREATE TABLE stream_baselines (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    seconds INTEGER NOT NULL,
    PRIMARY KEY (platform, channel)
);

-- Quotes and 7TV emote cache.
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

CREATE INDEX idx_quotes_channel_position
    ON quotes(platform, channel, position);

CREATE TABLE emotes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    emote_id TEXT NOT NULL,
    UNIQUE (platform, channel, position)
);

CREATE INDEX idx_emotes_channel_name
    ON emotes(platform, channel, name);

-- Public vote ballots.
CREATE TABLE vote_ballots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL DEFAULT 'global',
    channel TEXT NOT NULL DEFAULT '',
    voter TEXT NOT NULL,
    timestamp_ns INTEGER NOT NULL
);

CREATE TABLE vote_ballot_entries (
    ballot_id INTEGER NOT NULL REFERENCES vote_ballots(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (ballot_id, position)
);

-- Channel settings.
CREATE TABLE channel_settings (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    has_toggle_snapshot INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (platform, channel)
);

CREATE TABLE channel_setting_switches (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('command', 'listener')),
    name TEXT NOT NULL,
    PRIMARY KEY (platform, channel, kind, name)
);

CREATE TABLE channel_setting_snapshot_switches (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('command', 'listener')),
    name TEXT NOT NULL,
    PRIMARY KEY (platform, channel, kind, name)
);

-- Twitch live notifications.
CREATE TABLE notifications (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL DEFAULT 'twitch',
    channel TEXT NOT NULL,
    webhook TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    started_at_ns INTEGER,
    last_live_at_ns INTEGER,
    info_game_name TEXT NOT NULL DEFAULT '',
    info_stream_title TEXT NOT NULL DEFAULT '',
    info_channel_name TEXT NOT NULL DEFAULT '',
    info_viewer_count INTEGER NOT NULL DEFAULT 0,
    info_channel_tags_json TEXT NOT NULL DEFAULT '[]',
    info_thumbnail_url TEXT NOT NULL DEFAULT '',
    info_started_at_ns INTEGER,
    UNIQUE (platform, channel, webhook)
);

-- Ada conversation pairs.
CREATE TABLE conversation_channels (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    PRIMARY KEY (platform, channel)
);

CREATE TABLE conversation_pairs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    input TEXT NOT NULL,
    response TEXT NOT NULL,
    UNIQUE (platform, channel, position)
);

-- Chat logs.
CREATE TABLE chat_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    message TEXT NOT NULL,
    timestamp_ms INTEGER NOT NULL,
    first_msg INTEGER NOT NULL DEFAULT 0,
    subscriber INTEGER NOT NULL DEFAULT 0,
    vip INTEGER NOT NULL DEFAULT 0,
    mod INTEGER NOT NULL DEFAULT 0,
    broadcaster INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_chat_logs_channel_time
    ON chat_logs(platform, channel, timestamp_ms);
CREATE INDEX idx_chat_logs_time
    ON chat_logs(timestamp_ms);

-- Twitch-global user data, counters, signups and Trackmania knowledge.
CREATE TABLE currency_balances (
    platform TEXT NOT NULL,
    user_id TEXT NOT NULL,
    balance INTEGER NOT NULL,
    PRIMARY KEY (platform, user_id)
);

CREATE TABLE mudwrestle_stats (
    platform TEXT NOT NULL,
    user_id TEXT NOT NULL,
    wins INTEGER NOT NULL DEFAULT 0,
    losses INTEGER NOT NULL DEFAULT 0,
    slices_won INTEGER NOT NULL DEFAULT 0,
    slices_lost INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (platform, user_id)
);

CREATE TABLE counters (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    name TEXT NOT NULL,
    value INTEGER NOT NULL DEFAULT 0,
    message TEXT NOT NULL,
    PRIMARY KEY (platform, channel, name)
);

CREATE TABLE signups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL DEFAULT 'twitch',
    channel TEXT NOT NULL,
    user_id TEXT NOT NULL,
    username TEXT NOT NULL,
    display_name TEXT NOT NULL,
    twitch_url TEXT NOT NULL,
    signed_up_at_s INTEGER NOT NULL,
    signed_up_from_viewers INTEGER NOT NULL DEFAULT 0,
    first_message INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_signups_platform_user
    ON signups(platform, user_id);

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

-- Public place canvas.
CREATE TABLE place_events (
    revision INTEGER PRIMARY KEY,
    platform TEXT NOT NULL DEFAULT 'global',
    channel TEXT NOT NULL DEFAULT '',
    user_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    ip_hash TEXT NOT NULL DEFAULT '',
    x INTEGER NOT NULL,
    y INTEGER NOT NULL,
    color INTEGER NOT NULL,
    timestamp_ns INTEGER NOT NULL
);

CREATE INDEX idx_place_events_timestamp ON place_events(timestamp_ns);
CREATE INDEX idx_place_events_user ON place_events(user_id);

CREATE TABLE place_users (
    platform TEXT NOT NULL DEFAULT 'global',
    channel TEXT NOT NULL DEFAULT '',
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (platform, channel, user_id)
);

-- Markov learned state (opaque gob blob from mgo).
CREATE TABLE markov_ngrams (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    ngrams BLOB NOT NULL,
    updated_at_s INTEGER NOT NULL,
    PRIMARY KEY (platform, channel)
);

-- +goose Down
DROP TABLE IF EXISTS markov_ngrams;
DROP TABLE IF EXISTS place_users;
DROP TABLE IF EXISTS place_events;
DROP TABLE IF EXISTS tm_knowledge;
DROP TABLE IF EXISTS signups;
DROP TABLE IF EXISTS counters;
DROP TABLE IF EXISTS mudwrestle_stats;
DROP TABLE IF EXISTS currency_balances;
DROP TABLE IF EXISTS chat_logs;
DROP TABLE IF EXISTS conversation_pairs;
DROP TABLE IF EXISTS conversation_channels;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS channel_setting_snapshot_switches;
DROP TABLE IF EXISTS channel_setting_switches;
DROP TABLE IF EXISTS channel_settings;
DROP TABLE IF EXISTS vote_ballot_entries;
DROP TABLE IF EXISTS vote_ballots;
DROP TABLE IF EXISTS emotes;
DROP TABLE IF EXISTS quotes;
DROP TABLE IF EXISTS stream_baselines;
DROP TABLE IF EXISTS stream_active;
DROP TABLE IF EXISTS streams;
DROP TABLE IF EXISTS activity_baseline_usage;
DROP TABLE IF EXISTS activity_baseline_users;
DROP TABLE IF EXISTS activity_baseline_channel_days;
DROP TABLE IF EXISTS activity_baseline_channel_hours;
DROP TABLE IF EXISTS activity_events;
DROP TABLE IF EXISTS bert_baseline_user_days;
DROP TABLE IF EXISTS bert_baseline_channel_days;
DROP TABLE IF EXISTS bert_baseline_user_hours;
DROP TABLE IF EXISTS bert_baseline_channel_hours;
DROP TABLE IF EXISTS bert_baseline_user_berts;
DROP TABLE IF EXISTS goldenzazabert_events;
DROP TABLE IF EXISTS bert_activations;
DROP TABLE IF EXISTS bert_catalog;
DROP TABLE IF EXISTS bert_channels;
DROP TABLE IF EXISTS meta;
DROP TABLE IF EXISTS import_run_files;
DROP TABLE IF EXISTS import_runs;
