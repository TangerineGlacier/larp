package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestCompactArgs(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		width int
		want  string
	}{
		{`{"path":"."}`, 40, "path=."},
		{`{"pattern":"*.go","limit":5}`, 40, "limit=5 pattern=*.go"},
		{`{"command":"echo a\n  echo b"}`, 40, "command=echo a echo b"},
		{`{"content":"0123456789"}`, 10, "content=0…"},
		{`"bare"`, 40, `"bare"`},
		{``, 40, ""},
	} {
		if got := compactArgs(json.RawMessage(tc.raw), tc.width); got != tc.want {
			t.Errorf("compactArgs(%s, %d) = %q, want %q", tc.raw, tc.width, got, tc.want)
		}
	}
}

func TestShortTokens(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 950: "950", 2130: "2.1k", 1_300_000: "1.3M"} {
		if got := shortTokens(n); got != want {
			t.Errorf("shortTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestStatusBarFitsWidth(t *testing.T) {
	hints := keyHints("enter", "send", "^c", "quit")
	bar := statusBar("READY", colOK, "completed · 1 turns", hints, 80)
	if w := lipgloss.Width(bar); w != 79 || !strings.Contains(bar, "READY") || !strings.Contains(bar, "quit") {
		t.Errorf("width %d: %q", w, bar)
	}
	// Too narrow for the hints: they are dropped, not wrapped.
	if narrow := statusBar("READY", colOK, "completed · 1 turns", hints, 30); strings.Contains(narrow, "quit") {
		t.Errorf("narrow bar kept the hints: %q", narrow)
	}
}

func TestRenderUserWraps(t *testing.T) {
	out := renderUser(strings.Repeat("word ", 20), 0, 30)
	lines := strings.Split(out, "\n")
	if len(lines) < 3 || !strings.Contains(lines[0], "you") {
		t.Fatalf("%q", out)
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 30 {
			t.Errorf("line %q is %d wide", l, w)
		}
	}
}
