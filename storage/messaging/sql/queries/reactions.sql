-- Queries for the reactions table (MSG-03). Skeleton bodies only — wired into
-- repository methods in subsequent Phase 5 plans.

-- name: SaveReaction :exec
INSERT OR REPLACE INTO reactions
  (target_message_id, chat_jid, sender_jid, emoji, timestamp)
VALUES (?, ?, ?, ?, ?);

-- name: GetReactionsForMessage :many
SELECT id, target_message_id, chat_jid, sender_jid, emoji, timestamp
FROM reactions
WHERE target_message_id = ?
ORDER BY timestamp ASC;

-- name: DeleteReaction :exec
DELETE FROM reactions
WHERE target_message_id = ? AND sender_jid = ?;
