-- Queries for the receipts table (EVENT-01).

-- name: SaveReceipt :exec
INSERT OR IGNORE INTO receipts
  (message_id, chat_jid, recipient_jid, receipt_type, received_at)
VALUES (?, ?, ?, ?, ?);

-- name: GetReceiptsForMessage :many
SELECT id, message_id, chat_jid, recipient_jid, receipt_type, received_at
FROM receipts
WHERE message_id = ?
ORDER BY received_at ASC;
