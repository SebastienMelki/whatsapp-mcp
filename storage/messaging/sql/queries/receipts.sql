-- Queries for the receipts table (EVENT-01). Skeleton bodies only — wired into
-- repository methods in subsequent Phase 5 plans.

-- name: SaveReceipt :exec
INSERT OR IGNORE INTO receipts
  (message_id, chat_jid, recipient_jid, receipt_type, received_at)
VALUES (?, ?, ?, ?, ?);

-- name: GetReceiptsForMessage :many
SELECT id, message_id, chat_jid, recipient_jid, receipt_type, received_at
FROM receipts
WHERE message_id = ?
ORDER BY received_at ASC;
