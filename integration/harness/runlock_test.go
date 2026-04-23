package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunLock_AcquireAndRelease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".runlock")

	lock, err := Acquire(path, false)
	require.NoError(t, err)
	require.NotNil(t, lock)

	// Marker file exists with pid/started_at content.
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	content := string(data)
	assert.Contains(t, content, "pid=")
	assert.Contains(t, content, "started_at=")

	// Release removes the marker.
	require.NoError(t, lock.Release())
	_, err = os.Stat(path)
	assert.True(t, os.IsNotExist(err), "marker should be deleted after Release")
}

func TestRunLock_StaleRefusesWithoutOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".runlock")

	// Simulate a leftover marker.
	require.NoError(t, os.WriteFile(path, []byte("pid=42 started_at=2026-04-23T00:00:00Z"), 0o600))

	_, err := Acquire(path, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stale run-lock")
	assert.Contains(t, err.Error(), "WAMCP_INTEG_ALLOW_RESTART")
}

func TestRunLock_AllowRestartOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".runlock")

	require.NoError(t, os.WriteFile(path, []byte("pid=42 started_at=old"), 0o600))

	lock, err := Acquire(path, true)
	require.NoError(t, err)
	require.NotNil(t, lock)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	// The overwritten content must carry the current process PID, not 42.
	assert.Contains(t, string(data), "pid=")
	assert.NotContains(t, string(data), "pid=42 started_at=old")

	require.NoError(t, lock.Release())
}

func TestRunLock_AcquireInUnwritableDirErrors(t *testing.T) {
	// Non-existent directory — Acquire should surface the os.Create error.
	path := filepath.Join(t.TempDir(), "does-not-exist", ".runlock")
	_, err := Acquire(path, false)
	require.Error(t, err)
}
