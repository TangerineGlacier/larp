package tool

import (
	"strings"
	"unicode/utf8"
)

// Default output limits shared by read, bash, and grep.
const (
	DefaultMaxLines = 2000
	DefaultMaxBytes = 50 * 1024
)

// Truncation describes the result of TruncateHead or TruncateTail. Text never contains
// "\r\n" (line endings are normalized to "\n") and has no trailing newline.
type Truncation struct {
	Text       string
	Truncated  bool
	TotalLines int
	KeptLines  int // lines in Text, including a partial line
	TotalBytes int // bytes of the normalized input
	KeptBytes  int // bytes of Text
	// OmittedLines counts lines not shown at all.
	OmittedLines int
	// PartialLine reports that one line was cut mid-way to fit the byte limit.
	PartialLine bool
}

// SplitLines normalizes "\r\n" and lone "\r" to "\n" and splits s into lines. A trailing
// newline does not create an empty last line; "" has zero lines.
func SplitLines(s string) []string {
	s = NormalizeNewlines(s)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// NormalizeNewlines converts "\r\n" and lone "\r" to "\n".
func NormalizeNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func joinedLen(lines []string) int {
	n := 0
	for i, l := range lines {
		n += len(l)
		if i > 0 {
			n++
		}
	}
	return n
}

// TruncateHead keeps the first lines of s within maxLines and maxBytes.
func TruncateHead(s string, maxLines, maxBytes int) Truncation {
	lines := SplitLines(s)
	tr := Truncation{TotalLines: len(lines), TotalBytes: joinedLen(lines)}
	kept, size := 0, 0
	for i, l := range lines {
		add := len(l)
		if i > 0 {
			add++
		}
		if kept == maxLines || size+add > maxBytes {
			if kept == 0 && maxLines > 0 && maxBytes > 0 { // first line alone is too long
				lines[0] = CutUTF8(l, maxBytes)
				kept, tr.PartialLine = 1, true
			}
			break
		}
		size += add
		kept++
	}
	tr.Text = strings.Join(lines[:kept], "\n")
	tr.KeptLines, tr.KeptBytes = kept, len(tr.Text)
	tr.OmittedLines = len(lines) - kept
	tr.Truncated = tr.OmittedLines > 0 || tr.PartialLine
	return tr
}

// TruncateTail keeps the last lines of s within maxLines and maxBytes.
func TruncateTail(s string, maxLines, maxBytes int) Truncation {
	lines := SplitLines(s)
	tr := Truncation{TotalLines: len(lines), TotalBytes: joinedLen(lines)}
	kept, size := 0, 0
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		add := len(l)
		if kept > 0 {
			add++
		}
		if kept == maxLines || size+add > maxBytes {
			if kept == 0 && maxLines > 0 && maxBytes > 0 {
				lines[i] = CutUTF8Suffix(l, maxBytes)
				kept, tr.PartialLine = 1, true
			}
			break
		}
		size += add
		kept++
	}
	tr.Text = strings.Join(lines[len(lines)-kept:], "\n")
	tr.KeptLines, tr.KeptBytes = kept, len(tr.Text)
	tr.OmittedLines = len(lines) - kept
	tr.Truncated = tr.OmittedLines > 0 || tr.PartialLine
	return tr
}

// HeadTail is the result of TruncateHeadTail.
type HeadTail struct {
	// Head and Tail are the kept beginning and end. When nothing was cut, Head holds the
	// whole (normalized) text and Tail is empty.
	Head, Tail string
	Truncated  bool
	TotalLines int
	// OmittedLines counts the lines dropped between Head and Tail.
	OmittedLines int
}

// TruncateHeadTail keeps up to headLines from the start and tailLines from the end of s,
// within maxBytes in total. The byte budget is split in proportion to the line counts.
func TruncateHeadTail(s string, headLines, tailLines, maxBytes int) HeadTail {
	lines := SplitLines(s)
	ht := HeadTail{TotalLines: len(lines)}
	if len(lines) <= headLines+tailLines && joinedLen(lines) <= maxBytes {
		ht.Head = strings.Join(lines, "\n")
		return ht
	}
	headBudget := maxBytes * headLines / max(headLines+tailLines, 1)
	head := TruncateHead(strings.Join(lines, "\n"), headLines, headBudget)
	rest := lines[head.KeptLines:]
	tailBudget := maxBytes - head.KeptBytes
	tail := TruncateTail(strings.Join(rest, "\n"), tailLines, tailBudget)
	ht.Head, ht.Tail, ht.Truncated = head.Text, tail.Text, true
	ht.OmittedLines = len(lines) - head.KeptLines - tail.KeptLines
	return ht
}

// TruncateLine shortens line to at most maxRunes runes and reports whether it did.
func TruncateLine(line string, maxRunes int) (string, bool) {
	if utf8.RuneCountInString(line) <= maxRunes {
		return line, false
	}
	end := 0
	for range max(maxRunes, 0) {
		_, size := utf8.DecodeRuneInString(line[end:])
		end += size
	}
	return line[:end], true
}

// CutUTF8 returns the longest prefix of s of at most maxBytes that does not split a
// UTF-8 sequence.
func CutUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := max(maxBytes, 0)
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// CutUTF8Suffix returns the longest suffix of s of at most maxBytes that does not split a
// UTF-8 sequence.
func CutUTF8Suffix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - max(maxBytes, 0)
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
