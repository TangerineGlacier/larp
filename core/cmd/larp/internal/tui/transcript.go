package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
)

// block is one piece of the transcript: a user message, a reply, a tool line, a note. It keeps
// what it shows, not how it looked, and renders itself for the width at hand, so a resize (a new
// window opening beside the terminal) re-wraps everything. The last rendering is cached per width.
type block struct {
	render func(width int) string
	kind   blockKind
	out    string
	width  int // the width out was rendered for; 0: not rendered yet
}

// blockKind marks blocks the layout needs to recognise.
type blockKind int

const (
	kindPlain    blockKind = iota
	kindLabel              // the "◆ larp" label that heads a reply
	kindMarkdown           // an assistant message, rendered with glamour
)

func (b *block) view(width int) string {
	if b.width != width {
		b.out, b.width = b.render(width), width
	}
	return b.out
}

// set replaces what the block shows (a tool call's progress line becoming its result).
func (b *block) set(render func(width int) string) {
	b.render, b.width = render, 0
}

// add appends a block and returns it.
func (m *tuiModel) add(kind blockKind, render func(width int) string) *block {
	b := &block{render: render, kind: kind}
	m.blocks = append(m.blocks, b)
	return b
}

// fixed is a block that is the same at every width.
func fixed(s string) func(int) string { return func(int) string { return s } }

// transcript renders every block for width.
func (m *tuiModel) transcript(width int) string {
	parts := make([]string, len(m.blocks))
	for i, b := range m.blocks {
		parts[i] = b.view(width)
	}
	return strings.Join(parts, "\n")
}

// markdown renders an assistant message at width: glamour wraps it at width-4, and its code blocks
// keep the numbers they were given when the message arrived.
func (m *tuiModel) markdown(src string, base int) func(int) string {
	return func(width int) string {
		m.md.SetWidth(max(width-4, 20))
		out, _ := m.md.RenderWithBlocks(src, base)
		return out
	}
}

// newTranscriptView is the scrolling transcript. Blocks wrap themselves; SoftWrap catches what they
// cannot (a code line wider than the window), so no line is ever cut off or left to the terminal.
func newTranscriptView() viewport.Model {
	v := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	v.SoftWrap = true
	return v
}
