-- Queries for the pending_mutations staging table (MSG-13).
-- See storage/migrations/006_add_pending_mutations.sql for schema.

-- name: SavePendingMutation :exec
INSERT INTO pending_mutations
  (mutation_type, target_message_id, chat_jid, sender_jid, payload, received_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DrainPendingMutationsForTarget :many
SELECT id, mutation_type, target_message_id, chat_jid, sender_jid, payload, received_at, expires_at
FROM pending_mutations
WHERE target_message_id = ?
ORDER BY received_at ASC;

-- name: ListAllPendingMutations :many
SELECT id, mutation_type, target_message_id, chat_jid, sender_jid, payload, received_at, expires_at
FROM pending_mutations
ORDER BY received_at ASC;

-- name: DeletePendingMutationByID :exec
DELETE FROM pending_mutations WHERE id = ?;

-- name: PurgeStalePendingMutations :execrows
DELETE FROM pending_mutations WHERE expires_at < ?;
