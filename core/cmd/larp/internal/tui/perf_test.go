package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

// longSession is a TUI with n exchanges in its transcript, every block rendered once.
func longSession(tb testing.TB, n int) *tuiModel {
	tb.Helper()
	rt := newRuntime(tb, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	tb.Cleanup(m.close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	for i := range n {
		m.appendUser(fmt.Sprintf("question %d: why does the parser drop the last token?", i), 0)
		m.appendAssistantMarkdown(fmt.Sprintf("Answer %d. The loop stops **one early**:\n\n```go\nfor i := 0; i < len(toks)-1; i++ {\n\temit(toks[i])\n}\n```\n\nUse `i < len(toks)` instead.", i))
	}
	m.refresh()
	return m
}

// BenchmarkStreamFrame: one frame while a reply streams at the end of a 2,000-message session.
func BenchmarkStreamFrame(b *testing.B) {
	m := longSession(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if m.stream.Len() > 4<<10 { // a reply of a few KB, as a real one streams
			m.stream.Reset()
		}
		fmt.Fprintf(&m.stream, "word%d ", i)
		m.streamOut.at = time.Time{} // measure the render the throttle would skip
		m.refresh()
		_ = m.View()
	}
}

// BenchmarkResize: re-wrapping a 2,000-message session for a new width.
func BenchmarkResize(b *testing.B) {
	m := longSession(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		m.Update(tea.WindowSizeMsg{Width: 100 + i%2*20, Height: 40})
	}
}

// TestLongSessionBudget: with 2,000 messages, a streaming frame stays well under a frame's time.
// Timing is not checked under -race or -short.
func TestLongSessionBudget(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing budget")
	}
	m := longSession(t, 1000)
	m.stream.WriteString(strings.Repeat("streaming words ", 100))
	start := time.Now()
	const frames = 20
	for i := range frames {
		fmt.Fprintf(&m.stream, "w%d ", i)
		m.streamOut.at = time.Time{}
		m.refresh()
		_ = m.View()
	}
	if per := time.Since(start) / frames; per > 25*time.Millisecond {
		t.Errorf("a streaming frame takes %v with 2,000 messages; budget 25ms", per)
	}
	// Scrolling costs the visible lines only.
	start = time.Now()
	for range 200 {
		m.Update(wheel(true))
		_ = m.View()
	}
	if per := time.Since(start) / 200; per > 5*time.Millisecond {
		t.Errorf("a wheel step takes %v with 2,000 messages; budget 5ms", per)
	}
}

func TestStreamThrottleAndResizeSettle(t *testing.T) {
	m := longSession(t, 200) // 400 messages: past the resize debounce
	m.stream.WriteString("first words")
	m.refresh()
	first := m.streamOut.out
	m.stream.WriteString(" and more")
	m.refresh() // within streamEvery: the last rendering is reused, marked stale
	if m.streamOut.out != first || !m.streamOut.stale {
		t.Fatal("not throttled")
	}
	cmd := m.streamTickCmd()
	if cmd == nil || m.streamTickCmd() != nil {
		t.Fatal("no tick, or a second one")
	}
	m.Update(streamTickMsg{})
	if !strings.Contains(plain(m.view.View()), "and more") {
		t.Errorf("the tick did not render the rest:\n%s", plain(m.view.View()))
	}

	// A resize of a long session waits to settle; the newest one renders.
	_, cmd = m.Update(tea.WindowSizeMsg{Width: 90, Height: 40})
	if cmd == nil {
		t.Fatal("a long session's resize did not wait")
	}
	for _, l := range strings.Split(m.view.View(), "\n") {
		if w := len([]rune(plain(l))); w > 90 {
			t.Fatalf("a line of %d before the resize settled", w)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 40})
	m.Update(resizedMsg(m.resizeGen - 1)) // stale: ignored
	if m.blocks[1].width == 70 {
		t.Error("a superseded resize rendered")
	}
	m.Update(resizedMsg(m.resizeGen))
	if m.blocks[1].width != 70 {
		t.Errorf("the settled resize did not render: %d", m.blocks[1].width)
	}
}

// BenchmarkWheel: one wheel step through a 2,000-message session.
func BenchmarkWheel(b *testing.B) {
	m := longSession(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		m.Update(wheel(i%2 == 0))
		_ = m.View()
	}
}
