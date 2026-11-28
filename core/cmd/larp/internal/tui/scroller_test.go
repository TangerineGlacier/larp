package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestScroller(t *testing.T) {
	s := newTranscriptView()
	s.SetWidth(10)
	s.SetHeight(3)
	if !s.AtBottom() || s.ScrollPercent() != 1 || s.View() != "\n\n" {
		t.Errorf("empty: %q", s.View())
	}
	var lines []string
	for i := range 10 {
		lines = append(lines, strings.Repeat(string(rune('a'+i)), 3))
	}
	s.SetContentLines(lines)
	if s.TotalLineCount() != 10 || s.YOffset() != 0 || s.AtBottom() {
		t.Fatalf("content: offset %d", s.YOffset())
	}
	s.GotoBottom()
	if s.YOffset() != 7 || !s.AtBottom() || s.View() != "hhh\niii\njjj" {
		t.Errorf("bottom: %d %q", s.YOffset(), s.View())
	}
	s, _ = s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if s.YOffset() != 4 {
		t.Errorf("wheel up: %d", s.YOffset())
	}
	s, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if s.YOffset() != 1 {
		t.Errorf("pgup: %d", s.YOffset())
	}
	s, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if s.YOffset() != 0 || s.ScrollPercent() != 0 {
		t.Errorf("pgup at the top: %d", s.YOffset())
	}
	s, _ = s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	s, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if s.YOffset() != 6 {
		t.Errorf("down: %d", s.YOffset())
	}
	s.SetContentLines(lines[:5]) // shorter: the offset is clamped
	if s.YOffset() != 2 || !s.AtBottom() {
		t.Errorf("clamped: %d", s.YOffset())
	}
	s.SetContent("a very long line indeed\nb")
	if v := s.View(); strings.Split(v, "\n")[0] != "a very lon" {
		t.Errorf("not clipped to the width: %q", v)
	}
	s.SetHeight(0)
	if s.Height() != 1 {
		t.Errorf("height %d", s.Height())
	}
}

func TestFitLines(t *testing.T) {
	in := []string{"short", "a line that is far too long for ten"}
	out := fitLines(in, 10)
	if len(out) < 4 || out[0] != "short" {
		t.Errorf("fitLines: %q", out)
	}
	for _, l := range out {
		if len([]rune(l)) > 10 {
			t.Errorf("line %q", l)
		}
	}
	if got := fitLines([]string{"ok"}, 10); len(got) != 1 || got[0] != "ok" {
		t.Error("a fitting slice changed")
	}
}
