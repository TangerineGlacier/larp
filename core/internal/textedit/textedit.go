package textedit

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

// Edit replaces OldText with NewText.
type Edit struct {
	OldText    string
	NewText    string
	ReplaceAll bool
}

// Change describes what one edit did.
type Change struct {
	// Edit is the 0-based index of the edit.
	Edit int
	// Line is the 1-based line of the first replacement, in the original file.
	Line int
	// Count is the number of replacements.
	Count int
}

// Result is a successful Apply.
type Result struct {
	Content []byte
	// Replacements is the total number of replacements made.
	Replacements int
	// FirstChangedLine is the 1-based line of the earliest replacement.
	FirstChangedLine int
	Changes          []Change
}

// ErrorKind classifies an Apply failure.
type ErrorKind string

// Failure kinds.
const (
	ErrNotFound  ErrorKind = "not_found"
	ErrAmbiguous ErrorKind = "ambiguous"
	ErrOverlap   ErrorKind = "overlap"
	ErrEmptyOld  ErrorKind = "empty_old_text"
	ErrNoChange  ErrorKind = "no_change"
	ErrNoEdits   ErrorKind = "no_edits"
)

// Error is a model-readable Apply failure. Nothing is changed when Apply fails.
type Error struct {
	Kind ErrorKind
	// Edit is the 0-based index of the failing edit; Other is the second edit of an
	// overlap.
	Edit, Other int
	// Lines are the 1-based lines of every match (ambiguous edits).
	Lines []int
	msg   string
}

func (e *Error) Error() string { return e.msg }

// Format describes how a file's text is encoded.
type Format struct {
	BOM bool
	// EOL is the dominant line ending, "\n" or "\r\n".
	EOL string
	// Mixed reports that the file uses both line endings.
	Mixed bool
	// TrailingNewline reports that the file ends with a line ending.
	TrailingNewline bool
}

const bom = "\xef\xbb\xbf"

// Detect reports the encoding details of content.
func Detect(content []byte) Format {
	f := Format{EOL: "\n", BOM: bytes.HasPrefix(content, []byte(bom))}
	body := content
	if f.BOM {
		body = body[len(bom):]
	}
	crlf := bytes.Count(body, []byte("\r\n"))
	lf := bytes.Count(body, []byte("\n")) - crlf
	if crlf > lf {
		f.EOL = "\r\n"
	}
	f.Mixed = crlf > 0 && lf > 0
	f.TrailingNewline = bytes.HasSuffix(body, []byte("\n"))
	return f
}

// view is the LF-normalized text of a file plus what is needed to map positions back to
// the original bytes.
type view struct {
	orig  []byte // original content including any BOM
	start int    // offset of the body in orig (BOM length)
	norm  string // body with every "\r\n" turned into "\n"
	// crlf lists normalized offsets of "\n" characters that were "\r\n" in the original.
	crlf []int
}

func newView(content []byte) *view {
	v := &view{orig: content}
	if bytes.HasPrefix(content, []byte(bom)) {
		v.start = len(bom)
	}
	body := content[v.start:]
	var sb strings.Builder
	sb.Grow(len(body))
	for i := 0; i < len(body); i++ {
		if body[i] == '\r' && i+1 < len(body) && body[i+1] == '\n' {
			v.crlf = append(v.crlf, sb.Len())
			continue // the '\n' is written on the next iteration
		}
		sb.WriteByte(body[i])
	}
	v.norm = sb.String()
	return v
}

// origOffset maps a normalized offset (a boundary between characters) to the original.
// A boundary just before a "\n" that was "\r\n" maps to just before the "\r".
func (v *view) origOffset(n int) int {
	return v.start + n + sort.SearchInts(v.crlf, n)
}

// lineAt returns the 1-based line containing normalized offset n.
func (v *view) lineAt(n int) int { return strings.Count(v.norm[:n], "\n") + 1 }

// normalize converts "\r\n" to "\n" in model-supplied text.
func normalize(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// findAll returns the start offsets of the non-overlapping occurrences of old (which must
// not be empty) in text.
func findAll(text, old string) []int {
	var found []int
	for off := 0; ; {
		j := strings.Index(text[off:], old)
		if j < 0 {
			return found
		}
		found = append(found, off+j)
		off += j + len(old)
	}
}

type match struct {
	edit       int
	start, end int // normalized offsets
	repl       string
}

// Apply applies edits to original. Every edit is matched against the original content,
// not against the result of earlier edits; matches of different edits must not overlap.
// Matching ignores the difference between "\r\n" and "\n"; replaced text is written with
// the file's dominant line ending; everything outside the matches is copied byte for
// byte, so BOMs, mixed line endings, and unrelated bytes are preserved exactly.
// Either all edits apply or none do.
func Apply(original []byte, edits []Edit) (Result, error) {
	if len(edits) == 0 {
		return Result{}, &Error{Kind: ErrNoEdits, msg: "no edits given"}
	}
	v := newView(original)
	f := Detect(original)
	var matches []match
	changes := make([]Change, len(edits))
	for i, e := range edits {
		old, repl := normalize(e.OldText), normalize(e.NewText)
		if old == "" {
			return Result{}, &Error{Kind: ErrEmptyOld, Edit: i, msg: fmt.Sprintf("edits[%d].oldText is empty; quote the exact text to replace.", i)}
		}
		found := findAll(v.norm, old)
		if len(found) == 0 && f.BOM && strings.HasPrefix(old, "\ufeff") && len(old) > len("\ufeff") {
			// The model quoted the file's BOM, which is not part of the text it edits.
			old, repl = strings.TrimPrefix(old, "\ufeff"), strings.TrimPrefix(repl, "\ufeff")
			found = findAll(v.norm, old)
		}
		if old == repl {
			return Result{}, &Error{Kind: ErrNoChange, Edit: i, msg: fmt.Sprintf("edits[%d]: oldText and newText are identical, so nothing would change.", i)}
		}
		switch {
		case len(found) == 0:
			return Result{}, &Error{Kind: ErrNotFound, Edit: i, msg: fmt.Sprintf("edits[%d].oldText was not found in the file.", i)}
		case len(found) > 1 && !e.ReplaceAll:
			lines := make([]int, len(found))
			for k, at := range found {
				lines[k] = v.lineAt(at)
			}
			return Result{}, &Error{Kind: ErrAmbiguous, Edit: i, Lines: lines, msg: fmt.Sprintf(
				"edits[%d].oldText matches %d times (lines %s). Include more surrounding text to make it unique, or set replaceAll to true to replace every occurrence.",
				i, len(found), joinInts(lines))}
		}
		for _, at := range found {
			matches = append(matches, match{edit: i, start: at, end: at + len(old), repl: repl})
		}
		changes[i] = Change{Edit: i, Line: v.lineAt(found[0]), Count: len(found)}
	}

	sort.Slice(matches, func(a, b int) bool { return matches[a].start < matches[b].start })
	for k := 1; k < len(matches); k++ {
		prev, cur := matches[k-1], matches[k]
		if cur.start < prev.end {
			a, b := min(prev.edit, cur.edit), max(prev.edit, cur.edit)
			return Result{}, &Error{Kind: ErrOverlap, Edit: a, Other: b, msg: fmt.Sprintf(
				"edits[%d] and edits[%d] overlap. Merge them into a single edit.", a, b)}
		}
	}

	var out bytes.Buffer
	out.Grow(len(original))
	pos := 0
	reachedEnd := false
	for _, m := range matches {
		from, to := v.origOffset(m.start), v.origOffset(m.end)
		out.Write(original[pos:from])
		out.WriteString(encodeEOL(m.repl, f.EOL))
		pos = to
		reachedEnd = reachedEnd || m.end == len(v.norm)
	}
	out.Write(original[pos:])
	content := out.Bytes()

	if reachedEnd {
		content = keepTrailingNewline(content, f, len(v.orig) > v.start)
	}
	res := Result{Content: content, Changes: changes, FirstChangedLine: v.lineAt(matches[0].start)}
	for _, c := range changes {
		res.Replacements += c.Count
	}
	return res, nil
}

// keepTrailingNewline restores the original trailing-newline state after an edit that
// reached the end of the file.
func keepTrailingNewline(content []byte, f Format, nonEmpty bool) []byte {
	hasNL := bytes.HasSuffix(content, []byte("\n"))
	bodyEmpty := len(content) == 0 || (f.BOM && len(content) == len(bom))
	switch {
	case f.TrailingNewline && !hasNL && !bodyEmpty:
		return append(content, f.EOL...)
	case !f.TrailingNewline && nonEmpty && hasNL:
		content = bytes.TrimSuffix(content, []byte("\n"))
		return bytes.TrimSuffix(content, []byte("\r"))
	}
	return content
}

func encodeEOL(s, eol string) string {
	if eol == "\n" {
		return s
	}
	return strings.ReplaceAll(s, "\n", eol)
}

func joinInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = fmt.Sprint(x)
	}
	return strings.Join(parts, ", ")
}
