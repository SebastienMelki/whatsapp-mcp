-- Hand-written annotated queries for the messaging domain.
-- SQL text is copied verbatim from storage/messages.go, storage/chats.go,
-- storage/push_names.go, and storage/media.go with sqlc annotation headers added.
--
-- group_participants table intentionally has no queries in Phase 2 per CONTEXT.md D-22
-- (no current callers). Revisit when a consumer needs one.

-- =============================================================================
-- Messages
-- =============================================================================

-- name: SaveMessage :exec
INSERT OR REPLACE INTO messages
  (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetMessageByID :one
SELECT id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type,
       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at,
       vcard_content, location_lat, location_lng, location_name, location_address
FROM messages
WHERE id = ?;

-- name: GetOldestMessage :one
SELECT id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type
FROM messages
WHERE chat_jid = ?
ORDER BY timestamp ASC
LIMIT 1;

-- name: GetChatMessages :many
SELECT id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type
FROM messages
WHERE chat_jid = ?
ORDER BY timestamp DESC
LIMIT ? OFFSET ?;

-- name: GetChatMessagesOlderThan :many
SELECT id, chat_jid, sender_jid,
       sender_push_name, sender_contact_name, chat_name,
       text, timestamp, is_from_me, message_type,
       media_file_path, media_file_name, media_file_size, media_mime_type,
       media_width, media_height, media_duration,
       media_download_status, media_download_timestamp, media_download_error,
       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
FROM messages_with_names
WHERE chat_jid = ? AND timestamp < ?
ORDER BY timestamp DESC
LIMIT ?;

-- name: GetChatMessagesWithNames :many
SELECT id, chat_jid, sender_jid,
       sender_push_name, sender_contact_name, chat_name,
       text, timestamp, is_from_me, message_type,
       media_file_path, media_file_name, media_file_size, media_mime_type,
       media_width, media_height, media_duration,
       media_download_status, media_download_timestamp, media_download_error,
       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
FROM messages_with_names
WHERE chat_jid = ?
ORDER BY timestamp DESC
LIMIT ? OFFSET ?;

-- name: SearchMessages :many
SELECT id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type
FROM messages
WHERE text LIKE ?
ORDER BY timestamp DESC
LIMIT ?;

-- name: SearchMessagesWithNames :many
SELECT id, chat_jid, sender_jid,
       sender_push_name, sender_contact_name, chat_name,
       text, timestamp, is_from_me, message_type,
       media_file_path, media_file_name, media_file_size, media_mime_type,
       media_width, media_height, media_duration,
       media_download_status, media_download_timestamp, media_download_error,
       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
FROM messages_with_names
WHERE text LIKE ?
ORDER BY timestamp DESC
LIMIT ?;

-- =============================================================================
-- Chats
-- =============================================================================

-- name: GetChatByJID :one
SELECT jid, push_name, contact_name, last_message_time, unread_count, is_group
FROM chats
WHERE jid = ?;

-- name: SaveChat :exec
INSERT INTO chats (jid, push_name, contact_name, last_message_time, unread_count, is_group)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(jid) DO UPDATE SET
  push_name = COALESCE(NULLIF(excluded.push_name, ''), chats.push_name),
  contact_name = COALESCE(NULLIF(excluded.contact_name, ''), chats.contact_name),
  last_message_time = excluded.last_message_time,
  unread_count = excluded.unread_count,
  is_group = excluded.is_group;

-- name: ListChats :many
SELECT jid, push_name, contact_name, last_message_time, unread_count, is_group
FROM chats
ORDER BY last_message_time DESC
LIMIT ?;

-- name: SearchChats :many
SELECT jid, push_name, contact_name, last_message_time, unread_count, is_group
FROM chats
WHERE push_name LIKE ? OR contact_name LIKE ? OR jid LIKE ?
ORDER BY last_message_time DESC
LIMIT ?;

-- =============================================================================
-- Push Names
-- =============================================================================

-- name: UpsertPushName :exec
INSERT INTO push_names (jid, push_name, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(jid) DO UPDATE SET
  push_name = excluded.push_name,
  updated_at = excluded.updated_at;

-- name: GetPushName :one
SELECT push_name FROM push_names WHERE jid = ?;

-- name: ListAllPushNames :many
SELECT jid, push_name FROM push_names;

-- =============================================================================
-- Media Metadata
-- =============================================================================

-- name: SaveMediaMetadata :exec
INSERT OR REPLACE INTO media_metadata
  (message_id, file_name, file_size, mime_type, width, height, duration,
   media_key, direct_path, file_sha256, file_enc_sha256,
   file_path, download_status, download_timestamp, download_error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMediaMetadata :one
SELECT message_id, file_path, file_name, file_size, mime_type, width, height, duration,
       media_key, direct_path, file_sha256, file_enc_sha256, download_status,
       download_timestamp, download_error, created_at
FROM media_metadata
WHERE message_id = ?;

-- name: UpdateDownloadStatus :exec
UPDATE media_metadata
SET download_status = ?,
    file_path = COALESCE(?, file_path),
    download_timestamp = ?,
    download_error = ?
WHERE message_id = ?;

-- name: ListMediaByType :many
SELECT message_id, file_path, file_name, file_size, mime_type, width, height, duration,
       download_status, download_timestamp, download_error
FROM media_metadata
WHERE mime_type LIKE ?
ORDER BY created_at DESC
LIMIT ?;

-- name: GetMediaByChat :many
SELECT m.message_id, m.file_path, m.file_name, m.file_size, m.mime_type,
       m.width, m.height, m.duration, m.download_status, m.download_timestamp, m.download_error
FROM media_metadata m
JOIN messages msg ON m.message_id = msg.id
WHERE msg.chat_jid = ?
ORDER BY msg.timestamp DESC
LIMIT ?;

-- name: DeleteMediaMetadata :exec
DELETE FROM media_metadata WHERE message_id = ?;
