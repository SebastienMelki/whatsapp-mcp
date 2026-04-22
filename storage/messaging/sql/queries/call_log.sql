-- Queries for the call_log table (EVENT-05). UPSERT on call_id allows state
-- transitions (offer -> accept -> terminate) for the same call to overwrite
-- the latest row rather than duplicate.

-- name: SaveCallEvent :exec
INSERT INTO call_log
  (call_id, chat_jid, caller_jid, event_type, reason, timestamp)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(call_id) DO UPDATE SET
    event_type = excluded.event_type,
    reason = excluded.reason,
    timestamp = excluded.timestamp;

-- name: ListCallLog :many
SELECT call_id, chat_jid, caller_jid, event_type, reason, timestamp
FROM call_log
WHERE chat_jid = ?
ORDER BY timestamp DESC
LIMIT ?;
