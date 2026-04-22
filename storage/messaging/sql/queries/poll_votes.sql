-- Queries for the poll_votes table (MSG-04, D-11). Skeleton bodies only —
-- wired into repository methods in subsequent Phase 5 plans.

-- name: SavePollVote :exec
INSERT OR REPLACE INTO poll_votes
  (poll_message_id, voter_jid, selected_indices, voted_at)
VALUES (?, ?, ?, ?);

-- name: GetPollVotes :many
SELECT id, poll_message_id, voter_jid, selected_indices, voted_at
FROM poll_votes
WHERE poll_message_id = ?
ORDER BY voted_at ASC;
