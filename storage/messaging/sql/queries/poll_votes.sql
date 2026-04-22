-- Queries for the poll_votes table (MSG-04, D-11). Votes are decrypted
-- adapter-side; the domain handler resolves RawHashes against poll_options
-- and persists the resulting 0-based SelectedIndices as a JSON array string.

-- name: SavePollVote :exec
INSERT INTO poll_votes (poll_message_id, voter_jid, selected_indices, voted_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(poll_message_id, voter_jid) DO UPDATE SET
    selected_indices = excluded.selected_indices,
    voted_at = excluded.voted_at;

-- name: GetPollVotes :many
SELECT id, poll_message_id, voter_jid, selected_indices, voted_at
FROM poll_votes
WHERE poll_message_id = ?
ORDER BY voted_at ASC;
