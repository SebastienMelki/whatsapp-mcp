package whatsapptest

import "whatsapp-mcp/whatsapp"

// Compile-time assertion that *MockWhatsAppClient satisfies the domain interface.
var _ whatsapp.WhatsAppClient = (*MockWhatsAppClient)(nil)
