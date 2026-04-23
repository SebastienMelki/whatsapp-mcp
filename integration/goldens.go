//go:build integration

package integration

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"whatsapp-mcp/integration/harness"

	"github.com/stretchr/testify/require"
)

// update is the stdlib-convention -update flag (see `go help testflag`).
// When set, AssertGolden overwrites the on-disk file with the normalized
// output rather than comparing. Regenerate goldens via:
//
//	go test -tags integration -update ./integration/...
//
// and audit the resulting diff before committing.
var update = flag.Bool("update", false, "rewrite golden files from current output")

// AssertGolden compares got (after running harness.Normalize against fx) to
// the contents of path. When -update is passed, writes normalized to path
// and returns early. The caller supplies the full relative path, by
// convention integration/testdata/<category>/<scenario>.json.
//
// Uses require.Equal so a mismatch aborts the current subtest — goldens are
// byte-exact, partial matches would hide payload drift.
func AssertGolden(t *testing.T, path string, got []byte, fx harness.FixtureConfig) {
	t.Helper()
	normalized := harness.Normalize(got, fx)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir golden dir %s: %v", filepath.Dir(path), err)
		}
		require.NoError(t, os.WriteFile(path, normalized, 0o644),
			"write golden %s", path)
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "read golden %s (run with -update to create)", path)
	require.Equal(t, string(want), string(normalized),
		"golden %s diverged; re-run with -update after auditing the diff", path)
}
