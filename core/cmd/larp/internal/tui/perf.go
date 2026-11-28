package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Long sessions (TUI-015): finished blocks render once per width (transcript.go), the transcript
// view costs only its visible lines (scroller.go), the streaming text renders at most every
// streamEvery, and a long session re-renders after a resize only once the window settles.

// streamEvery is how often, at most, the streaming text is rendered as markdown.
const streamEvery = 50 * time.Millisecond

// resizeDebounceBlocks is the transcript size from which a resize waits to settle.
const resizeDebounceBlocks = 300

// resizeSettle is how long the window must keep its size before a long session re-renders.
const resizeSettle = 80 * time.Millisecond

// streamRender is the streaming text's last rendering.
type streamRender struct {
	n, width int // the stream's length and the width it was rendered at
	out      string
	at       time.Time
	stale    bool // the stream grew since; a tick will render it
}

type (
	streamTickMsg struct{}
	resizedMsg    int
)

// streamRendered renders the streaming text, or, within streamEvery of the last rendering, reuses
// it and marks it stale so that a tick renders the rest.
func (m *tuiModel) streamRendered() string {
	c := &m.streamOut
	switch {
	case c.n == m.stream.Len() && c.width == m.width:
		return c.out
	case c.n > 0 && c.n < m.stream.Len() && c.width == m.width && time.Since(c.at) < streamEvery:
		c.stale = true
		return c.out
	}
	*c = streamRender{
		n: m.stream.Len(), width: m.width, at: time.Now(),
		out: m.markdown(m.stream.String(), len(m.codeBlocks)+1)(m.width),
	}
	return c.out
}

// streamTickCmd schedules a render of stale streaming text, unless one is on its way.
func (m *tuiModel) streamTickCmd() tea.Cmd {
	if !m.streamOut.stale || m.streamTick {
		return nil
	}
	m.streamTick = true
	m.streamOut.stale = false
	m.streamOut.at = time.Time{} // the tick renders whatever has arrived
	return tea.Tick(streamEvery, func(time.Time) tea.Msg { return streamTickMsg{} })
}
