-- name: ConversationChannelExists :one
SELECT COUNT(*) AS count
FROM conversation_channels
WHERE conversation_channels.platform = sqlc.arg(platform)
  AND conversation_channels.channel = sqlc.arg(channel);

-- name: UpsertConversationChannel :exec
INSERT OR IGNORE INTO conversation_channels (platform, channel)
VALUES (sqlc.arg(platform), sqlc.arg(channel));

-- name: ListConversationPairs :many
SELECT position, input, response
FROM conversation_pairs
WHERE conversation_pairs.platform = sqlc.arg(platform)
  AND conversation_pairs.channel = sqlc.arg(channel)
ORDER BY position;

-- name: DeleteConversationPairs :exec
DELETE FROM conversation_pairs
WHERE conversation_pairs.platform = sqlc.arg(platform)
  AND conversation_pairs.channel = sqlc.arg(channel);

-- name: InsertConversationPair :exec
INSERT INTO conversation_pairs (platform, channel, position, input, response)
VALUES (
    sqlc.arg(platform), sqlc.arg(channel), sqlc.arg(position),
    sqlc.arg(input), sqlc.arg(response)
);
