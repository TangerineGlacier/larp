package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestTranscriptRewrapsOnResize(t *testing.T) {
	defer verifyNoLeaks(t)
	words := strings.Repeat("wrapping words keep their order ", 12) + "FIN"
	code := "```go\nvar x = \"" + strings.Repeat("0123456789", 14) + "\"\n```"
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{"path":"`+strings.Repeat("deep/", 30)+`"}`).Build(),
		larptest.Turn().Text("Reply: "+words+"\n\n"+code).Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	submit(m, "Question: "+words)
	drainRun(t, m)
	m.appendInfo("Note: " + words)
	m.appendError("error", "Failure: "+words)
	m.refresh()

	// fits checks every line of the frame against the window, and the frame's height.
	fits := func(width, height int) []string {
		t.Helper()
		content := plain(m.View().Content)
		lines := strings.Split(content, "\n")
		if len(lines) > height {
			t.Errorf("width %d: %d lines in a %d-line window", width, len(lines), height)
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("width %d: line %d is %d wide: %q", width, i, w, l)
			}
		}
		return lines
	}
	// rows counts the transcript rows a block's text takes, by its first and last words.
	rows := func(lines []string, first, last string) int {
		start, end := -1, -1
		for i, l := range lines {
			if start < 0 && strings.Contains(l, first) {
				start = i
			}
			if start >= 0 && strings.Contains(l, last) {
				end = i
				break
			}
		}
		if start < 0 || end < 0 {
			t.Fatalf("%q … %q not found in:\n%s", first, last, strings.Join(lines, "\n"))
		}
		return end - start + 1
	}

	// Tall enough that the whole transcript is on screen.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 200})
	wide := fits(120, 200)
	wideUser := rows(wide, "Question:", "FIN")

	m.Update(tea.WindowSizeMsg{Width: 40, Height: 200})
	narrow := fits(40, 200)
	narrowUser := rows(narrow, "Question:", "FIN")
	if narrowUser <= wideUser {
		t.Errorf("the user message did not re-wrap: %d rows at 120, %d at 40", wideUser, narrowUser)
	}
	for _, first := range []string{"Note:", "Failure:", "Reply:"} {
		if rows(narrow, first, "FIN") < 3 {
			t.Errorf("%s not wrapped at 40 columns", first)
		}
	}
	// The long code line is wrapped by the viewport instead of being cut off.
	if !strings.Contains(strings.Join(narrow, ""), "0123456789") {
		t.Error("code line lost")
	}

	// Back to wide: the blocks re-render for the width, not stay wrapped at 40.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 200})
	again := fits(120, 200)
	if got := rows(again, "Question:", "FIN"); got != wideUser {
		t.Errorf("after widening the user message takes %d rows, want %d", got, wideUser)
	}

	// A small window: still nothing outside it.
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 15})
	fits(30, 15)
}

func TestBlockCachePerWidth(t *testing.T) {
	calls := 0
	b := &block{render: func(w int) string { calls++; return strings.Repeat("x", w) }}
	first := b.view(5)
	second := b.view(5) // from the cache
	if first != "xxxxx" || second != first || calls != 1 {
		t.Errorf("not cached: %d renders", calls)
	}
	if b.view(3) != "xxx" || calls != 2 {
		t.Errorf("not re-rendered for a new width: %d", calls)
	}
	b.set(func(int) string { return "new" })
	if b.view(3) != "new" {
		t.Error("set did not invalidate the cache")
	}
}
