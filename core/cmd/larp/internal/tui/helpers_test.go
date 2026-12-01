package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/permission"

	"github.com/charmbracelet/x/ansi"
	"go.uber.org/goleak"
)

// Tests do not depend on the local model servers this machine runs (llama.cpp, LM Studio,
// Ollama): discovery is off unless a test turns it on.
func init() { _ = os.Setenv("LARP_NO_LOCAL_DISCOVERY", "1") }

// plain strips styling, so tests can look for text that the renderers colour word by word.
func plain(s string) string { return ansi.Strip(s) }

// unwrapped is plain without whitespace and the info bar "│", so a long path that the transcript
// wrapped over several rows can be looked for as one string.
func unwrapped(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '│' {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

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

// newRuntime assembles an interactive runtime on p in a temporary home and directory, with the
// session in memory. Its permission mode is off unless mode says otherwise.
func newRuntime(t testing.TB, p contract.Provider, mode permission.Mode) *app.Runtime {
	t.Helper()
	if mode == "" {
		mode = permission.ModeOff
	}
	rt, err := app.Open(context.Background(), app.Config{
		Home: t.TempDir(), CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true, PermissionMode: string(mode),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	return rt
}
