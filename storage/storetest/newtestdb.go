// Package storetest provides shared test helpers for storage-layer packages.
//
// Per CLAUDE.md §Testing, storage tests run against a real in-memory SQLite
// instance with migrations applied — never a mocked DB. Both
// storage/messaging and storage/webhooks previously kept private copies of
// the same setup helper; this package centralises them so environment
// changes (for example a future PRAGMA foreign_keys = ON) are guaranteed
// to apply to every domain's tests.
package storetest

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	_ "modernc.org/sqlite" // register sqlite driver

	"whatsapp-mcp/storage"
)

// NewTestDB returns an in-memory SQLite *sql.DB with all production
// migrations applied. The returned DB is registered for cleanup via t.Cleanup
// so callers do not need to close it manually.
func NewTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err, "open in-memory sqlite")
	t.Cleanup(func() { _ = db.Close() })

	require.NoError(t, db.PingContext(t.Context()), "ping in-memory sqlite")

	migrator := storage.NewMigrator(db)
	require.NoError(t, migrator.Migrate(), "run migrations on in-memory sqlite")

	return db
}
