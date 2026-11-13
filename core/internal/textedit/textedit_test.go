package textedit

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func apply(t *testing.T, content string, edits ...Edit) string {
	t.Helper()
	res, err := Apply([]byte(content), edits)
	if err != nil {
		t.Fatalf("Apply(%q): %v", content, err)
	}
	return string(res.Content)
}

func applyErr(t *testing.T, content string, edits ...Edit) *Error {
	t.Helper()
	_, err := Apply([]byte(content), edits)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("Apply(%q) err = %v, want *Error", content, err)
	}
	return e
}

func TestApplyBasics(t *testing.T) {
	got := apply(t, "func a() {}\nfunc b() {}\n", Edit{OldText: "b()", NewText: "bee()"})
	if got != "func a() {}\nfunc bee() {}\n" {
		t.Errorf("%q", got)
	}
	res, _ := Apply([]byte("x\ny\nz\n"), []Edit{{OldText: "z", NewText: "Z"}, {OldText: "y", NewText: "Y"}})
	if string(res.Content) != "x\nY\nZ\n" || res.Replacements != 2 || res.FirstChangedLine != 2 ||
		res.Changes[0].Line != 3 || res.Changes[1].Line != 2 {
		t.Errorf("multi-edit %+v", res)
	}
}

func TestEditsMatchOriginalNotIntermediate(t *testing.T) {
	// The second edit's oldText exists only in the original, not after the first edit.
	got := apply(t, "alpha beta", Edit{OldText: "alpha", NewText: "beta"}, Edit{OldText: "beta", NewText: "gamma"})
	if got != "beta gamma" {
		t.Errorf("%q", got)
	}
}

func TestLineEndingsPreserved(t *testing.T) {
	cases := []struct{ name, in, old, repl, want string }{
		{"crlf", "a\r\nb\r\nc\r\n", "b", "B", "a\r\nB\r\nc\r\n"},
		{"crlf multi-line old/new in LF", "a\r\nb\r\nc\r\n", "a\nb", "x\ny\nz", "x\r\ny\r\nz\r\nc\r\n"},
		{"crlf old/new sent as CRLF", "a\r\nb\r\n", "a\r\nb", "q\r\nr", "q\r\nr\r\n"},
		{"lf", "a\nb\n", "a\nb", "c\r\nd", "c\nd\n"},
		{"mixed keeps other lines", "one\r\ntwo\nthree\r\nfour\n", "three", "3", "one\r\ntwo\n3\r\nfour\n"},
		{"lone cr untouched", "a\rb\nc\n", "c", "C", "a\rb\nC\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := apply(t, tc.in, Edit{OldText: tc.old, NewText: tc.repl}); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBOMPreserved(t *testing.T) {
	got := apply(t, "\ufeffpackage a\n", Edit{OldText: "package a", NewText: "package b"})
	if got != "\ufeffpackage b\n" {
		t.Errorf("%q", got)
	}
	// U+FEFF in the middle of a file without a BOM is ordinary content.
	if got := apply(t, "a\ufeffb", Edit{OldText: "\ufeff", NewText: "-"}); got != "a-b" {
		t.Errorf("mid-file U+FEFF: %q", got)
	}
	// A model quoting the BOM in oldText still matches.
	if got := apply(t, "\ufefffirst\n", Edit{OldText: "\ufefffirst", NewText: "1st"}); got != "\ufeff1st\n" {
		t.Errorf("%q", got)
	}
}

func TestTrailingNewlinePreserved(t *testing.T) {
	cases := []struct{ in, old, repl, want string }{
		{"a\nb\n", "b\n", "c", "a\nc\n"},           // edit removed the final newline: restored
		{"a\nb", "b", "c\n", "a\nc"},               // edit added one to a file without: removed
		{"a\r\nb\r\n", "b\r\n", "c", "a\r\nc\r\n"}, // with CRLF
		{"a\nb\n", "a\nb\n", "", ""},               // deleting everything leaves an empty file
		{"x\n", "x", "y", "y\n"},                   // ordinary edit near the end
		{"a\nb\nc", "a", "A\n", "A\n\nb\nc"},       // edits away from the end are untouched
	}
	for _, tc := range cases {
		if got := apply(t, tc.in, Edit{OldText: tc.old, NewText: tc.repl}); got != tc.want {
			t.Errorf("Apply(%q, %q->%q) = %q, want %q", tc.in, tc.old, tc.repl, got, tc.want)
		}
	}
}

func TestReplaceAll(t *testing.T) {
	res, err := Apply([]byte("x = 1\nx = 2\nx = 3\n"), []Edit{{OldText: "x =", NewText: "y =", ReplaceAll: true}})
	if err != nil || string(res.Content) != "y = 1\ny = 2\ny = 3\n" || res.Replacements != 3 || res.Changes[0].Count != 3 {
		t.Errorf("%+v %v", res, err)
	}
	// Non-overlapping occurrences only.
	if got := apply(t, "aaaa", Edit{OldText: "aa", NewText: "b", ReplaceAll: true}); got != "bb" {
		t.Errorf("%q", got)
	}
}

func TestErrors(t *testing.T) {
	e := applyErr(t, "a\nb\na\n", Edit{OldText: "a", NewText: "z"})
	if e.Kind != ErrAmbiguous || len(e.Lines) != 2 || e.Lines[0] != 1 || e.Lines[1] != 3 ||
		!strings.Contains(e.Error(), "matches 2 times (lines 1, 3)") || !strings.Contains(e.Error(), "replaceAll") {
		t.Errorf("ambiguous: %+v %q", e, e.Error())
	}
	if e := applyErr(t, "abc", Edit{OldText: "zzz", NewText: "y"}); e.Kind != ErrNotFound || !strings.Contains(e.Error(), "edits[0].oldText was not found") {
		t.Errorf("not found: %q", e.Error())
	}
	if e := applyErr(t, "abc", Edit{OldText: "", NewText: "y"}); e.Kind != ErrEmptyOld {
		t.Errorf("empty: %+v", e)
	}
	if e := applyErr(t, "abc", Edit{OldText: "b", NewText: "b"}); e.Kind != ErrNoChange {
		t.Errorf("no change: %+v", e)
	}
	if e := applyErr(t, "abc", Edit{OldText: "b\r\n", NewText: "b\n"}); e.Kind != ErrNoChange {
		t.Errorf("CRLF-only difference is no change: %+v", e)
	}
	e = applyErr(t, "hello world", Edit{OldText: "x", NewText: "y"}, Edit{OldText: "lo wo", NewText: "-"}, Edit{OldText: "hello", NewText: "hi"})
	if e.Kind != ErrNotFound || e.Edit != 0 {
		t.Errorf("first failing edit reported: %+v", e)
	}
	e = applyErr(t, "hello world", Edit{OldText: "lo wo", NewText: "-"}, Edit{OldText: "hello", NewText: "hi"})
	if e.Kind != ErrOverlap || e.Edit != 0 || e.Other != 1 || !strings.Contains(e.Error(), "edits[0] and edits[1] overlap") {
		t.Errorf("overlap: %+v %q", e, e.Error())
	}
	if _, err := Apply([]byte("x"), nil); err == nil {
		t.Error("no edits accepted")
	}
	// Adjacent (touching) edits are fine.
	if got := apply(t, "abcd", Edit{OldText: "ab", NewText: "1"}, Edit{OldText: "cd", NewText: "2"}); got != "12" {
		t.Errorf("adjacent: %q", got)
	}
}

func TestAllOrNothing(t *testing.T) {
	orig := []byte("one\ntwo\n")
	res, err := Apply(orig, []Edit{{OldText: "one", NewText: "1"}, {OldText: "missing", NewText: "x"}})
	if err == nil || res.Content != nil || string(orig) != "one\ntwo\n" {
		t.Errorf("partial apply: %q %v", res.Content, err)
	}
}

func TestUnicode(t *testing.T) {
	got := apply(t, "na\u00efve caf\u00e9 \U0001F680\n\u00e9\n", Edit{OldText: "caf\u00e9 \U0001F680", NewText: "\u65e5\u672c\u8a9e"})
	if got != "na\u00efve \u65e5\u672c\u8a9e\n\u00e9\n" {
		t.Errorf("%q", got)
	}
	// A precomposed e-acute and a decomposed one are the same text to pi's duplicate check (NFKC), so an
	// oldText that matches one of them exactly is still ambiguous (D-058).
	if e := applyErr(t, "caf\u00e9\ncafe\u0301\n", Edit{OldText: "caf\u00e9", NewText: "tea"}); e.Kind != ErrAmbiguous || len(e.Lines) != 2 {
		t.Errorf("%+v", e)
	}
	res, _ := Apply([]byte("\u65e5\u672c\n\u8a9e\n\u8a9e\n"), []Edit{{OldText: "\u8a9e", NewText: "x", ReplaceAll: true}})
	if res.Changes[0].Line != 2 {
		t.Errorf("line of first match %d", res.Changes[0].Line)
	}
}

func TestDetect(t *testing.T) {
	cases := map[string]Format{
		"":              {EOL: "\n"},
		"a\n":           {EOL: "\n", TrailingNewline: true},
		"a\r\nb\r\n":    {EOL: "\r\n", TrailingNewline: true},
		"a\r\nb\nc\r\n": {EOL: "\r\n", Mixed: true, TrailingNewline: true},
		"a\nb\nc\r\n":   {EOL: "\n", Mixed: true, TrailingNewline: true},
		"\ufeffx":       {BOM: true, EOL: "\n"},
	}
	for in, want := range cases {
		if got := Detect([]byte(in)); got != want {
			t.Errorf("Detect(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestOrigOffsetMapping(t *testing.T) {
	v := newView([]byte("\ufeffa\r\nb\r\nc"))
	if v.norm != "a\nb\nc" {
		t.Fatalf("norm %q", v.norm)
	}
	// boundaries: 0|a|1|\n|2|b|3|\n|4|c|5
	want := []int{3, 4, 6, 7, 9, 10}
	for n, w := range want {
		if got := v.origOffset(n); got != w {
			t.Errorf("origOffset(%d) = %d, want %d", n, got, w)
		}
	}
}

// FuzzApplyInverse: replacing a unique single-line snippet and then replacing it back
// restores the original bytes, for LF, CRLF, BOM, and unicode content.
func FuzzApplyInverse(f *testing.F) {
	for _, s := range []string{"alpha\nbeta\ngamma\n", "a\r\nb\r\nc", "\ufeffhéllo\nwörld 🚀\n", "x", "one two three"} {
		f.Add(s, 1, 3, "REPL")
	}
	f.Fuzz(func(t *testing.T, content string, start, length int, repl string) {
		if !utf8.ValidString(content) || !utf8.ValidString(repl) || len(content) == 0 || start < 0 || length <= 0 {
			t.Skip()
		}
		v := newView([]byte(content))
		if start >= len(v.norm) {
			t.Skip()
		}
		end := min(start+length, len(v.norm))
		old := v.norm[start:end]
		if !utf8.ValidString(old) || strings.ContainsAny(old, "\r\n") || strings.ContainsAny(repl, "\r\n\ufeff") ||
			old == repl || repl == "" || strings.Count(v.norm, old) != 1 {
			t.Skip()
		}
		// Uniqueness is judged in normalized space (D-058): a snippet with a lookalike is refused.
		if o := fuzzyNormalize(old); o == "" || strings.Count(fuzzyNormalize(v.norm), o) != 1 {
			t.Skip()
		}
		res, err := Apply([]byte(content), []Edit{{OldText: old, NewText: repl}})
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if overlapping(string(res.Content), repl) != 1 {
			t.Skip() // the inverse would be ambiguous (counting overlapping occurrences)
		}
		if r := fuzzyNormalize(repl); r == "" || strings.Count(fuzzyNormalize(newView(res.Content).norm), r) != 1 {
			t.Skip() // ... or ambiguous once normalized
		}
		back, err := Apply(res.Content, []Edit{{OldText: repl, NewText: old}})
		if err != nil {
			t.Fatalf("inverse: %v", err)
		}
		if !bytes.Equal(back.Content, []byte(content)) {
			t.Fatalf("round trip changed bytes:\n%q\n%q", content, back.Content)
		}
	})
}

// overlapping counts occurrences of sub in s, including overlapping ones.
func overlapping(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}
