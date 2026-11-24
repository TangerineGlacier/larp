// Package textwrap wraps plain text to a width, paragraph by paragraph.
package textwrap

import "strings"

// Paragraphs splits text on blank lines and joins the lines of each paragraph with spaces.
// Paragraphs with no words are dropped.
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

// Wrap wraps text to lines of at most width characters, breaking only between words. Each
// paragraph starts on a new line, and paragraphs are separated by an empty line. Runs of
// spaces between words become one space. A width below 1 is treated as 1.
func Wrap(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for i, p := range Paragraphs(text) {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, wrapParagraph(strings.Fields(p), width)...)
	}
	return out
}

// wrapParagraph fills lines greedily with words.
func wrapParagraph(words []string, width int) []string {
	var lines []string
	line := ""
	for _, w := range words {
		switch {
		case line == "":
			line = w
		case len(line)+1+len(w) <= width+1:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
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

// Width returns the length of the longest line.
func Width(lines []string) int {
	n := 0
	for _, l := range lines {
		n = max(n, len(l))
	}
	return n
}
