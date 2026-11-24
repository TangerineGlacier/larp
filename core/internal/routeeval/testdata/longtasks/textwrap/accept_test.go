package textwrap

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func check(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", name, got, want)
	}
}

func TestAcceptance(t *testing.T) {
	check(t, "ascii", Wrap("aaa bbb ccc ddd", 7), []string{"aaa bbb", "ccc ddd"})
	check(t, "runes", Wrap("café crème brûlée déjà vu", 10), []string{"café crème", "brûlée", "déjà vu"})
	if w := Width([]string{"héllo", "ab"}); w != 5 {
		t.Errorf("Width counts runes: %d", w)
	}
	check(t, "long word", Wrap("a supercalifragilistic b", 6), []string{"a", "superc", "alifra", "gilist", "ic b"})
	check(t, "long rune word", Wrap("ééééééé", 3), []string{"ééé", "ééé", "é"})
	check(t, "justify", Justify("the quick brown fox jumps over the lazy dog", 12),
		[]string{"the    quick", "brown    fox", "jumps   over", "the lazy dog"})
	check(t, "justify paragraphs", Justify("aa b c\n\nd ee f g", 8), []string{"aa b c", "", "d ee f g"})
	check(t, "justify left gaps first", Justify("a b c d e f g h", 9), []string{"a b c d e", "f g h"})
	check(t, "justify spread", Justify("ab c d efgh", 7), []string{"ab  c d", "efgh"})
	check(t, "justify single word", Justify("abcdef gh", 7), []string{"abcdef", "gh"})
	for _, l := range Justify("une très longue phrase à justifier ici", 14) {
		if utf8.RuneCountInString(l) > 14 {
			t.Errorf("justified line %q is too long", l)
		}
	}
	check(t, "bullets", Bullets([]string{"first item here", "second"}, 9),
		[]string{"- first", "  item", "  here", "- second"})
	check(t, "bullets fit", Bullets([]string{"a b c", "d"}, 20), []string{"- a b c", "- d"})
}
