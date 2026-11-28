package tui

import (
	"strings"

	"charm.land/glamour/v2"
)

type markdownRenderer struct {
	width    int
	renderer *glamour.TermRenderer
}

func newMarkdownRenderer(width int) *markdownRenderer {
	m := &markdownRenderer{}
	m.SetWidth(width)
	return m
}

// SetWidth rebuilds the renderer for a new wrap width.
func (m *markdownRenderer) SetWidth(width int) {
	if width <= 0 {
		width = 80
	}
	if width == m.width && m.renderer != nil {
		return
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(theme.glamour),
		glamour.WithWordWrap(width),
	)
	if err == nil {
		m.width = width
		m.renderer = r
	}
}

// Render renders markdown without numbering its code blocks.
func (m *markdownRenderer) Render(src string) string {
	rendered, _ := m.RenderWithBlocks(src, 0)
	return rendered
}

// RenderWithBlocks renders markdown with highlighted code blocks numbered from baseIndex (0: unnumbered)
// and returns the blocks.
func (m *markdownRenderer) RenderWithBlocks(src string, baseIndex int) (string, []codeBlock) {
	if strings.TrimSpace(src) == "" {
		return src, nil
	}
	replaced, blocks := splitFencedCodeBlocks(src)
	out := replaced
	if m.renderer != nil {
		if r, err := m.renderer.Render(replaced); err == nil {
			out = r
		}
	}
	for i, blk := range blocks {
		idx := 0
		if baseIndex > 0 {
			idx = baseIndex + i
		}
		formatted := formatCodeBlock(blk.code, blk.lang, idx)
		token := codePlaceholder(i)
		// Replace whole placeholder line (Glamour indents paragraph lines by 2 spaces).
		replacedLine := false
		lines := strings.Split(out, "\n")
		for li, l := range lines {
			if strings.Contains(l, token) {
				lines[li] = formatted
				replacedLine = true
				break
			}
		}
		if replacedLine {
			out = strings.Join(lines, "\n")
		} else {
			out = strings.ReplaceAll(out, token, formatted)
		}
	}
	return strings.Trim(out, "\n"), blocks
}
