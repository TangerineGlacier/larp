package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestSplashUntilTheFirstMessage(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(larptest.Turn().Text("hello back").Build()), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	view := plain(m.View().Content)
	if !m.showSplash() || !strings.Contains(view, logo[0][:10]) || !strings.Contains(view, "a coding agent for your terminal") {
		t.Fatalf("no start screen:\n%s", view)
	}
	// Centred: the logo's first line starts near the middle.
	for _, l := range strings.Split(view, "\n") {
		if i := strings.Index(l, "██╗      █████╗"); i >= 0 {
			if pad := len([]rune(l[:i])); pad < 30 || pad > 40 {
				t.Errorf("logo not centred: %d columns in", pad)
			}
		}
	}
	// Long notes (/help) take the whole transcript area.
	submit(m, "/help")
	if m.showSplash() || !strings.Contains(plain(m.View().Content), "Commands") {
		t.Error("/help stayed squeezed under the logo")
	}
	m.blocks = nil
	m.refresh()
	// A picker covers it.
	m.openModelPicker("")
	if m.showSplash() {
		t.Error("start screen under a picker")
	}
	m.closePicker()

	submit(m, "hi")
	drainRun(t, m)
	if m.showSplash() || strings.Contains(plain(m.View().Content), logo[0][:10]) {
		t.Error("start screen after a message")
	}
	// A new session starts on it again.
	submit(m, "/new")
	if !m.showSplash() || !strings.Contains(plain(m.View().Content), "New session.") {
		t.Errorf("/new: splash %v\n%s", m.showSplash(), plain(m.View().Content))
	}
}

func TestSplashFitsAndKeepsNotes(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.appendInfo("A note from larp that is long enough to wrap onto a second line in a narrow window.")
	for _, size := range [][2]int{{100, 30}, {60, 20}, {40, 14}, {24, 10}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := plain(m.View().Content)
		if !strings.Contains(view, "A note from larp") {
			t.Errorf("%v: note missing:\n%s", size, view)
		}
		for _, l := range strings.Split(view, "\n") {
			if w := len([]rune(l)); w > size[0] {
				t.Errorf("%v: line of %d: %q", size, w, l)
			}
		}
		big := strings.Contains(view, "██╗")
		if want := size[0] >= 36 && size[1] >= 20; big != want {
			t.Errorf("%v: big logo %v, want %v", size, big, want)
		}
	}
	// The wrapped note's lines start in the same column.
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	var cols []int
	for _, l := range strings.Split(plain(m.View().Content), "\n") {
		if i := strings.Index(l, "│ "); i >= 0 && !strings.HasPrefix(strings.TrimSpace(l), "│ ❯") {
			cols = append(cols, len([]rune(l[:i])))
		}
	}
	for _, c := range cols {
		if c != cols[0] {
			t.Errorf("note lines not aligned: %v", cols)
			break
		}
	}
	// The gradient: the logo's first and last columns differ in colour.
	if lines := strings.Split(renderLogo(), "\n"); !strings.Contains(lines[0], "203;166;247") && !strings.Contains(lines[0], "CBA6F7") {
		t.Errorf("logo does not start in mauve: %q", lines[0][:40])
	}
}
