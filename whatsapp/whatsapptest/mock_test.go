package whatsapptest

// The compile-time interface assertion now lives in mock.go (Phase 6.1 Plan 03)
// so that any change to whatsapp.WhatsAppClient breaks the build of the
// whatsapptest package itself, not only of its tests.

