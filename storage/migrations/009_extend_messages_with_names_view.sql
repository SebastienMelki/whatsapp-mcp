-- Migration: 009_extend_messages_with_names_view
-- Description: extend the messages_with_names view to project the Phase-5 additive
--              columns added by migration 007 (quoted_message_id, is_view_once,
--              is_ephemeral, ephemeral_expiration, deleted_at) so MCP enrichment
--              (appendMessageEnrichments) surfaces MSG-02 / MSG-05 / MSG-06 /
--              MSG-07 data through get_chat_messages and search_messages.
-- Previous: 008
-- Version: 009
-- Created: 2026-04-22

DROP VIEW IF EXISTS messages_with_names;

CREATE VIEW messages_with_names AS
SELECT
    m.id,
    m.chat_jid,
    m.sender_jid,

    -- Get sender's current push name (WhatsApp display name)
    COALESCE(p.push_name, '') as sender_push_name,

    -- Get sender's current contact name (saved contact)
    COALESCE(c_sender.contact_name, '') as sender_contact_name,

    -- Get chat name (for display)
    COALESCE(
        c_chat.contact_name,  -- Saved contact name for DMs
        c_chat.push_name,     -- Push name for DMs or group name for groups
        m.chat_jid            -- Fallback to JID
    ) as chat_name,

    -- Original message fields
    m.text,
    m.timestamp,
    m.is_from_me,
    m.message_type,
    m.created_at,

    -- Media metadata fields (nullable)
    media.file_path as media_file_path,
    media.file_name as media_file_name,
    media.file_size as media_file_size,
    media.mime_type as media_mime_type,
    media.width as media_width,
    media.height as media_height,
    media.duration as media_duration,
    media.download_status as media_download_status,
    media.download_timestamp as media_download_timestamp,
    media.download_error as media_download_error,

    -- Phase 5 additive columns (migration 007) — appended so existing sqlc
    -- query column order (id … media_download_error) is preserved.
    m.quoted_message_id,
    m.is_view_once,
    m.is_ephemeral,
    m.ephemeral_expiration,
    m.deleted_at
FROM messages m
LEFT JOIN push_names p ON m.sender_jid = p.jid
LEFT JOIN chats c_sender ON m.sender_jid = c_sender.jid
LEFT JOIN chats c_chat ON m.chat_jid = c_chat.jid
LEFT JOIN media_metadata media ON m.id = media.message_id;
