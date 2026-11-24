package textwrap

import (
	"slices"
	"testing"
)

func TestWrap(t *testing.T) {
	got := Wrap("the quick brown fox jumps over the lazy dog", 10)
	want := []string{"the quick", "brown fox", "jumps over", "the lazy", "dog"}
	if !slices.Equal(got, want) {
		t.Errorf("Wrap = %q, want %q", got, want)
	}
	for _, l := range Wrap("aaa bbb ccc ddd eee fff ggg", 7) {
		if len(l) > 7 {
			t.Errorf("line %q is longer than 7", l)
		}
	}
}

func TestParagraphs(t *testing.T) {
	got := Wrap("one two\nthree\n\n\nfour   five", 20)
	want := []string{"one two three", "", "four five"}
	if !slices.Equal(got, want) {
		t.Errorf("Wrap = %q, want %q", got, want)
	}
}

func TestIndent(t *testing.T) {
	got := Indent([]string{"a", "", "b"}, "> ")
	if !slices.Equal(got, []string{"> a", "", "> b"}) {
		t.Errorf("Indent = %q", got)
	}
}
