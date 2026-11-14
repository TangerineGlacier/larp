package textedit

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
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
	// Fuzzy reports that at least one edit did not match exactly and was matched as pi does: after
	// normalizing Unicode (NFKC), trailing whitespace, quotes, dashes and special spaces. Every edit was
	// then matched that way, and the lines an edit touches were rewritten from the normalized text.
	Fuzzy bool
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
//
// Matching follows pi (D-058). An edit matches exactly when it can. If any edit does not,
// every edit is matched in normalized space (see fuzzyNormalize) and the lines each edit
// touches are rewritten from the normalized text, while all other lines keep their original
// bytes, including their line endings. The uniqueness of an edit is checked in normalized
// space either way, so an oldText that is unique only as written is refused when a lookalike
// exists. Result.Fuzzy says which way it went.
func Apply(original []byte, edits []Edit) (Result, error) {
	if len(edits) == 0 {
		return Result{}, &Error{Kind: ErrNoEdits, msg: "no edits given"}
	}
	v := newView(original)
	f := Detect(original)
	type prepared struct{ old, repl string }
	prep := make([]prepared, len(edits))
	exact := make([][]int, len(edits))
	missing := false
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
		prep[i], exact[i] = prepared{old, repl}, found
		missing = missing || len(found) == 0
	}

	var matches []match
	var base string // the text the matches' offsets refer to
	changes := make([]Change, len(edits))
	if missing {
		base = fuzzyNormalize(v.norm)
	} else {
		base = v.norm
	}
	baseView := base
	for i, e := range edits {
		var found []int
		old := prep[i].old
		if missing {
			if old = fuzzyNormalize(old); old != "" { // text that is only whitespace has nothing to match
				found = findAll(base, old)
			}
		} else {
			found = exact[i]
		}
		// Uniqueness is judged in normalized space, as pi does, whichever way the text matched.
		if len(found) == 1 && !missing && !e.ReplaceAll {
			if o := fuzzyNormalize(old); o != "" {
				if lookalikes := findAll(fuzzyNormalize(v.norm), o); len(lookalikes) > 1 {
					return Result{}, ambiguous(i, fuzzyNormalize(v.norm), lookalikes, true)
				}
			}
		}
		switch {
		case len(found) == 0:
			return Result{}, &Error{Kind: ErrNotFound, Edit: i, msg: fmt.Sprintf("edits[%d].oldText was not found in the file.", i)}
		case len(found) > 1 && !e.ReplaceAll:
			return Result{}, ambiguous(i, baseView, found, missing)
		}
		for _, at := range found {
			matches = append(matches, match{edit: i, start: at, end: at + len(old), repl: prep[i].repl})
		}
		changes[i] = Change{Edit: i, Line: lineIn(baseView, found[0]), Count: len(found)}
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
	reachedEnd := false
	if missing {
		groups, err := v.widen(base, matches)
		if err != nil {
			return Result{}, err
		}
		pos := 0
		for _, g := range groups {
			out.Write(original[pos:g.from])
			out.WriteString(encodeEOL(g.text, lineEndingAt(original, g.from)))
			pos = g.to
			reachedEnd = reachedEnd || g.toEnd
		}
		out.Write(original[pos:])
	} else {
		pos := 0
		for _, m := range matches {
			from, to := v.origOffset(m.start), v.origOffset(m.end)
			out.Write(original[pos:from])
			out.WriteString(encodeEOL(m.repl, f.EOL))
			pos = to
			reachedEnd = reachedEnd || m.end == len(v.norm)
		}
		out.Write(original[pos:])
	}
	content := out.Bytes()
	if reachedEnd {
		content = keepTrailingNewline(content, f, len(v.orig) > v.start)
	}
	if bytes.Equal(content, original) {
		return Result{}, &Error{Kind: ErrNoChange, msg: "the replacement produced identical content; the text may differ from the file only in characters that normalize away."}
	}
	res := Result{Content: content, Changes: changes, FirstChangedLine: lineIn(baseView, matches[0].start), Fuzzy: missing}
	for _, c := range changes {
		res.Replacements += c.Count
	}
	return res, nil
}

// ambiguous builds the failure for an edit whose oldText matches more than once.
func ambiguous(edit int, text string, at []int, normalized bool) error {
	lines := make([]int, len(at))
	for k, off := range at {
		lines[k] = lineIn(text, off)
	}
	how := ""
	if normalized {
		how = " when whitespace, quote, dash and special-space differences are ignored"
	}
	return &Error{Kind: ErrAmbiguous, Edit: edit, Lines: lines, msg: fmt.Sprintf(
		"edits[%d].oldText matches %d times%s (lines %s). Include more surrounding text to make it unique, or set replaceAll to true to replace every occurrence.",
		edit, len(at), how, joinInts(lines))}
}

// lineIn returns the 1-based line containing offset n of text.
func lineIn(text string, n int) int { return strings.Count(text[:n], "\n") + 1 }

// lineSpan is a line of a text, including its "\n".
type lineSpan struct{ start, end int }

func lineSpans(text string) []lineSpan {
	var spans []lineSpan
	for off := 0; off < len(text); {
		end := len(text)
		if i := strings.IndexByte(text[off:], '\n'); i >= 0 {
			end = off + i + 1
		}
		spans = append(spans, lineSpan{off, end})
		off = end
	}
	return spans
}

// group is one run of whole lines to rewrite: original bytes [from, to) become text.
type group struct {
	from, to int
	text     string
	toEnd    bool // the group reaches the end of the text
}

// widen turns matches in the normalized text base into rewrites of whole lines of the original
// (pi's widenReplacementsToLines): each match is widened to the lines it touches, overlapping
// widened ranges merge, the lines are rewritten from base and every other line keeps its bytes.
func (v *view) widen(base string, matches []match) ([]group, error) {
	origLines, baseLines := lineSpans(v.norm), lineSpans(base)
	if len(origLines) != len(baseLines) {
		return nil, &Error{Kind: ErrNotFound, msg: "the text matched only after normalizing characters that change the file's line structure, so the lines cannot be rewritten safely; quote the text exactly as it is in the file."}
	}
	type run struct {
		first, last int // lines, last exclusive
		matches     []match
	}
	var runs []run
	for _, m := range matches {
		first := sort.Search(len(baseLines), func(i int) bool { return baseLines[i].end > m.start })
		last := first
		for last < len(baseLines) && baseLines[last].end < m.end {
			last++
		}
		last++
		if last > len(baseLines) {
			last = len(baseLines)
		}
		if n := len(runs); n > 0 && first < runs[n-1].last {
			runs[n-1].last = max(runs[n-1].last, last)
			runs[n-1].matches = append(runs[n-1].matches, m)
			continue
		}
		runs = append(runs, run{first, last, []match{m}})
	}
	groups := make([]group, 0, len(runs))
	for _, r := range runs {
		bStart, bEnd := baseLines[r.first].start, baseLines[r.last-1].end
		var sb strings.Builder
		pos := bStart
		for _, m := range r.matches {
			sb.WriteString(base[pos:m.start])
			sb.WriteString(m.repl)
			pos = m.end
		}
		sb.WriteString(base[pos:bEnd])
		groups = append(groups, group{
			from: v.origOffset(origLines[r.first].start), to: v.origOffset(origLines[r.last-1].end),
			text: sb.String(), toEnd: origLines[r.last-1].end == len(v.norm),
		})
	}
	return groups, nil
}

// lineEndingAt returns the line ending of the line holding offset: its own, or the one before
// for an unterminated last line ("\n" when the text has none).
func lineEndingAt(content []byte, off int) string {
	i := bytes.IndexByte(content[min(off, len(content)):], '\n')
	if i >= 0 {
		i += off
	} else {
		i = bytes.LastIndexByte(content[:min(off, len(content))], '\n')
	}
	if i > 0 && content[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// fuzzyNormalize is pi's normalizeForFuzzyMatch: NFKC, trailing whitespace stripped from every line, typographic
// quotes and dashes turned into ASCII ones, and special spaces into a plain space.
func fuzzyNormalize(text string) string {
	lines := strings.Split(norm.NFKC.String(text), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' })
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\u2018' || r == '\u2019' || r == '\u201A' || r == '\u201B':
			return '\''
		case r == '\u201C' || r == '\u201D' || r == '\u201E' || r == '\u201F':
			return '"'
		case (r >= '\u2010' && r <= '\u2015') || r == '\u2212':
			return '-'
		case r == '\u00A0' || (r >= '\u2002' && r <= '\u200A') || r == '\u202F' || r == '\u205F' || r == '\u3000':
			return ' '
		}
		return r
	}, strings.Join(lines, "\n"))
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
