package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// block is one piece of the transcript: a user message, a reply, a tool line, a note. It keeps
// what it shows, not how it looked, and renders itself for the width at hand, so a resize (a new
// window opening beside the terminal) re-wraps everything. The last rendering is cached per width.
type block struct {
	render func(width int) string
	full   func(width int) string // the expanded form of a collapsible block (TUI-019); nil if it has none
	open   bool                   // show full instead of render
	kind   blockKind
	out    string
	lines  []string // out, split into lines, each at most width wide
	width  int      // the width out was rendered for; 0: not rendered yet
	outFor bool     // the open state out was rendered for
}

// blockKind marks blocks the layout needs to recognise.
type blockKind int

const (
	kindPlain    blockKind = iota
	kindLabel              // the "◆ larp" label that heads a reply
	kindMarkdown           // an assistant message, rendered with glamour
)

func (b *block) view(width int) string {
	b.rendered(width)
	return b.out
}

// viewLines is view split into lines.
func (b *block) viewLines(width int) []string {
	b.rendered(width)
	return b.lines
}

// rendered renders the block for width unless it already is. A line wider than width (a long
// code line) is wrapped here, once, so the transcript view need not measure every line on every
// frame (TUI-015).
func (b *block) rendered(width int) {
	if b.width == width && b.outFor == b.open {
		return
	}
	if b.open && b.full != nil {
		b.out = b.full(width)
	} else {
		b.out = b.render(width)
	}
	b.lines = fitLines(strings.Split(b.out, "\n"), width)
	b.out = strings.Join(b.lines, "\n")
	b.width, b.outFor = width, b.open
}

// fitLines wraps the lines wider than width.
func fitLines(lines []string, width int) []string {
	if width <= 0 {
		return lines
	}
	var out []string
	for i, l := range lines {
		if ansi.StringWidth(l) <= width {
			if out != nil {
				out = append(out, l)
			}
			continue
		}
		if out == nil {
			out = append(make([]string, 0, len(lines)+4), lines[:i]...)
		}
		out = append(out, strings.Split(ansi.Hardwrap(l, width, true), "\n")...)
	}
	if out == nil {
		return lines
	}
	return out
}

// set replaces what the block shows (a tool call's progress line becoming its result).
func (b *block) set(render func(width int) string) {
	b.render, b.width = render, 0
}

// collapsible reports whether the block has an expanded form.
func (b *block) collapsible() bool { return b.full != nil }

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
	return strings.Join(m.transcriptLines(width), "\n")
}

// transcriptLines is every block's lines for width. Blocks keep their rendering, so a frame costs
// one slice of line headers per block, not a re-render or a re-split.
func (m *tuiModel) transcriptLines(width int) []string {
	n := 0
	for _, b := range m.blocks {
		n += len(b.viewLines(width))
	}
	out := make([]string, 0, n+16)
	for _, b := range m.blocks {
		out = append(out, b.lines...)
	}
	return out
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

// showFromStart scrolls so that b's first line is at the top, when b is taller than the view
// (/help): its beginning matters more than its end.
func (m *tuiModel) showFromStart(b *block) {
	m.refresh()
	line := 0
	for _, x := range m.blocks {
		if x == b {
			break
		}
		line += len(x.viewLines(m.width))
	}
	if len(b.viewLines(m.width)) > m.view.Height() {
		m.view.SetYOffset(line)
	}
}
