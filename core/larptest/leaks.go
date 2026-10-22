package larptest

import (
	"testing"

	"go.uber.org/goleak"
)

// VerifyNoLeaks runs the package's tests and then fails the run if any goroutine is still
// alive. Call it from TestMain in every package that starts goroutines:
//
//	func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }
func VerifyNoLeaks(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// CheckNoLeaks fails t if goroutines started during the test are still running when it
// ends. Use it in tests that must be leak-free individually, such as abort tests.
func CheckNoLeaks(t testing.TB) {
	t.Helper()
	ignore := goleak.IgnoreCurrent()
	t.Cleanup(func() { goleak.VerifyNone(t, ignore) })
}
