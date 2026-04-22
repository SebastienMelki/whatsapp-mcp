-- Queries for the edit_history table (MSG-01). Wired into repository methods
-- in plan 05-09. Append-only: one row per edit event. GetEditHistory returns
-- newest-first so callers can pick off the latest revision cheaply.

-- name: SaveEditHistory :exec
INSERT INTO edit_history (message_id, edited_at, old_content, new_content)
VALUES (?, ?, ?, ?);

-- name: GetEditHistory :many
SELECT id, message_id, edited_at, old_content, new_content
FROM edit_history
WHERE message_id = ?
ORDER BY edited_at DESC;
