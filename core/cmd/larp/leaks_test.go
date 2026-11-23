package main

import (
	"testing"

	"go.uber.org/goleak"
)

// verifyNoLeaks is goleak.VerifyNone, less two library timers that stop on their own: fasthttp's
// idle-connection cleaners (TestRealModelIsResolved opens Bifrost in this package) and regexp2's
// timeout clock (chroma highlights code blocks with it).
func verifyNoLeaks(t *testing.T) {
	t.Helper()
	goleak.VerifyNone(t,
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*Client).mCleaner"),
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*HostClient).connsCleaner"),
		goleak.IgnoreAnyFunction("github.com/dlclark/regexp2.runClock"))
}
