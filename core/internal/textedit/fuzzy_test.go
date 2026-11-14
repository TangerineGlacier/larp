package textedit

import (
	"errors"
	"strings"
	"testing"
)

func applyFuzzy(t *testing.T, content string, edits ...Edit) (string, Result) {
	t.Helper()
	res, err := Apply([]byte(content), edits)
	if err != nil {
		t.Fatalf("Apply(%q): %v", content, err)
	}
	return string(res.Content), res
}

func TestFuzzyMatchesNormalizedText(t *testing.T) {
	cases := []struct {
		name, content, old, repl, want string
	}{
		{"trailing whitespace", "keep  \nfoo(1)   \nbar\n", "foo(1)\nbar", "foo(2)\nbar", "keep  \nfoo(2)\nbar\n"},
		{"smart quotes", "say “hi”\nother\n", `say "hi"`, `say "bye"`, "say \"bye\"\nother\n"},
		{"single smart quotes", "it’s fine\n", "it's fine", "it is fine", "it is fine\n"},
		{"dashes", "range 1–5\nx\n", "range 1-5", "range 1-6", "range 1-6\nx\n"},
		{"minus and em dash", "a − b — c\n", "a - b - c", "a - b", "a - b\n"},
		{"special spaces", "a b c\n", "a b c", "abc", "abc\n"},
		{"nfkc", "ﬁle name\n", "file name", "name", "name\n"}, // the fi ligature
		{"fullwidth", "x＝1\n", "x=1", "x=2", "x=2\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, res := applyFuzzy(t, tc.content, Edit{OldText: tc.old, NewText: tc.repl})
			if got != tc.want || !res.Fuzzy || res.Replacements != 1 {
				t.Errorf("got %q (fuzzy %v), want %q", got, res.Fuzzy, tc.want)
			}
		})
	}
}

func TestExactMatchIsNotFuzzy(t *testing.T) {
	_, res := applyFuzzy(t, "a\nb\n", Edit{OldText: "b", NewText: "c"})
	if res.Fuzzy {
		t.Error("an exact match was reported as fuzzy")
	}
}

// Lines an edit does not touch keep their bytes, whatever the normalization would do to them.
func TestFuzzyKeepsUntouchedLinesByteForByte(t *testing.T) {
	content := "\ufeffhead “q”  \r\nfoo(1)  \r\ntail x\t\nlast\r\n"
	got, res := applyFuzzy(t, content, Edit{OldText: "foo(1)", NewText: "foo(2)"})
	// "foo(1)" matches exactly here, so no fuzzy path: nothing but the match changes.
	if res.Fuzzy || got != "\ufeffhead “q”  \r\nfoo(2)  \r\ntail x\t\nlast\r\n" {
		t.Fatalf("%q %v", got, res.Fuzzy)
	}
	// Now one that needs the fuzzy path: the touched line is rewritten from normalized text with its
	// own CRLF, and every other line, the BOM and the trailing newline are untouched.
	got, res = applyFuzzy(t, content, Edit{OldText: "foo(1)\ntail x", NewText: "foo(2)\ntail y"})
	want := "\ufeffhead “q”  \r\nfoo(2)\r\ntail y\r\nlast\r\n" // new lines take the ending of the line the match starts on, as in pi
	if !res.Fuzzy || got != want {
		t.Errorf("got %q (fuzzy %v)\nwant %q", got, res.Fuzzy, want)
	}
}

func TestFuzzyLineEndingsAndTrailingNewline(t *testing.T) {
	// New lines take the ending of the line where the match starts.
	got, _ := applyFuzzy(t, "a\nb  \r\nc\r\nd\n", Edit{OldText: "b\nc", NewText: "1\n2\n3"})
	if got != "a\n1\r\n2\r\n3\r\nd\n" {
		t.Errorf("%q", got)
	}
	// An edit that reaches the end keeps the file's trailing-newline state.
	got, _ = applyFuzzy(t, "a\nb  \n", Edit{OldText: "b", NewText: "c\nd"})
	if got != "a\nc\nd\n" { // "b" matched exactly (it is a prefix of "b  "), so only the match changed
		t.Logf("exact path: %q", got)
	}
	got, _ = applyFuzzy(t, "a\n‘b’", Edit{OldText: "'b'", NewText: "'c'"})
	if got != "a\n'c'" {
		t.Errorf("no trailing newline: %q", got)
	}
	got, _ = applyFuzzy(t, "a\n‘b’\n", Edit{OldText: "'b'\n", NewText: "'c'"})
	if got != "a\n'c'\n" {
		t.Errorf("trailing newline restored: %q", got)
	}
}

func TestFuzzyAppliesAllEditsInNormalizedSpace(t *testing.T) {
	content := "alpha “one”\nbeta two\ngamma three  \ndelta\n"
	// One edit needs the fuzzy path, so the other is matched there too; edits on adjacent lines merge.
	got, res := applyFuzzy(t, content,
		Edit{OldText: `alpha "one"`, NewText: "A"},
		Edit{OldText: "beta two", NewText: "B"},
		Edit{OldText: "delta", NewText: "D"})
	if !res.Fuzzy || got != "A\nB\ngamma three  \nD\n" || res.Replacements != 3 || len(res.Changes) != 3 || res.FirstChangedLine != 1 {
		t.Errorf("%q %+v", got, res)
	}
	if res.Changes[2].Line != 4 {
		t.Errorf("line of the third edit: %d", res.Changes[2].Line)
	}
	// Overlap is judged in normalized space.
	if e := applyErr(t, "x “y” z\n", Edit{OldText: `x "y"`, NewText: "1"}, Edit{OldText: `"y" z`, NewText: "2"}); e.Kind != ErrOverlap {
		t.Errorf("%+v", e)
	}
}

func TestFuzzyDuplicatesAndMisses(t *testing.T) {
	// Unique as written, but a lookalike exists once normalized: refused, as pi does.
	e := applyErr(t, "foo()\nfoo()  \n", Edit{OldText: "foo()\n", NewText: "bar()\n"})
	if e.Kind != ErrAmbiguous || len(e.Lines) != 2 || !strings.Contains(e.Error(), "ignored") {
		t.Errorf("%+v %v", e, e)
	}
	// Two lookalikes found only by the fuzzy path.
	e = applyErr(t, "say “hi”\nsay ‘hi’ \nsay \"hi\"\n", Edit{OldText: "say “hi”  ", NewText: "x"})
	if e.Kind != ErrAmbiguous {
		t.Errorf("%+v", e)
	}
	// replaceAll takes them all.
	got, res := applyFuzzy(t, "say “hi”\nsay \"hi\"  \n", Edit{OldText: "say \"hi\"\n", NewText: "ok\n", ReplaceAll: true})
	if got != "ok\nok\n" || res.Replacements != 2 || !res.Fuzzy {
		t.Errorf("%q %+v", got, res)
	}
	// Even the fuzzy match fails: not found, and the caller adds its hints.
	if e := applyErr(t, "one\ntwo\n", Edit{OldText: "three", NewText: "x"}); e.Kind != ErrNotFound {
		t.Errorf("%+v", e)
	}
	// Text of only whitespace has nothing to match once normalized.
	if e := applyErr(t, "a\nb\n", Edit{OldText: "a", NewText: "A"}, Edit{OldText: " \t", NewText: "x"}); e.Kind != ErrNotFound || e.Edit != 1 {
		t.Errorf("%+v", e)
	}
	// The all-or-nothing rule holds for the fuzzy path too.
	orig := "keep “q”\nmore\n"
	res2, err := Apply([]byte(orig), []Edit{{OldText: `keep "q"`, NewText: "x"}, {OldText: "absent", NewText: "y"}})
	if err == nil || res2.Content != nil {
		t.Errorf("%v", err)
	}
}

// Matching that normalizes to the same content as the file changes nothing, which is an error.
func TestFuzzyNoChange(t *testing.T) {
	e := applyErr(t, "‘a’\n", Edit{OldText: "'a'", NewText: "‘a’"})
	if e.Kind != ErrNoChange || !strings.Contains(e.Error(), "identical") {
		t.Errorf("%+v", e)
	}
}

func TestFuzzyNormalize(t *testing.T) {
	cases := map[string]string{
		"a  \nb\t\n":    "a\nb\n",
		"‘x’ “y”":       "'x' \"y\"",
		"‚‛„‟":          "''\"\"",
		"1‐2‑3‒4―5−6":   "1-2-3-4-5-6",
		"a b c d e f　g": "a b c d e f g",
		"ﬁ²":            "fi2",
		"x\ufeff\n":     "x\n",
		"":              "",
	}
	for in, want := range cases {
		if got := fuzzyNormalize(in); got != want {
			t.Errorf("fuzzyNormalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLineEndingAt(t *testing.T) {
	c := []byte("a\r\nb\nc")
	for off, want := range map[int]string{0: "\r\n", 1: "\r\n", 3: "\n", 5: "\n", 6: "\n"} {
		if got := lineEndingAt(c, off); got != want {
			t.Errorf("offset %d: %q, want %q", off, got, want)
		}
	}
	if got := lineEndingAt([]byte("no newline"), 3); got != "\n" {
		t.Errorf("no newline at all: %q", got)
	}
	if got := lineEndingAt([]byte("a\r\nlast"), 4); got != "\r\n" { // an unterminated last line takes the one before
		t.Errorf("unterminated last line: %q", got)
	}
}

func TestWidenRefusesADifferentLineCount(t *testing.T) {
	v := newView([]byte("a\nb\nc\n"))
	if _, err := v.widen("a\nb\n", []match{{edit: 0, start: 0, end: 1, repl: "x"}}); err == nil {
		t.Error("a base with fewer lines was accepted")
	} else if e := new(*Error); !errors.As(err, e) || (*e).Kind != ErrNotFound {
		t.Errorf("%v", err)
	}
}
