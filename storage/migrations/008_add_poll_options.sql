-- Migration: 008_add_poll_options
-- Description: poll_options table (MSG-04, D-11) matches encrypted poll votes
--              back to option indices via option_hash = SHA-256(option_name).
-- Previous: 007
-- Version: 008
-- Created: 2026-04-22

-- No FK on poll_message_id: option rows can in principle be inserted before
-- the messages row is committed (follows the MSG-13 precedent set by
-- poll_votes / reactions). The UNIQUE constraint keeps option indices stable
-- so repeated poll-creation deliveries are idempotent.
CREATE TABLE IF NOT EXISTS poll_options (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    poll_message_id TEXT NOT NULL,
    option_index INTEGER NOT NULL,
    option_name TEXT NOT NULL,
    option_hash BLOB NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    UNIQUE (poll_message_id, option_index)
);

CREATE INDEX IF NOT EXISTS idx_poll_options_poll ON poll_options(poll_message_id);
CREATE INDEX IF NOT EXISTS idx_poll_options_hash ON poll_options(option_hash);
