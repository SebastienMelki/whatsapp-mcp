package webhook

import (
	"os"
	"testing"
)

// TestMain is retained as a package-wide hook even though the allow-private
// flag now flows through Config.AllowPrivateTargets (plan 04-06) rather than
// an env var. Individual tests set AllowPrivateTargets: true on their Config
// literals. This file remains in case future package-wide setup is needed.
func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
