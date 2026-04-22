-- Queries for the poll_options table (MSG-04, D-11). One row per option of a
-- poll-creation message; option_hash = SHA-256(option_name) so subsequent
-- encrypted votes (which carry only hashes) can be resolved to indices.

-- name: SavePollOption :exec
INSERT INTO poll_options (poll_message_id, option_index, option_name, option_hash)
VALUES (?, ?, ?, ?)
ON CONFLICT(poll_message_id, option_index) DO NOTHING;

-- name: GetPollOptions :many
SELECT id, poll_message_id, option_index, option_name, option_hash
FROM poll_options
WHERE poll_message_id = ?
ORDER BY option_index ASC;
