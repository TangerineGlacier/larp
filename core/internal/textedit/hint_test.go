package textedit

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const goFile = "package main\n\nfunc main() {\n\tif ok {\n\t\tfmt.Println(\"hi\")  \n\t}\n}\n"

func TestHintIndentation(t *testing.T) {
	h := Hint([]byte(goFile), "if ok {\n    fmt.Println(\"hi\")\n}")
	if !strings.Contains(h, "lines 4–6 only if whitespace is ignored") || !strings.Contains(h, "line 1 is indented with tabs in the file but no indentation in oldText") {
		t.Errorf("hint:\n%s", h)
	}
	if !strings.Contains(h, "     4\t\tif ok {") {
		t.Errorf("hint must show the exact text:\n%s", h)
	}
	h = Hint([]byte(goFile), "\tif ok {\n\t    fmt.Println(\"hi\")")
	if !strings.Contains(h, "line 2 is indented with tabs in the file but mixed tabs and spaces") {
		t.Errorf("mixed indent:\n%s", h)
	}
	h = Hint([]byte(goFile), "\t\tfmt.Println(\"hi\")")
	if !strings.Contains(h, "trailing whitespace") {
		t.Errorf("trailing:\n%s", h)
	}
	h = Hint([]byte("a  b\n"), "a b")
	if !strings.Contains(h, "spacing inside the line") {
		t.Errorf("inner spacing:\n%s", h)
	}
	h = Hint([]byte("  x\n"), "    x")
	if !strings.Contains(h, "indented by 2 characters in the file but 4") {
		t.Errorf("indent width:\n%s", h)
	}
}

func TestHintSpecialCharacters(t *testing.T) {
	content := "msg := “hello” — world\nnext\n"
	h := Hint([]byte(content), `msg := "hello" - world`)
	if !strings.Contains(h, "only if special characters are ignored") || !strings.Contains(h, "U+201C") {
		t.Errorf("hint:\n%s", h)
	}
	h = Hint([]byte("a\u00a0b\n"), "a b")
	if !strings.Contains(h, "whitespace") && !strings.Contains(h, "U+00A0") {
		t.Errorf("nbsp:\n%s", h)
	}
	h = Hint([]byte("ﬁle\n"), "file") // NFKC ligature
	if !strings.Contains(h, "special characters") {
		t.Errorf("ligature:\n%s", h)
	}
}

func TestHintNearestWindow(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&sb, "line number %d of the file\n", i)
	}
	sb.WriteString("func compute(total int) int {\n\treturn total * 2\n}\n")
	h := Hint([]byte(sb.String()), "func compute(sum int) int {\n\treturn sum * 2\n}")
	if !strings.Contains(h, "closest text is at lines 31–33") || !strings.Contains(h, "    31\tfunc compute(total int) int {") ||
		!strings.Contains(h, "    28\t") || strings.Contains(h, "    27\t") {
		t.Errorf("hint:\n%s", h)
	}
	if h := Hint([]byte(sb.String()), "completely unrelated text here"); h != "" {
		t.Errorf("unrelated text got a hint:\n%s", h)
	}
	if h := Hint([]byte("abc\n"), "   \n"); h != "" {
		t.Errorf("blank oldText: %q", h)
	}
	// Windows near the end of the file are shorter than oldText; missing lines count as
	// dissimilar, so a short match does not reach the threshold.
	if h := Hint([]byte("alpha beta\n"), "alpha beta gamma\nmore\nlines"); h != "" {
		t.Errorf("short tail window:\n%s", h)
	}
}

func TestHintLargeFileWhitespaceOnly(t *testing.T) {
	big := strings.Repeat("filler line that is fairly long to grow the file quickly\n", 20000) + "\tvalue := 1\n"
	if h := Hint([]byte(big), "value := 1"); !strings.Contains(h, "whitespace") {
		t.Errorf("whitespace hint must work on big files: %q", h)
	}
	if h := Hint([]byte(big), "valeu := 1"); h != "" {
		t.Errorf("big files get no fuzzy hint: %q", h)
	}
}

func TestHintFast(t *testing.T) {
	var sb strings.Builder
	for i := range 10000 {
		fmt.Fprintf(&sb, "\tresult%d := compute(input%d, options) // step %d\n", i, i, i)
	}
	content := []byte(sb.String())
	old := "result5000 := compute(input5000, opts)\nresult5001 := compute(input5001, opts)\nfoo\nbar\nbaz"
	start := time.Now()
	Hint(content, old)
	if d := time.Since(start); !raceEnabled && d > 200*time.Millisecond { // ~30ms measured; generous for CI
		t.Errorf("hint on 10k lines took %s", d)
	}
}

func BenchmarkHint10kLines(b *testing.B) {
	var sb strings.Builder
	for i := range 10000 {
		fmt.Fprintf(&sb, "\tresult%d := compute(input%d, options) // step %d\n", i, i, i)
	}
	content := []byte(sb.String())
	old := "result5000 := compute(input5000, opts)\nresult5001 := compute(input5001, opts)\nfoo\nbar\nbaz"
	for b.Loop() {
		Hint(content, old)
	}
}

func TestDice(t *testing.T) {
	if dice(nil, nil) != 1 || dice(bigrams("abc"), nil) != 0 || dice(bigrams("abcd"), bigrams("abcd")) != 1 {
		t.Error("dice basics")
	}
	if got := bigrams("x"); len(got) != 1 {
		t.Errorf("single rune bigrams %v", got)
	}
	if describeCharDiff("abc", "abc") != "the special characters differ" {
		t.Error("no diff text")
	}
	if describeWhitespace([]string{"a"}, []string{"a"}) != "the line breaks differ" {
		t.Error("no whitespace diff text")
	}
}
