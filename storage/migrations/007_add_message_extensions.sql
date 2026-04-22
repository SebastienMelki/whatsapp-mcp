-- Migration: 007_add_message_extensions
-- Description: extend messages with edit/quote/view-once/ephemeral/location/vcard + edit_history + poll_votes tables (MSG-01, MSG-02, MSG-04, MSG-06, MSG-07, MSG-08, MSG-09)
-- Previous: 006
-- Version: 007
-- Created: 2026-04-22

-- New columns on messages (additive; existing rows get NULL / DEFAULT values).
ALTER TABLE messages ADD COLUMN quoted_message_id TEXT;
ALTER TABLE messages ADD COLUMN is_view_once BOOLEAN DEFAULT FALSE;
ALTER TABLE messages ADD COLUMN is_ephemeral BOOLEAN DEFAULT FALSE;
ALTER TABLE messages ADD COLUMN ephemeral_expiration INTEGER;
ALTER TABLE messages ADD COLUMN deleted_at INTEGER;
ALTER TABLE messages ADD COLUMN vcard_content TEXT;
ALTER TABLE messages ADD COLUMN location_lat REAL;
ALTER TABLE messages ADD COLUMN location_lng REAL;
ALTER TABLE messages ADD COLUMN location_name TEXT;
ALTER TABLE messages ADD COLUMN location_address TEXT;

-- Edit timeline (D-05). No FK: edit events may arrive before target message.
CREATE TABLE IF NOT EXISTS edit_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id TEXT NOT NULL,
    edited_at INTEGER NOT NULL,
    old_content TEXT,
    new_content TEXT,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_edit_history_message ON edit_history(message_id, edited_at DESC);

-- Poll votes (D-11). No FK: votes may arrive before poll-creation message is stored.
CREATE TABLE IF NOT EXISTS poll_votes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    poll_message_id TEXT NOT NULL,
    voter_jid TEXT NOT NULL,
    selected_indices TEXT NOT NULL,  -- JSON array of plaintext option indices
    voted_at INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    UNIQUE (poll_message_id, voter_jid)
);

CREATE INDEX IF NOT EXISTS idx_poll_votes_poll ON poll_votes(poll_message_id);
