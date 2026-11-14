package builtin

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// ls follows pi: alphabetical and case-insensitive with files and directories mixed, "/" after directories,
// dotfiles included.
func TestLsOrderingAndMarkers(t *testing.T) {
	te := newEnv(t)
	te.write("zeta.go", strings.Repeat("x", 1536))
	te.write("Alpha.txt", "abc")
	te.write("beta.md", "")
	te.write("src/x.go", "x")
	te.write("Docs/y.md", "y")
	te.write(".hidden", "h")
	te.write(".git/HEAD", "ref")
	linked := os.Symlink(te.path("src"), te.path("srclink")) == nil
	brokenCount := 0
	if os.Symlink(te.path("missing"), te.path("broken")) == nil {
		brokenCount = 1 // listed in Total, but skipped in the output: pi skips entries it cannot stat
	}

	res := te.call(Ls(), `{}`)
	want := []string{".git/", ".hidden", "Alpha.txt", "beta.md", "Docs/", "src/"}
	if linked {
		want = append(want, "srclink/") // a link to a directory is one
	}
	want = append(want, "zeta.go")
	if res.IsError || res.Content.Text() != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", res.Content.Text(), strings.Join(want, "\n"))
	}
	d := details[LsDetails](t, res)
	if d.Path != "." || d.Total != len(want)+brokenCount || d.EntryLimitReached != 0 || d.BytesTruncated {
		t.Errorf("details %+v", d)
	}
	sub := te.call(Ls(), `{"path":"src"}`)
	if sub.Content.Text() != "x.go" || details[LsDetails](t, sub).Path != "src" {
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
		`{"path":"nope"}`:  "Path not found: nope",
		`{"path":"f.txt"}`: "Not a directory: f.txt",
		`{"path":""}`:      "",
		`{"bogus":1}`:      "additional properties",
		`{"limit":0}`:      "minimum",
		`{"all":true}`:     "additional properties", // dotfiles are always listed now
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
	if res := te.call(Ls(), `{"path":"empty"}`); res.IsError || res.Content.Text() != "(empty directory)" {
		t.Errorf("empty dir: %q", res.Content.Text())
	}
	te.tc.Env = nil
	if res := te.call(Ls(), `{}`); !res.IsError {
		t.Error("no env accepted")
	}
}

func TestLsLimitAndByteLimit(t *testing.T) {
	te := newEnv(t)
	for i := range 510 {
		te.write(fmt.Sprintf("f%03d.txt", i), "")
	}
	res := te.call(Ls(), `{}`)
	lines := strings.Split(res.Content.Text(), "\n")
	if len(lines) != 502 || lines[500] != "" || lines[501] != "[500 entries limit reached. Use limit=1000 for more]" {
		t.Errorf("%d lines, tail %q", len(lines), lines[len(lines)-2:])
	}
	if d := details[LsDetails](t, res); len(d.Entries) != 500 || d.Total != 510 || d.EntryLimitReached != 500 {
		t.Errorf("details: %d entries, %+v", len(d.Entries), d)
	}
	few := te.call(Ls(), `{"limit":3}`)
	if few.Content.Text() != "f000.txt\nf001.txt\nf002.txt\n\n[3 entries limit reached. Use limit=6 for more]" {
		t.Errorf("%q", few.Content.Text())
	}
	if all := te.call(Ls(), `{"limit":510}`); strings.Contains(all.Content.Text(), "limit reached") {
		t.Errorf("exactly the entries there are is no truncation: %q", all.Content.Text()[len(all.Content.Text())-60:])
	}
	// The byte limit.
	te2 := newEnv(t)
	for i := 0; i < 450; i++ {
		te2.write(fmt.Sprintf("%s%04d", strings.Repeat("n", 120), i), "")
	}
	big := te2.call(Ls(), `{"limit":1000}`)
	if text := big.Content.Text(); !strings.HasSuffix(text, "\n\n[50.0KB limit reached]") || len(text) > 50*1024+40 || !details[LsDetails](t, big).BytesTruncated {
		t.Errorf("%d bytes", len(text))
	}
	if c := Ls().Concurrency(json.RawMessage(`{}`), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("concurrency %+v", c)
	}
}
