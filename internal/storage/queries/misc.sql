-- Currency balances (Twitch global by user ID).
-- name: ListCurrencyBalances :many
SELECT user_id, balance
FROM currency_balances
WHERE currency_balances.platform = sqlc.arg(platform)
ORDER BY user_id;

-- name: UpsertCurrencyBalance :exec
INSERT INTO currency_balances (platform, user_id, balance)
VALUES (sqlc.arg(platform), sqlc.arg(user_id), sqlc.arg(balance))
ON CONFLICT(platform, user_id) DO UPDATE SET balance = excluded.balance;

-- name: DeleteCurrencyBalances :exec
DELETE FROM currency_balances WHERE currency_balances.platform = sqlc.arg(platform);

-- Mudwrestle stats.
-- name: ListMudwrestleStats :many
SELECT user_id, wins, losses, slices_won, slices_lost
FROM mudwrestle_stats
WHERE mudwrestle_stats.platform = sqlc.arg(platform)
ORDER BY user_id;

-- name: UpsertMudwrestleStats :exec
INSERT INTO mudwrestle_stats (platform, user_id, wins, losses, slices_won, slices_lost)
VALUES (
    sqlc.arg(platform), sqlc.arg(user_id), sqlc.arg(wins),
    sqlc.arg(losses), sqlc.arg(slices_won), sqlc.arg(slices_lost)
)
ON CONFLICT(platform, user_id) DO UPDATE SET
    wins = excluded.wins,
    losses = excluded.losses,
    slices_won = excluded.slices_won,
    slices_lost = excluded.slices_lost;

-- name: DeleteMudwrestleStats :exec
DELETE FROM mudwrestle_stats WHERE mudwrestle_stats.platform = sqlc.arg(platform);

-- Counters.
-- name: ListCounters :many
SELECT platform, channel, name, value, message
FROM counters
ORDER BY platform, channel, name;

-- name: UpsertCounter :exec
INSERT INTO counters (platform, channel, name, value, message)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(name), sqlc.arg(value), sqlc.arg(message))
ON CONFLICT(platform, channel, name) DO UPDATE SET
    value = excluded.value,
    message = excluded.message;

-- name: DeleteCounter :exec
DELETE FROM counters
WHERE counters.platform = sqlc.arg(platform)
  AND counters.channel = sqlc.arg(channel)
  AND counters.name = sqlc.arg(name);

-- name: DeleteAllCounters :exec
DELETE FROM counters;

-- Signups.
-- name: ListSignups :many
SELECT id, platform, channel, user_id, username, display_name, twitch_url,
       signed_up_at_s, signed_up_from_viewers, first_message
FROM signups
ORDER BY id;

-- name: InsertSignup :exec
INSERT INTO signups (
    platform, channel, user_id, username, display_name, twitch_url,
    signed_up_at_s, signed_up_from_viewers, first_message
) VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(user_id),
    sqlc.arg(username), sqlc.arg(display_name), sqlc.arg(twitch_url),
    sqlc.arg(signed_up_at_s), sqlc.arg(signed_up_from_viewers),
    sqlc.arg(first_message)
);

-- name: DeleteAllSignups :exec
DELETE FROM signups;

-- TM knowledge.
-- name: ListTMKnowledge :many
SELECT position, content, added_by, added_at_date
FROM tm_knowledge
WHERE tm_knowledge.platform = sqlc.arg(platform)
  AND tm_knowledge.channel = sqlc.arg(channel)
ORDER BY position;

-- name: InsertTMKnowledge :exec
INSERT INTO tm_knowledge (platform, channel, position, content, added_by, added_at_date)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(position),
    sqlc.arg(content), sqlc.arg(added_by), sqlc.arg(added_at_date)
);

-- name: DeleteAllTMKnowledge :exec
DELETE FROM tm_knowledge;

-- Vote ballots.
-- name: ListVoteBallots :many
SELECT id, voter, timestamp_ns
FROM vote_ballots
ORDER BY id;

-- name: ListVoteBallotEntries :many
SELECT ballot_id, position, name
FROM vote_ballot_entries
ORDER BY ballot_id, position;

-- name: InsertVoteBallot :one
INSERT INTO vote_ballots (platform, channel, voter, timestamp_ns)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(voter), sqlc.arg(timestamp_ns))
RETURNING id;

-- name: InsertVoteBallotEntry :exec
INSERT INTO vote_ballot_entries (ballot_id, position, name)
VALUES (sqlc.arg(ballot_id), sqlc.arg(position), sqlc.arg(name));

-- name: DeleteAllVoteBallots :exec
DELETE FROM vote_ballots;

-- Random maps.
-- name: ListAllRandomMaps :many
SELECT platform, channel, position, entry
FROM random_maps
ORDER BY platform, channel, position;

-- name: DeleteChannelRandomMaps :exec
DELETE FROM random_maps
WHERE random_maps.platform = sqlc.arg(platform)
  AND random_maps.channel = sqlc.arg(channel);

-- name: InsertRandomMap :exec
INSERT INTO random_maps (platform, channel, position, entry)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(position), sqlc.arg(entry));

-- Markov ngrams.
-- name: GetMarkovNgrams :one
SELECT ngrams
FROM markov_ngrams
WHERE markov_ngrams.platform = sqlc.arg(platform)
  AND markov_ngrams.channel = sqlc.arg(channel);

-- name: UpsertMarkovNgrams :exec
INSERT INTO markov_ngrams (platform, channel, ngrams, updated_at_s)
VALUES (sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(ngrams), sqlc.arg(updated_at_s))
ON CONFLICT(platform, channel) DO UPDATE SET
    ngrams = excluded.ngrams,
    updated_at_s = excluded.updated_at_s;

-- name: DeleteMarkovNgrams :exec
DELETE FROM markov_ngrams;

-- Place canvas.
-- name: GetMeta :one
SELECT value FROM meta WHERE meta.key = sqlc.arg(key);

-- name: UpsertMeta :exec
INSERT INTO meta (key, value)
VALUES (sqlc.arg(key), sqlc.arg(value))
ON CONFLICT(key) DO UPDATE SET value = excluded.value;

-- name: ListPlaceUsers :many
SELECT user_id, name
FROM place_users
WHERE place_users.platform = 'global' AND place_users.channel = ''
ORDER BY user_id;

-- name: DeletePlaceUser :exec
DELETE FROM place_users
WHERE place_users.platform = 'global' AND place_users.channel = ''
  AND place_users.user_id = sqlc.arg(user_id);

-- name: InsertPlaceUser :exec
INSERT INTO place_users (platform, channel, user_id, name)
VALUES ('global', '', sqlc.arg(user_id), sqlc.arg(name));

-- name: ListPlaceEvents :many
SELECT revision, platform, channel, user_id, name, ip_hash, x, y, color, timestamp_ns
FROM place_events
ORDER BY revision;

-- name: InsertPlaceEvent :exec
INSERT INTO place_events (
    revision, platform, channel, user_id, name, ip_hash, x, y, color, timestamp_ns
) VALUES (
    sqlc.arg(revision), sqlc.arg(platform), sqlc.arg(channel),
    sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(ip_hash),
    sqlc.arg(x), sqlc.arg(y), sqlc.arg(color), sqlc.arg(timestamp_ns)
);

-- name: DeleteAllPlaceEvents :exec
DELETE FROM place_events;

-- name: DeleteAllPlaceUsers :exec
DELETE FROM place_users;

-- name: PlaceEventStats :one
SELECT
    COUNT(*) AS count,
    CAST(COALESCE(MAX(revision), 0) AS INTEGER) AS max_revision
FROM place_events;
