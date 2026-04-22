-- Queries for the reactions table (MSG-03). Wired into repository methods in
-- plan 05-09. UPSERT on (target_message_id, sender_jid) honors the UNIQUE
-- index from migration 003 so re-reacting overwrites; empty-emoji un-react
-- uses DeleteReaction (handlers pick the verb based on ReactionEvent.Emoji).

-- name: SaveReaction :exec
INSERT INTO reactions (target_message_id, chat_jid, sender_jid, emoji, timestamp)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(target_message_id, sender_jid) DO UPDATE SET
    emoji = excluded.emoji,
    timestamp = excluded.timestamp;

-- name: DeleteReaction :exec
DELETE FROM reactions
WHERE target_message_id = ? AND sender_jid = ?;

-- name: GetReactionsForMessage :many
SELECT id, target_message_id, chat_jid, sender_jid, emoji, timestamp
FROM reactions
WHERE target_message_id = ?
ORDER BY timestamp ASC;
