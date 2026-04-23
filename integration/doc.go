//go:build integration

// Package integration contains the real-WhatsApp integration suite.
//
// Every file in this package (except files under integration/harness/
// with *_test.go suffix) is gated behind the `integration` build tag.
// Run the suite with:
//
//	go test -tags integration ./integration/...
//
// The suite requires a logged-in WhatsApp session, a second JID supplied
// via the WAMCP_INTEG_SECOND_JID environment variable (per D-05), and
// fixtures seeded by integration/cmd/bootstrap (per D-04).
package integration
