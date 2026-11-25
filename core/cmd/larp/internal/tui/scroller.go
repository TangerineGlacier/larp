package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// scroller is the transcript's view: lines that already fit the width, scrolled vertically. It
// replaces bubbles' viewport, which measured the width of every line whenever its content was
// set (for horizontal scrolling the transcript never uses): with a long session, every frame
// cost time in proportion to the whole transcript (TUI-015). A frame here costs the visible lines.
type scroller struct {
	lines  []string
	off    int // the first visible line
	width  int
	height int
}

// wheelStep is how many lines one wheel notch scrolls.
const wheelStep = 3

func newTranscriptView() scroller { return scroller{width: 80, height: 20} }

// SetWidth sets the width the visible lines are clipped to.
func (s *scroller) SetWidth(w int) { s.width = w }

// SetHeight sets how many lines show.
func (s *scroller) SetHeight(h int) { s.height = max(h, 1); s.clamp() }

// Height is how many lines show.
func (s scroller) Height() int { return s.height }

// SetContentLines replaces the lines; the offset stays (clamped to the new end).
func (s *scroller) SetContentLines(lines []string) {
	s.lines = lines
	s.clamp()
}

// SetContent replaces the content with s's lines.
func (s *scroller) SetContent(content string) { s.SetContentLines(strings.Split(content, "\n")) }

// TotalLineCount is how many lines there are.
func (s scroller) TotalLineCount() int { return len(s.lines) }

// YOffset is the first visible line.
func (s scroller) YOffset() int { return s.off }

// SetYOffset scrolls to line n (clamped).
func (s *scroller) SetYOffset(n int) { s.off = n; s.clamp() }

func (s scroller) maxOff() int { return max(len(s.lines)-s.height, 0) }

func (s *scroller) clamp() { s.off = min(max(s.off, 0), s.maxOff()) }

// AtBottom reports whether the last line is in view.
func (s scroller) AtBottom() bool { return s.off >= s.maxOff() }

// GotoBottom scrolls to the last line.
func (s *scroller) GotoBottom() { s.off = s.maxOff() }

// ScrollPercent is how far down the view is, from 0 to 1.
func (s scroller) ScrollPercent() float64 {
	if m := s.maxOff(); m > 0 {
		return float64(s.off) / float64(m)
	}
	return 1
}

// View draws the visible lines, padded to the height.
func (s scroller) View() string {
	end := min(s.off+s.height, len(s.lines))
	out := make([]string, 0, s.height)
	for _, l := range s.lines[min(s.off, end):end] {
		if s.width > 0 && len(l) > s.width && ansi.StringWidth(l) > s.width {
			l = ansi.Truncate(l, s.width, "") // a long session's lines before a resize settles
		}
		out = append(out, l)
	}
	for len(out) < s.height {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// Update scrolls for the wheel and for pgup and pgdown.
func (s scroller) Update(msg tea.Msg) (scroller, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			s.SetYOffset(s.off - wheelStep)
		case tea.MouseWheelDown:
			s.SetYOffset(s.off + wheelStep)
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "pgup":
			s.SetYOffset(s.off - s.height)
		case "pgdown":
			s.SetYOffset(s.off + s.height)
		}
	}
	return s, nil
}
