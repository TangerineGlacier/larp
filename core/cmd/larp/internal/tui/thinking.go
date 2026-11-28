package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Thinking blocks (TUI-018): while the model reasons, its last lines stream dim and italic above
// the reply; when the message ends the reasoning collapses to one line, which ctrl+o or /expand
// open (TUI-019).

// thinkingPreviewLines is how many of the latest reasoning lines show while the model thinks.
const thinkingPreviewLines = 4

// thinking tracks the reasoning of the message being streamed.
type thinking struct {
	text  strings.Builder
	start time.Time // the first reasoning delta
	end   time.Time // the first text after it, or the message's end
}

func (t *thinking) reset() { t.text.Reset(); t.start, t.end = time.Time{}, time.Time{} }

// add records a reasoning delta.
func (t *thinking) add(delta string, now time.Time) {
	if t.start.IsZero() {
		t.start = now
	}
	t.text.WriteString(delta)
}

// stop marks the end of the reasoning (text began, or the message ended).
func (t *thinking) stop(now time.Time) {
	if !t.start.IsZero() && t.end.IsZero() {
		t.end = now
	}
}

// took is how long the model reasoned; 0 when unknown.
func (t *thinking) took() time.Duration {
	if t.start.IsZero() || t.end.IsZero() {
		return 0
	}
	return t.end.Sub(t.start)
}

// renderThinkingLive draws reasoning as it streams: a heading and its last few lines.
func renderThinkingLive(text string, width int) string {
	lines := wrapThinking(text, width)
	if len(lines) > thinkingPreviewLines {
		lines = lines[len(lines)-thinkingPreviewLines:]
	}
	return strings.Join(append([]string{"  " + tuiThinkHead.Render("✻ Thinking…")}, lines...), "\n")
}

// renderThinkingCollapsed draws finished reasoning as one line.
func renderThinkingCollapsed(b *contract.ThinkingBlock, took time.Duration, width int) string {
	head := thinkingHeading(b, took, "▸")
	if b.Redacted || strings.TrimSpace(b.Thinking) == "" {
		return "  " + tuiThinkHead.Render(head)
	}
	first := strings.TrimSpace(firstLine(strings.TrimSpace(b.Thinking)))
	line := "  " + tuiThinkHead.Render(head)
	if room := width - lipgloss.Width(line) - 3; room > 8 && first != "" {
		line += tuiThinkText.Render(" · " + truncate(first, room))
	}
	return line
}

// renderThinkingFull draws finished reasoning whole.
func renderThinkingFull(b *contract.ThinkingBlock, took time.Duration, width int) string {
	head := "  " + tuiThinkHead.Render(thinkingHeading(b, took, "▾"))
	if b.Redacted || strings.TrimSpace(b.Thinking) == "" {
		return head
	}
	return strings.Join(append([]string{head}, wrapThinking(b.Thinking, width)...), "\n")
}

// thinkingHeading is "▸ Thought for 4.2s", or what is known of it.
func thinkingHeading(b *contract.ThinkingBlock, took time.Duration, mark string) string {
	switch {
	case b.Redacted || strings.TrimSpace(b.Thinking) == "":
		return mark + " Thinking (hidden by the provider)"
	case took >= time.Second:
		return fmt.Sprintf("%s Thought for %.1fs", mark, took.Seconds())
	}
	return mark + " Thought"
}

// wrapThinking wraps reasoning to width, indented under the heading, dim and italic.
func wrapThinking(text string, width int) []string {
	wrap := lipgloss.NewStyle().Width(max(width-6, 10))
	var out []string
	for _, l := range strings.Split(wrap.Render(strings.TrimSpace(text)), "\n") {
		out = append(out, "    "+tuiThinkText.Render(strings.TrimRight(l, " ")))
	}
	return out
}

// appendThinking adds a finished reasoning block to the transcript, collapsed.
func (m *tuiModel) appendThinking(b *contract.ThinkingBlock, took time.Duration) {
	m.startAssistantBlock()
	tb := *b
	blk := m.add(kindPlain, func(w int) string { return renderThinkingCollapsed(&tb, took, w) })
	if !tb.Redacted && strings.TrimSpace(tb.Thinking) != "" {
		blk.full = func(w int) string { return renderThinkingFull(&tb, took, w) }
	}
}

// appendReasoning adds an assistant message's thinking blocks; the first gets the time the
// model took, when it is known.
func (m *tuiModel) appendReasoning(content contract.Blocks, took time.Duration) {
	if m.hideThinking {
		return
	}
	for _, b := range content {
		if tb, ok := b.(*contract.ThinkingBlock); ok {
			m.appendThinking(tb, took)
			took = 0
		}
	}
}
