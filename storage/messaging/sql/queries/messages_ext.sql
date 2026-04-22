-- Phase 5 Plan 09 extensions to the messages table (MSG-01/MSG-02/MSG-05/MSG-06/MSG-07).
-- Kept in a separate file from messaging.sql so the core Phase 2 query set stays
-- untouched and the PR-shaped diff for upstream review stays focused.

-- name: UpdateMessageText :exec
UPDATE messages SET text = ? WHERE id = ?;

-- name: MarkMessageDeleted :exec
UPDATE messages SET deleted_at = ? WHERE id = ?;

-- name: GetMessageForMutation :one
SELECT id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type, deleted_at
FROM messages
WHERE id = ?
LIMIT 1;

-- name: SaveMessageExt :exec
INSERT OR REPLACE INTO messages
  (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type,
   quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration,
   vcard_content, location_lat, location_lng, location_name, location_address)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
