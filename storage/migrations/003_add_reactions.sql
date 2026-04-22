-- Migration: 003_add_reactions
-- Description: reactions table for message reactions (MSG-03)
-- Previous: 002
-- Version: 003
-- Created: 2026-04-22

-- No FK to messages(id): reactions may arrive before their target message is
-- stored (orphan mutation path — see MSG-13 / pending_mutations). Orphan rows
-- are kept until the target lands (pending_mutations drain) and only then
-- surfaced through the reactions table.
CREATE TABLE IF NOT EXISTS reactions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    target_message_id TEXT NOT NULL,
    chat_jid TEXT NOT NULL,
    sender_jid TEXT NOT NULL,
    emoji TEXT NOT NULL,
    timestamp INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    UNIQUE (target_message_id, sender_jid)
);

CREATE INDEX IF NOT EXISTS idx_reactions_message ON reactions(target_message_id);
CREATE INDEX IF NOT EXISTS idx_reactions_sender ON reactions(sender_jid);
