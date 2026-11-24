// Package textwrap wraps plain text to a width, paragraph by paragraph.
package textwrap

import (
	"strings"
	"unicode/utf8"
)

// Paragraphs splits text on blank lines and joins the lines of each paragraph with spaces.
func Paragraphs(text string) []string {
	var out []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.Join(cur, " "))
			cur = nil
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		cur = append(cur, strings.Fields(line)...)
	}
	flush()
	return out
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// Wrap wraps text to lines of at most width runes.
func Wrap(text string, width int) []string {
	return each(text, width, func(lines []string) []string { return lines })
}

func each(text string, width int, fn func([]string) []string) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for i, p := range Paragraphs(text) {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, fn(wrapParagraph(strings.Fields(p), width))...)
	}
	return out
}

func split(w string, width int) []string {
	r := []rune(w)
	var out []string
	for len(r) > width {
		out = append(out, string(r[:width]))
		r = r[width:]
	}
	return append(out, string(r))
}

func wrapParagraph(words []string, width int) []string {
	var lines []string
	line := ""
	for _, word := range words {
		for _, w := range split(word, width) {
			switch {
			case line == "":
				line = w
			case runes(line)+1+runes(w) <= width:
				line += " " + w
			default:
				lines = append(lines, line)
				line = w
			}
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// Justify wraps text and pads every line but the last of a paragraph to width.
func Justify(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	return each(text, width, func(lines []string) []string {
		for i := 0; i < len(lines)-1; i++ {
			words := strings.Fields(lines[i])
			if len(words) < 2 {
				continue
			}
			extra := width - runes(lines[i])
			gaps := len(words) - 1
			var b strings.Builder
			for j, w := range words {
				b.WriteString(w)
				if j < gaps {
					n := 1 + extra/gaps
					if j < extra%gaps {
						n++
					}
					b.WriteString(strings.Repeat(" ", n))
				}
			}
			lines[i] = b.String()
		}
		return lines
	})
}

// Bullets wraps each item as a bullet.
func Bullets(items []string, width int) []string {
	var out []string
	for _, it := range items {
		for i, l := range Wrap(it, max(width-2, 1)) {
			if i == 0 {
				out = append(out, "- "+l)
			} else {
				out = append(out, "  "+l)
			}
		}
	}
	return out
}

// Indent prefixes every non-empty line with prefix.
func Indent(lines []string, prefix string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if l != "" {
			l = prefix + l
		}
		out[i] = l
	}
	return out
}

// Width returns the length of the longest line in runes.
func Width(lines []string) int {
	n := 0
	for _, l := range lines {
		n = max(n, runes(l))
	}
	return n
}
