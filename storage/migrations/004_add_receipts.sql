-- Migration: 004_add_receipts
-- Description: receipts table for delivered/read/played receipts (EVENT-01)
-- Previous: 003
-- Version: 004
-- Created: 2026-04-22

-- No FK to messages(id): receipts may arrive before the target message is
-- stored (out-of-order streams). Unique (message_id, recipient_jid, receipt_type)
-- ensures idempotent upserts per receipt kind.
CREATE TABLE IF NOT EXISTS receipts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id TEXT NOT NULL,
    chat_jid TEXT NOT NULL,
    recipient_jid TEXT NOT NULL,
    receipt_type TEXT NOT NULL,  -- "delivered" | "read" | "played" | "read-self"
    received_at INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    UNIQUE (message_id, recipient_jid, receipt_type)
);

CREATE INDEX IF NOT EXISTS idx_receipts_message ON receipts(message_id);
CREATE INDEX IF NOT EXISTS idx_receipts_chat ON receipts(chat_jid);
