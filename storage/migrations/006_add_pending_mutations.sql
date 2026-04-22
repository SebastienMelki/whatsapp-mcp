-- Migration: 006_add_pending_mutations
-- Description: pending_mutations staging table for orphan edits/revokes/reactions/poll_votes (MSG-13)
-- Previous: 005
-- Version: 006
-- Created: 2026-04-22

-- Stages mutations whose target message has not yet been stored. Drained on
-- the fast path (each SaveMessage lookup) and the backstop path
-- (history-sync-complete). A TTL sweep (PurgeStalePendingMutations) removes
-- truly orphaned rows — default TTL 30 days, configurable via env.
CREATE TABLE IF NOT EXISTS pending_mutations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    mutation_type TEXT NOT NULL,       -- "edit" | "revoke" | "reaction" | "poll_vote"
    target_message_id TEXT NOT NULL,
    chat_jid TEXT NOT NULL,
    sender_jid TEXT NOT NULL,
    payload TEXT NOT NULL,             -- JSON blob describing the mutation details
    received_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,       -- received_at + TTL (unix seconds)
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_pending_mutations_target ON pending_mutations(target_message_id);
CREATE INDEX IF NOT EXISTS idx_pending_mutations_expires ON pending_mutations(expires_at);
