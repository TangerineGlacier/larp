package textedit

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Hint limits.
const (
	hintMaxFuzzyBytes = 1 << 20 // larger files get the whitespace hint only
	hintMaxWindow     = 40      // lines of oldText compared by the similarity search
	hintMinSimilarity = 0.6
	hintContext       = 3
)

// Hint explains why oldText was not found in content, so the model can fix the edit in one
// retry. It never suggests applying a fuzzy match: it shows the actual text instead. It
// returns "" when nothing in the file resembles oldText.
func Hint(content []byte, oldText string) string {
	v := newView(content)
	lines := strings.Split(v.norm, "\n")
	old := strings.Split(strings.TrimSuffix(normalize(oldText), "\n"), "\n")
	if len(old) == 0 || (len(old) == 1 && strings.TrimSpace(old[0]) == "") {
		return ""
	}

	if at, ok := findLines(lines, old, squeezeSpace); ok {
		return fmt.Sprintf("oldText matches lines %d–%d only if whitespace is ignored: %s. Copy the exact text, including indentation:\n%s",
			at+1, at+len(old), describeWhitespace(lines[at:at+len(old)], old), excerpt(lines, at, at+len(old), 0))
	}
	if len(v.norm) > hintMaxFuzzyBytes {
		return ""
	}
	if at, ok := findLines(lines, old, func(s string) string { return squeezeSpace(foldChars(s)) }); ok {
		return fmt.Sprintf("oldText matches lines %d–%d only if special characters are ignored: %s. Copy the exact text:\n%s",
			at+1, at+len(old), describeCharDiff(strings.Join(lines[at:at+len(old)], "\n"), strings.Join(old, "\n")),
			excerpt(lines, at, at+len(old), 0))
	}
	if at, score, ok := nearestWindow(lines, old); ok {
		return fmt.Sprintf("The closest text is at lines %d–%d (%.0f%% similar). The file currently has:\n%s",
			at+1, at+min(len(old), len(lines)-at), score*100, excerpt(lines, at, at+min(len(old), len(lines)-at), hintContext))
	}
	return ""
}

// findLines finds a window of lines equal to old after applying key to every line.
func findLines(lines, old []string, key func(string) string) (int, bool) {
	if len(old) > len(lines) {
		return 0, false
	}
	want := make([]string, len(old))
	for i, l := range old {
		want[i] = key(l)
	}
	keys := make([]string, len(lines))
	for i, l := range lines {
		keys[i] = key(l)
	}
	for at := 0; at+len(old) <= len(lines); at++ {
		if slices.Equal(keys[at:at+len(old)], want) {
			return at, true
		}
	}
	return 0, false
}

// squeezeSpace collapses all runs of whitespace and trims the ends.
func squeezeSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// foldChars maps typographic look-alikes to ASCII and applies NFKC.
func foldChars(s string) string {
	s = norm.NFKC.String(s)
	return strings.Map(func(r rune) rune {
		switch r {
		case '‘', '’', '‚', '′':
			return '\''
		case '“', '”', '„', '″':
			return '"'
		case '‐', '‑', '‒', '–', '—', '−':
			return '-'
		case '\u00a0', ' ', ' ':
			return ' '
		case '\u200b', '\ufeff':
			return -1
		}
		return r
	}, s)
}

func describeWhitespace(actual, quoted []string) string {
	for i := range actual {
		a, q := actual[i], quoted[i]
		if a == q {
			continue
		}
		ai, qi := indentOf(a), indentOf(q)
		switch {
		case ai != qi && indentKind(ai) != indentKind(qi):
			return fmt.Sprintf("line %d is indented with %s in the file but %s in oldText", i+1, indentKind(ai), indentKind(qi))
		case ai != qi:
			return fmt.Sprintf("line %d is indented by %d characters in the file but %d in oldText", i+1, len(ai), len(qi))
		case strings.TrimRight(a, " \t") != a || strings.TrimRight(q, " \t") != q:
			return fmt.Sprintf("line %d differs in trailing whitespace", i+1)
		default:
			return fmt.Sprintf("line %d differs in spacing inside the line", i+1)
		}
	}
	return "the line breaks differ"
}

func indentOf(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }

func indentKind(indent string) string {
	switch {
	case indent == "":
		return "no indentation"
	case strings.Trim(indent, "\t") == "":
		return "tabs"
	case strings.Trim(indent, " ") == "":
		return "spaces"
	}
	return "mixed tabs and spaces"
}

// describeCharDiff names the first character that differs between the file and oldText.
func describeCharDiff(actual, quoted string) string {
	ar, qr := []rune(actual), []rune(quoted)
	for i := 0; i < len(ar) && i < len(qr); i++ {
		if ar[i] != qr[i] {
			return fmt.Sprintf("the file has %s where oldText has %s", runeName(ar[i]), runeName(qr[i]))
		}
	}
	return "the special characters differ"
}

func runeName(r rune) string {
	if r < utf8.RuneSelf && unicode.IsPrint(r) {
		return fmt.Sprintf("%q", r)
	}
	return fmt.Sprintf("%q (U+%04X)", r, r)
}

// excerpt renders lines [from, to) with ctx lines of context, numbered like the read tool.
func excerpt(lines []string, from, to, ctx int) string {
	var sb strings.Builder
	start, end := max(from-ctx, 0), min(to+ctx, len(lines))
	for i := start; i < end; i++ {
		fmt.Fprintf(&sb, "%6d\t%s\n", i+1, lines[i])
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// nearestWindow finds the window of lines most similar to old (Dice coefficient over
// character bigrams, averaged per line).
func nearestWindow(lines, old []string) (int, float64, bool) {
	k := min(len(old), hintMaxWindow)
	oldGrams := make([][]uint64, k)
	for i := range k {
		oldGrams[i] = bigrams(old[i])
	}
	fileGrams := make([][]uint64, len(lines))
	for i, l := range lines {
		fileGrams[i] = bigrams(l)
	}
	best, bestAt := 0.0, -1
	for at := 0; at < len(lines); at++ {
		n := min(k, len(lines)-at)
		total := 0.0
		for i := range n {
			total += dice(fileGrams[at+i], oldGrams[i])
		}
		if score := total / float64(k); score > best {
			best, bestAt = score, at
		}
	}
	return bestAt, best, bestAt >= 0 && best >= hintMinSimilarity
}

// bigrams returns the sorted rune bigrams of the trimmed line.
func bigrams(s string) []uint64 {
	r := []rune(strings.TrimSpace(s))
	if len(r) < 2 {
		if len(r) == 1 {
			return []uint64{uint64(r[0])}
		}
		return nil
	}
	out := make([]uint64, len(r)-1)
	for i := range len(r) - 1 {
		out[i] = uint64(r[i])<<32 | uint64(r[i+1])
	}
	slices.Sort(out)
	return out
}

// dice is the Dice coefficient of two sorted multisets; two empty lines are identical.
func dice(a, b []uint64) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	common := 0
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			common++
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return 2 * float64(common) / float64(len(a)+len(b))
}
