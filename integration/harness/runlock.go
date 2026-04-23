package harness

import (
	"fmt"
	"os"
	"time"
)

// RunLock is a filesystem-based guard against auto-restart abuse (D-03 #3).
// Acquire writes a marker file containing the current PID and start time.
// If the marker already exists, Acquire refuses unless the caller explicitly
// opts into overwrite via allowRestart=true — forcing the developer to
// audit whether a previous interrupted run left state worth inspecting.
//
// The escape-hatch env var WAMCP_INTEG_ALLOW_RESTART is named in the error
// message so callers discover it from a single failing test.
type RunLock struct {
	path string
	file *os.File
}

// Acquire claims the marker path. If the file already exists and allowRestart
// is false, it returns an error whose text includes the literal string
// "stale run-lock" and "WAMCP_INTEG_ALLOW_RESTART".
func Acquire(path string, allowRestart bool) (*RunLock, error) {
	if _, err := os.Stat(path); err == nil && !allowRestart {
		data, _ := os.ReadFile(path)
		return nil, fmt.Errorf("stale run-lock at %s (content=%q); "+
			"previous run may have been interrupted. Delete the file and re-run, "+
			"or set WAMCP_INTEG_ALLOW_RESTART=true to override", path, data)
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create run-lock at %s: %w", path, err)
	}
	if _, err := fmt.Fprintf(f, "pid=%d started_at=%s", os.Getpid(), time.Now().UTC().Format(time.RFC3339)); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write run-lock marker: %w", err)
	}
	return &RunLock{path: path, file: f}, nil
}

// Release closes and removes the marker file. Safe to call once; subsequent
// calls will return an os.Remove error.
func (r *RunLock) Release() error {
	if r.file != nil {
		_ = r.file.Close()
	}
	return os.Remove(r.path)
}
