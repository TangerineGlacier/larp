package builtin

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func TestLsOrderingMarkersAndSizes(t *testing.T) {
	te := newEnv(t)
	te.write("zeta.go", strings.Repeat("x", 1536))
	te.write("Alpha.txt", "abc")
	te.write("beta.md", "")
	te.write("src/x.go", "x")
	te.write("Docs/y.md", "y")
	te.write(".hidden", "h")
	te.write(".git/HEAD", "ref")
	hasLink := os.Symlink(te.path("zeta.go"), te.path("link.go")) == nil

	res := te.call(Ls(), `{}`)
	want := []string{"Docs/", "src/", "Alpha.txt  3 B", "beta.md  0 B"}
	if hasLink {
		want = append(want, "link.go@")
	}
	want = append(want, "zeta.go  1.5 KB")
	if res.IsError || res.Content.Text() != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", res.Content.Text(), strings.Join(want, "\n"))
	}
	d := details[LsDetails](t, res)
	if d.Path != "." || d.Total != len(want) || d.Entries[0].Type != contract.TypeDir || d.Entries[2].Size != 3 {
		t.Errorf("details %+v", d)
	}

	all := te.call(Ls(), `{"all":true}`)
	if !strings.HasPrefix(all.Content.Text(), ".git/\nDocs/") || !strings.Contains(all.Content.Text(), ".hidden  1 B") {
		t.Errorf("all:\n%s", all.Content.Text())
	}
	sub := te.call(Ls(), `{"path":"src"}`)
	if sub.Content.Text() != "x.go  1 B" || details[LsDetails](t, sub).Path != "src" {
		t.Errorf("subdir: %q", sub.Content.Text())
	}
}

func TestLsErrorsAndEmpty(t *testing.T) {
	te := newEnv(t)
	te.write("f.txt", "x")
	if err := os.Mkdir(te.path("empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		`{"path":"nope"}`:  "Directory not found: nope",
		`{"path":"f.txt"}`: "is a file, not a directory",
		`{"path":""}`:      "",
		`{"bogus":1}`:      "additional properties",
	}
	for args, want := range cases {
		res := te.call(Ls(), args)
		if want == "" {
			if res.IsError {
				t.Errorf("%s: %q", args, res.Content.Text())
			}
			continue
		}
		if !res.IsError || !strings.Contains(res.Content.Text(), want) {
			t.Errorf("%s: %q, want %q", args, res.Content.Text(), want)
		}
	}
	if res := te.call(Ls(), `{"path":"empty"}`); res.IsError || res.Content.Text() != "(empty is empty)" {
		t.Errorf("empty dir: %q", res.Content.Text())
	}
	te.tc.Env = nil
	if res := te.call(Ls(), `{}`); !res.IsError {
		t.Error("no env accepted")
	}
}

func TestLsCap(t *testing.T) {
	te := newEnv(t)
	for i := range 510 {
		te.write(fmt.Sprintf("f%03d.txt", i), "")
	}
	res := te.call(Ls(), `{}`)
	lines := strings.Split(res.Content.Text(), "\n")
	if len(lines) != 501 || lines[500] != "[10 more entries not shown]" {
		t.Errorf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
	if d := details[LsDetails](t, res); len(d.Entries) != 500 || d.Total != 510 {
		t.Errorf("details: %d entries, total %d", len(d.Entries), d.Total)
	}
	if c := Ls().Concurrency(json.RawMessage(`{}`), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("concurrency %+v", c)
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB", 2 << 40: "2.0 TB", 1 << 62: "4096.0 PB"} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
