-- Queries for the edit_history table (MSG-01). Skeleton bodies only — wired
-- into repository methods in subsequent Phase 5 plans.

-- name: SaveEditHistory :exec
INSERT INTO edit_history
  (message_id, edited_at, old_content, new_content)
VALUES (?, ?, ?, ?);

-- name: GetEditHistory :many
SELECT id, message_id, edited_at, old_content, new_content
FROM edit_history
WHERE message_id = ?
ORDER BY edited_at DESC;
