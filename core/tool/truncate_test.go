package tool

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitLines(t *testing.T) {
	cases := map[string][]string{
		"":           nil,
		"a":          {"a"},
		"a\n":        {"a"},
		"a\nb":       {"a", "b"},
		"a\r\nb\r\n": {"a", "b"},
		"a\rb":       {"a", "b"},
		"\n":         {""},
		"a\n\nb\n":   {"a", "", "b"},
		"x\r\n\r\ny": {"x", "", "y"},
	}
	for in, want := range cases {
		got := SplitLines(in)
		if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
			t.Errorf("SplitLines(%q) = %q, want %q", in, got, want)
		}
	}
}

func numbered(n int) string {
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "line %d\n", i)
	}
	return sb.String()
}

func TestTruncateHead(t *testing.T) {
	tr := TruncateHead(numbered(10), 3, 1000)
	if tr.Text != "line 1\nline 2\nline 3" || !tr.Truncated || tr.KeptLines != 3 || tr.TotalLines != 10 || tr.OmittedLines != 7 {
		t.Errorf("line limit: %+v", tr)
	}
	tr = TruncateHead(numbered(10), 100, 20) // "line 1\nline 2\nline 3" is 20 bytes
	if tr.Text != "line 1\nline 2\nline 3" || tr.KeptBytes != 20 || tr.OmittedLines != 7 {
		t.Errorf("byte limit: %+v", tr)
	}
	tr = TruncateHead(numbered(3), 10, 1000)
	if tr.Truncated || tr.Text != "line 1\nline 2\nline 3" || tr.TotalBytes != 20 {
		t.Errorf("no truncation: %+v", tr)
	}
	tr = TruncateHead(strings.Repeat("x", 100)+"\nnext", 10, 10)
	if tr.Text != strings.Repeat("x", 10) || !tr.PartialLine || tr.KeptLines != 1 || tr.OmittedLines != 1 {
		t.Errorf("long first line: %+v", tr)
	}
	tr = TruncateHead("a\r\nb\r\n", 10, 100)
	if tr.Text != "a\nb" || tr.Truncated {
		t.Errorf("CRLF: %+v", tr)
	}
	if tr := TruncateHead("", 10, 10); tr.Text != "" || tr.Truncated || tr.TotalLines != 0 {
		t.Errorf("empty: %+v", tr)
	}
	if tr := TruncateHead("abc", 0, 10); tr.Text != "" || !tr.Truncated {
		t.Errorf("zero lines: %+v", tr)
	}
}

func TestTruncateTail(t *testing.T) {
	tr := TruncateTail(numbered(10), 2, 1000)
	if tr.Text != "line 9\nline 10" || tr.OmittedLines != 8 || tr.KeptLines != 2 {
		t.Errorf("line limit: %+v", tr)
	}
	tr = TruncateTail(numbered(10), 100, 14) // "line 9\nline 10" is 14 bytes
	if tr.Text != "line 9\nline 10" || tr.KeptBytes != 14 {
		t.Errorf("byte limit: %+v", tr)
	}
	tr = TruncateTail("first\n"+strings.Repeat("y", 50), 10, 8)
	if tr.Text != strings.Repeat("y", 8) || !tr.PartialLine || tr.OmittedLines != 1 {
		t.Errorf("long last line: %+v", tr)
	}
	if tr := TruncateTail("a\nb", 10, 10); tr.Truncated || tr.Text != "a\nb" {
		t.Errorf("no truncation: %+v", tr)
	}
}

func TestTruncateHeadTail(t *testing.T) {
	ht := TruncateHeadTail(numbered(100), 2, 3, 10_000)
	if ht.Head != "line 1\nline 2" || ht.Tail != "line 98\nline 99\nline 100" || ht.OmittedLines != 95 || !ht.Truncated || ht.TotalLines != 100 {
		t.Errorf("head+tail: %+v", ht)
	}
	ht = TruncateHeadTail(numbered(4), 2, 3, 10_000)
	if ht.Truncated || ht.Head != "line 1\nline 2\nline 3\nline 4" || ht.Tail != "" {
		t.Errorf("fits: %+v", ht)
	}
	// Few lines but too many bytes: the byte budget still applies.
	big := strings.Repeat("a", 1000) + "\n" + strings.Repeat("b", 1000)
	ht = TruncateHeadTail(big, 10, 10, 100)
	if !ht.Truncated || len(ht.Head)+len(ht.Tail) > 100 {
		t.Errorf("byte budget exceeded: %d+%d", len(ht.Head), len(ht.Tail))
	}
	if !strings.HasPrefix(ht.Head, "aaa") || !strings.HasSuffix(ht.Tail, "bbb") {
		t.Errorf("head %q tail %q", ht.Head[:5], ht.Tail)
	}
}

func TestTruncateLine(t *testing.T) {
	if s, cut := TruncateLine("héllo", 10); s != "héllo" || cut {
		t.Errorf("short: %q %v", s, cut)
	}
	if s, cut := TruncateLine("héllo wörld", 4); s != "héll" || !cut {
		t.Errorf("long: %q %v", s, cut)
	}
	if s, cut := TruncateLine("🚀🚀🚀", 2); s != "🚀🚀" || !cut {
		t.Errorf("emoji: %q %v", s, cut)
	}
	if s, cut := TruncateLine("abc", 0); s != "" || !cut {
		t.Errorf("zero: %q %v", s, cut)
	}
}

func TestCutUTF8(t *testing.T) {
	s := "a日本語🚀" // 1 + 3 + 3 + 3 + 4 bytes
	for n := 0; n <= len(s); n++ {
		p := CutUTF8(s, n)
		if !utf8.ValidString(p) || len(p) > n || !strings.HasPrefix(s, p) {
			t.Errorf("CutUTF8(%d) = %q", n, p)
		}
		q := CutUTF8Suffix(s, n)
		if !utf8.ValidString(q) || len(q) > n || !strings.HasSuffix(s, q) {
			t.Errorf("CutUTF8Suffix(%d) = %q", n, q)
		}
	}
	if CutUTF8("abc", -1) != "" || CutUTF8Suffix("abc", -1) != "" {
		t.Error("negative limits")
	}
	// Combining marks are separate runes; cuts land between them, never inside one.
	if p := CutUTF8("éé", 3); p != "é" {
		t.Errorf("combining: %q", p)
	}
}

func FuzzTruncate(f *testing.F) {
	for _, seed := range []string{"", "a\nb\nc", "日本語\r\n🚀\n", strings.Repeat("x\n", 50), "\r\r\n\n"} {
		f.Add(seed, 3, 10)
	}
	f.Fuzz(func(t *testing.T, s string, lines, bytes int) {
		if !utf8.ValidString(s) || lines < 0 || bytes < 0 || lines > 1000 || bytes > 100_000 {
			t.Skip()
		}
		for name, tr := range map[string]Truncation{"head": TruncateHead(s, lines, bytes), "tail": TruncateTail(s, lines, bytes)} {
			if len(tr.Text) > bytes || tr.KeptLines > max(lines, 0) || !utf8.ValidString(tr.Text) || strings.Contains(tr.Text, "\r") {
				t.Fatalf("%s(%q, %d, %d) = %+v", name, s, lines, bytes, tr)
			}
			if tr.KeptLines+tr.OmittedLines != tr.TotalLines {
				t.Fatalf("%s line accounting: %+v", name, tr)
			}
		}
		ht := TruncateHeadTail(s, lines, lines, bytes)
		if len(ht.Head)+len(ht.Tail) > max(bytes, len(NormalizeNewlines(s))) || !utf8.ValidString(ht.Head) || !utf8.ValidString(ht.Tail) {
			t.Fatalf("headtail(%q) = %+v", s, ht)
		}
		if ht.Truncated && len(ht.Head)+len(ht.Tail) > bytes {
			t.Fatalf("headtail over budget: %+v", ht)
		}
	})
}
