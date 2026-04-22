-- Migration: 005_add_call_log
-- Description: call_log table for WhatsApp call events (EVENT-05)
-- Previous: 004
-- Version: 005
-- Created: 2026-04-22

CREATE TABLE IF NOT EXISTS call_log (
    call_id TEXT PRIMARY KEY,
    chat_jid TEXT NOT NULL,
    caller_jid TEXT NOT NULL,
    event_type TEXT NOT NULL,  -- "offer" | "accept" | "terminate" | "reject" | "offer_notice" | "relay_latency"
    reason TEXT,
    timestamp INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_call_log_chat ON call_log(chat_jid);
CREATE INDEX IF NOT EXISTS idx_call_log_timestamp ON call_log(timestamp DESC);
