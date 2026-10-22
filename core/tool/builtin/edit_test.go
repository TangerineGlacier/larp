package builtin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

type ed struct {
	OldText    string `json:"oldText"`
	NewText    string `json:"newText"`
	ReplaceAll bool   `json:"replaceAll,omitempty"`
}

func editArgs(path string, edits ...ed) string {
	return `{"path":` + mustJSON(path) + `,"edits":` + mustJSON(edits) + `}`
}

func TestEditBasic(t *testing.T) {
	te := newEnv(t)
	te.write("m.go", "package m\n\nfunc Add(a, b int) int {\n\treturn a\n}\n")
	res := te.call(Edit(Options{}), editArgs("m.go", ed{"\treturn a\n", "\treturn a + b\n", false}))
	if res.IsError || res.Content.Text() != "Edited m.go: 1 replacement, first change at line 4." {
		t.Fatalf("%q", res.Content.Text())
	}
	if got := te.readFile("m.go"); got != "package m\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n" {
		t.Errorf("content %q", got)
	}
	d := details[EditDetails](t, res)
	if d.Path != "m.go" || d.Replacements != 1 || d.FirstChangedLine != 4 ||
		!strings.Contains(d.Diff, "--- a/m.go") || !strings.Contains(d.Diff, "-\treturn a\n+\treturn a + b") {
		t.Errorf("details %+v", d)
	}
}

func TestEditMultiAndReplaceAll(t *testing.T) {
	te := newEnv(t)
	te.write("c.txt", "x=1\ny=2\nx=3\n")
	res := te.call(Edit(Options{}), editArgs("c.txt", ed{"y=2", "y=20", false}, ed{"x=", "X=", true}))
	if res.IsError || te.readFile("c.txt") != "X=1\ny=20\nX=3\n" || details[EditDetails](t, res).Replacements != 3 {
		t.Errorf("%q / %q", res.Content.Text(), te.readFile("c.txt"))
	}
	if !strings.Contains(res.Content.Text(), "3 replacements") {
		t.Errorf("%q", res.Content.Text())
	}
}

func TestEditPreservesEncoding(t *testing.T) {
	te := newEnv(t)
	cases := map[string][2]string{
		"crlf.txt":  {"a\r\nb\r\n", "a\r\nB\r\n"},
		"bom.txt":   {"\ufeffa\nb\n", "\ufeffa\nB\n"},
		"nonl.txt":  {"a\nb", "a\nB"},
		"mixed.txt": {"a\r\nb\nc\r\n", "a\r\nB\nc\r\n"},
	}
	for name, c := range cases {
		te.write(name, c[0])
		if res := te.call(Edit(Options{}), editArgs(name, ed{"b", "B", false})); res.IsError {
			t.Errorf("%s: %q", name, res.Content.Text())
			continue
		}
		if got := te.readFile(name); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
	te.write("uni.txt", "naïve 🚀 e\u0301\n")
	te.call(Edit(Options{}), editArgs("uni.txt", ed{"🚀", "日本", false}))
	if got := te.readFile("uni.txt"); got != "naïve 日本 e\u0301\n" {
		t.Errorf("unicode: %q", got)
	}
	d := details[EditDetails](t, te.call(Edit(Options{}), editArgs("crlf.txt", ed{"a", "A", false})))
	if strings.Contains(d.Diff, "\r") {
		t.Error("diff should show normalized line endings")
	}
}

func TestEditFailures(t *testing.T) {
	te := newEnv(t)
	te.write("f.go", "func main() {\n\tfmt.Println(\"x\")\n}\nfunc main() {}\n")
	te.write("empty.txt", "")
	te.write("bin.dat", "a\x00b")
	cases := []struct{ args, want string }{
		{editArgs("missing.go", ed{"a", "b", false}), "File not found: missing.go. To create a new file, use write."},
		{editArgs("f.go", ed{"func main()", "func Main()", false}), "matches 2 times (lines 1, 4)"},
		{editArgs("f.go", ed{"    fmt.Println(\"x\")", "y", false}), "only if whitespace is ignored"},
		{editArgs("f.go", ed{"nothing like this", "y", false}), "Read the file again"},
		{editArgs("f.go", ed{"fmt.Println", "x", false}, ed{"Println(\"x\")", "y", false}), "overlap"},
		{editArgs("empty.txt", ed{"a", "b", false}), "was not found"},
		{editArgs("bin.dat", ed{"a", "b", false}), "binary file"},
		{`{"path":"f.go","edits":[]}`, "minItems"},
		{`{"path":"f.go","edits":[{"oldText":"","newText":"x"}]}`, "minLength"},
		{editArgs("f.go", ed{"same", "same", false}), "identical"},
	}
	for _, c := range cases {
		res := te.call(Edit(Options{}), c.args)
		if !res.IsError || !strings.Contains(res.Content.Text(), c.want) {
			t.Errorf("%s:\n%q\nwant %q", c.args, res.Content.Text(), c.want)
		}
	}
	if te.readFile("f.go") != "func main() {\n\tfmt.Println(\"x\")\n}\nfunc main() {}\n" {
		t.Error("a failed edit changed the file")
	}
	if res := te.call(Edit(Options{}), editArgs("f.go", ed{"zzz", "y", false})); !strings.HasPrefix(res.Content.Text(), "No changes were made to f.go.") {
		t.Errorf("%q", res.Content.Text())
	}
}

func TestEditStaleAndNeverRead(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "one\n")
	// Never read: allowed (exact match guards it).
	if res := te.call(Edit(Options{}), editArgs("a.txt", ed{"one", "two", false})); res.IsError {
		t.Fatalf("never-read edit: %q", res.Content.Text())
	}
	// Our own edit is recorded: a second edit works without re-reading.
	if res := te.call(Edit(Options{}), editArgs("a.txt", ed{"two", "three", false})); res.IsError {
		t.Fatalf("second edit: %q", res.Content.Text())
	}
	te.write("a.txt", "changed by someone else\n")
	res := te.call(Edit(Options{}), editArgs("a.txt", ed{"changed", "x", false}))
	if !res.IsError || !strings.Contains(res.Content.Text(), "changed on disk") || te.readFile("a.txt") != "changed by someone else\n" {
		t.Errorf("stale: %q", res.Content.Text())
	}
}

func TestEditOutsideCWDAndDirectories(t *testing.T) {
	te := newEnv(t)
	other := newEnv(t)
	p := other.write("x.txt", "a")
	if res := te.call(Edit(Options{}), editArgs(p, ed{"a", "b", false})); !res.IsError || !strings.Contains(res.Content.Text(), "outside the working directory") {
		t.Errorf("%q", res.Content.Text())
	}
	if res := te.call(Edit(Options{AllowWritesOutsideCWD: true}), editArgs(p, ed{"a", "b", false})); res.IsError {
		t.Errorf("allowed: %q", res.Content.Text())
	}
	te.write("d/f", "x")
	if res := te.call(Edit(Options{}), editArgs("d", ed{"a", "b", false})); !res.IsError || !strings.Contains(res.Content.Text(), "not a regular file") {
		t.Errorf("dir: %q", res.Content.Text())
	}
	if c := Edit(Options{}).Concurrency(json.RawMessage(editArgs("d/f", ed{"a", "b", false})), te.tc); c.Mode != contract.ConcurrencyKeyed {
		t.Errorf("concurrency %+v", c)
	}
}

func TestEditTooLarge(t *testing.T) {
	te := newEnv(t)
	p := te.path("big.txt")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(editMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if res := te.call(Edit(Options{}), editArgs("big.txt", ed{"a", "b", false})); !res.IsError || !strings.Contains(res.Content.Text(), "Use bash") {
		t.Errorf("%q", res.Content.Text())
	}
}

func TestWriteOverwriteHasDiff(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "old line\n")
	te.call(Read(), readArgs("a.txt", ""))
	d := details[WriteDetails](t, te.call(Write(Options{}), writeArgs("a.txt", "new line\n")))
	if !strings.Contains(d.Diff, "-old line\n+new line") {
		t.Errorf("diff %q", d.Diff)
	}
	created := details[WriteDetails](t, te.call(Write(Options{}), writeArgs("b.txt", "x")))
	if created.Diff != "" {
		t.Errorf("new file diff %q", created.Diff)
	}
}

func TestUnifiedDiffTruncation(t *testing.T) {
	big := strings.Repeat("line of text\n", 20000)
	d, cut := unifiedDiff("x", []byte(big), []byte(strings.ToUpper(big)))
	if !cut || len(d) > maxDiffBytes+40 || !strings.HasSuffix(d, "[diff truncated]\n") {
		t.Errorf("cut=%v len=%d", cut, len(d))
	}
	if d, cut := unifiedDiff("x", []byte("a\n"), []byte("a\n")); d != "" || cut {
		t.Errorf("identical: %q", d)
	}
}
