-- name: ListQuotes :many
SELECT position, text, added_by, created_at_s
FROM quotes
WHERE quotes.platform = sqlc.arg(platform) AND quotes.channel = sqlc.arg(channel)
ORDER BY position;

-- name: ListAllQuotes :many
SELECT platform, channel, position, text, added_by, created_at_s
FROM quotes
ORDER BY platform, channel, position;

-- name: GetMaxQuotePosition :one
SELECT CAST(COALESCE(MAX(position), 0) AS INTEGER) AS max_position
FROM quotes
WHERE quotes.platform = sqlc.arg(platform) AND quotes.channel = sqlc.arg(channel);

-- name: InsertQuote :exec
INSERT INTO quotes (platform, channel, position, text, added_by, created_at_s)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(position),
    sqlc.arg(text), sqlc.arg(added_by), sqlc.arg(created_at_s)
);

-- name: DeleteChannelQuotes :exec
DELETE FROM quotes
WHERE quotes.platform = sqlc.arg(platform) AND quotes.channel = sqlc.arg(channel);

-- name: ListAllEmotes :many
SELECT platform, channel, position, name, emote_id
FROM emotes
ORDER BY platform, channel, position;

-- name: ListChannelEmotes :many
SELECT position, name, emote_id
FROM emotes
WHERE emotes.platform = sqlc.arg(platform) AND emotes.channel = sqlc.arg(channel)
ORDER BY position;

-- name: DeleteChannelEmotes :exec
DELETE FROM emotes
WHERE emotes.platform = sqlc.arg(platform) AND emotes.channel = sqlc.arg(channel);

-- name: InsertEmote :exec
INSERT INTO emotes (platform, channel, position, name, emote_id)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(position),
    sqlc.arg(name), sqlc.arg(emote_id)
);
