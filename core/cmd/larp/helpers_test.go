package main

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"go.uber.org/goleak"
)

// plain strips styling, so tests can look for text that the renderers colour word by word.
func plain(s string) string { return ansi.Strip(s) }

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
