package tui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// diffPreviewLines caps the diff shown under an edit or write (TUI-017); TUI-019 expands it.
const diffPreviewLines = 20

// diffOp is the kind of a diff line.
type diffOp byte

const (
	diffContext diffOp = ' '
	diffAdd     diffOp = '+'
	diffDel     diffOp = '-'
	diffGap     diffOp = '~'  // between hunks
	diffNote    diffOp = '\\' // "\ No newline at end of file"
)

// diffLine is one line of a diff, with the file line it belongs to: the old file's for a removed
// line, the new file's otherwise (0 for gaps and notes).
type diffLine struct {
	op   diffOp
	num  int
	text string
}

// toolDiff is what an edit or write changed, for the transcript.
type toolDiff struct {
	lines     []diffLine
	truncated bool // the tool cut the diff (it keeps at most 64 KB)
	fuzzy     bool // the edit matched after normalizing whitespace, quotes or Unicode
	created   bool // a new file: its lines are all additions
}

// diffFor returns the diff of a finished edit or write call, from its result's Details and, for a
// new file, its arguments. It returns nil for other tools and for results without a diff.
func diffFor(tool string, args, details json.RawMessage) *toolDiff {
	switch tool {
	case "edit":
		var d struct {
			Diff          string `json:"diff"`
			DiffTruncated bool   `json:"diffTruncated"`
			FuzzyMatch    bool   `json:"fuzzyMatch"`
		}
		if json.Unmarshal(details, &d) != nil || d.Diff == "" {
			return nil
		}
		lines, cut := parseUnified(d.Diff)
		return &toolDiff{lines: lines, truncated: d.DiffTruncated || cut, fuzzy: d.FuzzyMatch}
	case "write":
		var d struct {
			Created bool   `json:"created"`
			Diff    string `json:"diff"`
		}
		if json.Unmarshal(details, &d) != nil {
			return nil
		}
		if !d.Created {
			if d.Diff == "" {
				return nil // an overwrite with the same content
			}
			lines, cut := parseUnified(d.Diff)
			return &toolDiff{lines: lines, truncated: cut}
		}
		var a struct {
			Content string `json:"content"`
		}
		if json.Unmarshal(args, &a) != nil || a.Content == "" {
			return nil
		}
		text := strings.TrimSuffix(strings.ReplaceAll(a.Content, "\r\n", "\n"), "\n")
		td := &toolDiff{}
		for i, l := range strings.Split(text, "\n") {
			td.lines = append(td.lines, diffLine{op: diffAdd, num: i + 1, text: l})
		}
		td.created = true
		return td
	}
	return nil
}

// parseUnified reads a unified diff: the file header is dropped, a hunk header sets the line
// numbers and becomes a gap between hunks. cut reports the tool's "[diff truncated]" marker.
func parseUnified(diff string) (lines []diffLine, cut bool) {
	var oldN, newN int
	inHunk := false
	for _, l := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			o, n, ok := hunkStart(l)
			if !ok {
				continue
			}
			if inHunk {
				lines = append(lines, diffLine{op: diffGap})
			}
			oldN, newN, inHunk = o, n, true
		case !inHunk:
			// "--- a/x", "+++ b/x" and anything else before the first hunk
		case l == "[diff truncated]":
			cut = true
		case strings.HasPrefix(l, "+"):
			lines = append(lines, diffLine{op: diffAdd, num: newN, text: l[1:]})
			newN++
		case strings.HasPrefix(l, "-"):
			lines = append(lines, diffLine{op: diffDel, num: oldN, text: l[1:]})
			oldN++
		case strings.HasPrefix(l, `\`):
			lines = append(lines, diffLine{op: diffNote, text: strings.TrimSpace(l[1:])})
		default: // context: " text", or "" for an empty context line some tools write bare
			lines = append(lines, diffLine{op: diffContext, num: newN, text: strings.TrimPrefix(l, " ")})
			oldN++
			newN++
		}
	}
	return lines, cut
}

// hunkStart reads "@@ -old[,n] +new[,n] @@".
func hunkStart(h string) (oldStart, newStart int, ok bool) {
	f := strings.Fields(h)
	if len(f) < 3 || !strings.HasPrefix(f[1], "-") || !strings.HasPrefix(f[2], "+") {
		return 0, 0, false
	}
	o, err1 := strconv.Atoi(strings.SplitN(f[1][1:], ",", 2)[0])
	n, err2 := strconv.Atoi(strings.SplitN(f[2][1:], ",", 2)[0])
	return o, n, err1 == nil && err2 == nil
}

// render draws the diff under a tool's result line: a line-number gutter, then the marked line,
// coloured, each cut to width. At most maxLines diff lines are drawn (0: all of them).
func (d *toolDiff) render(width, maxLines int) string {
	numW := 1
	for _, l := range d.lines {
		numW = max(numW, len(strconv.Itoa(l.num)))
	}
	const indent = "    " // under the "⎿ ✓" of the result line
	textW := max(width-len(indent)-numW-3, 8)
	shown := d.lines
	if maxLines > 0 && len(shown) > maxLines {
		shown = shown[:maxLines]
	}
	var out []string // a new file needs no heading: the result line says "Created …, n lines"
	for _, l := range shown {
		gutter := strings.Repeat(" ", numW)
		if l.num > 0 {
			gutter = fmt.Sprintf("%*d", numW, l.num)
		}
		text := ansi.Truncate(expandTabs(l.text), textW, "…")
		var line string
		switch l.op {
		case diffAdd:
			line = tuiDiffGutter.Render(gutter) + " " + tuiDiffAdd.Render("+ "+text)
		case diffDel:
			line = tuiDiffGutter.Render(gutter) + " " + tuiDiffDel.Render("- "+text)
		case diffGap:
			line = tuiDiffGutter.Render(strings.Repeat(" ", numW-1) + "⋮")
		case diffNote:
			line = tuiDiffGutter.Render(gutter) + " " + tuiDiffMeta.Render("  "+text)
		default:
			line = tuiDiffGutter.Render(gutter) + " " + tuiDiffCtx.Render("  "+text)
		}
		out = append(out, indent+line)
	}
	var notes []string
	if hidden := len(d.lines) - len(shown); hidden > 0 {
		notes = append(notes, "… "+plural(hidden, "more line"))
	}
	if d.truncated {
		notes = append(notes, "diff truncated by the tool")
	}
	if d.fuzzy {
		notes = append(notes, "fuzzy match: whitespace, quotes or Unicode differed from what the model sent")
	}
	if len(notes) > 0 {
		out = append(out, indent+tuiDiffMeta.Render(ansi.Truncate(strings.Join(notes, " · "), max(width-len(indent), 8), "…")))
	}
	return strings.Join(out, "\n")
}

// expandTabs replaces tabs with spaces to the next multiple of 4, so the gutter stays aligned.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// renderToolResult is a finished call's result line, with its diff under it when it has one.
func renderToolResult(isErr bool, summary string, ms int64, diff *toolDiff, width int) string {
	line := renderToolEnd(isErr, summary, ms, width)
	if diff == nil || isErr || len(diff.lines) == 0 {
		return line
	}
	return line + "\n" + diff.render(width, diffPreviewLines)
}
