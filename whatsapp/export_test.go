package whatsapp

// Test-only re-exports for the external whatsapp_test package.
//
// This file is only compiled under `go test`, keeping the production
// whatsapp package free of exported test hooks while letting external
// tests (package whatsapp_test) exercise otherwise-unexported helpers
// without loosening their access for production callers.
var DownloadWithPool = downloadWithPool
