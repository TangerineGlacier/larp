package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func wheel(up bool) tea.MouseWheelMsg {
	b := tea.MouseWheelDown
	if up {
		b = tea.MouseWheelUp
	}
	return tea.MouseWheelMsg{Button: b}
}

func TestScrollStaysInsideTheWindow(t *testing.T) {
	defer verifyNoLeaks(t)
	long := strings.Repeat("a long reply line\n\n", 60)
	p := larptest.NewMockProvider(larptest.Turn().Text(long).Build(), larptest.Turn().Text("short").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	const height = 24
	m.Update(tea.WindowSizeMsg{Width: 80, Height: height})

	// The TUI draws in the alternate screen and takes the mouse, so the wheel never reaches the
	// terminal's scrollback.
	v := m.View()
	if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("AltScreen %v, MouseMode %v", v.AltScreen, v.MouseMode)
	}

	submit(m, "tell me a lot")
	drainRun(t, m)
	if !m.view.AtBottom() {
		t.Fatal("not following the end after a run")
	}

	// The frame never has more lines than the window, in any state.
	check := func(state string) {
		t.Helper()
		content := m.View().Content
		if n := strings.Count(content, "\n") + 1; n > height {
			t.Errorf("%s: %d lines in a %d-line window", state, n, height)
		}
		for i, line := range strings.Split(content, "\n") {
			if w := lipgloss.Width(line); w > 80 {
				t.Errorf("%s: line %d is %d columns wide in an 80-column window: %q", state, i, w, plain(line))
			}
		}
	}
	check("idle")
	typeText(m, "/")
	check("completion menu")
	m.Update(press("esc"))
	m.editor.setValue("one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten")
	m.refresh()
	check("tall editor")
	m.editor.setValue("")
	m.layout()

	// The wheel scrolls the transcript up, and new output does not pull it back down.
	top := m.view.YOffset()
	m.Update(wheel(true))
	m.Update(wheel(true))
	if m.view.YOffset() >= top || m.view.AtBottom() {
		t.Fatalf("wheel up did not scroll: offset %d → %d", top, m.view.YOffset())
	}
	if !strings.Contains(plain(m.View().Content), "scrolled up") {
		t.Error("no hint that the view is scrolled up")
	}
	m.status = strings.Repeat("a very long status ", 10)
	check("scrolled, long status")
	scrolled := m.view.YOffset()
	m.appendInfo("something new")
	m.refresh()
	if m.view.YOffset() != scrolled {
		t.Errorf("new output moved the view: %d → %d", scrolled, m.view.YOffset())
	}
	for i := 0; i < 50 && !m.view.AtBottom(); i++ {
		m.Update(wheel(false))
	}
	if !m.view.AtBottom() {
		t.Error("wheel down did not get back to the end")
	}

	// Sending something jumps back to the end.
	m.Update(wheel(true))
	submit(m, "more")
	drainRun(t, m)
	if !m.view.AtBottom() || !strings.Contains(plain(m.View().Content), "short") {
		t.Error("sending did not return to the end")
	}
	check("after the second run")

	// With a picker open, the wheel moves through it instead.
	submit(m, "/model")
	before := m.picker.cursor
	m.Update(wheel(false))
	if m.picker.cursor != before+1 {
		t.Errorf("wheel in the picker: cursor %d → %d", before, m.picker.cursor)
	}
	m.Update(wheel(true))
	m.Update(tea.MouseClickMsg{})
	check("picker")
	if m.picker.cursor != before {
		t.Errorf("wheel up in the picker: %d", m.picker.cursor)
	}
}

// /mouse off gives the mouse back to the terminal, so text can be selected and copied; /mouse
// turns the wheel back on (ISSUES.md #5).
func TestMouseCommandTogglesMouseCapture(t *testing.T) {
	defer verifyNoLeaks(t)
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode %v at start", m.View().MouseMode)
	}
	submit(m, "/mouse off")
	if m.View().MouseMode != tea.MouseModeNone || !strings.Contains(plain(m.View().Content), "Mouse off") {
		t.Errorf("after /mouse off: %v\n%s", m.View().MouseMode, plain(m.View().Content))
	}
	submit(m, "/mouse") // toggles
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Errorf("after /mouse: %v", m.View().MouseMode)
	}
	submit(m, "/mouse off")
	submit(m, "/mouse on")
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Errorf("after /mouse on: %v", m.View().MouseMode)
	}
	submit(m, "/mouse sideways")
	if !strings.Contains(plain(m.View().Content), "usage: /mouse") {
		t.Errorf("no usage:\n%s", plain(m.View().Content))
	}
}
