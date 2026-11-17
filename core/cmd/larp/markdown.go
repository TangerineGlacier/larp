package main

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

func (m *markdownRenderer) SetWidth(width int) {
	if width <= 0 {
		width = 80
	}
	if width == m.width && m.renderer != nil {
		return
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle("dark"),
		glamour.WithWordWrap(width),
	)
	if err == nil {
		m.width = width
		m.renderer = r
	}
}

func (m *markdownRenderer) Render(src string) string {
	if strings.TrimSpace(src) == "" || m.renderer == nil {
		return src
	}
	out, err := m.renderer.Render(src)
	if err != nil {
		return src
	}
	return strings.Trim(out, "\n")
}
