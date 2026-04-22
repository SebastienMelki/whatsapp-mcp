package whatsmeowadapter

import "whatsapp-mcp/whatsapp"

// Compile-time assertion that *Adapter satisfies whatsapp.WhatsAppClient.
// This is the authoritative interface-satisfaction check for Plan 03.
var _ whatsapp.WhatsAppClient = (*Adapter)(nil)
