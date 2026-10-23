package larptest

import (
	"os"
	"testing"
)

// CIEnv is the environment variable that marks a CI run. CI provides every optional tool
// the tests use (git, the go command, a POSIX shell), so a test that would skip for lack
// of one fails there instead.
const CIEnv = "LARP_CI"

// SkipMissing skips t because something it needs is not available on this machine, or
// fails it when CIEnv is set, so a missing tool cannot silently hide tests in CI.
func SkipMissing(t testing.TB, reason string) {
	t.Helper()
	if os.Getenv(CIEnv) != "" {
		t.Fatalf("%s (required when %s is set)", reason, CIEnv)
	}
	t.Skip(reason)
}
