package builtin

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// backends runs a subtest per available grep/find backend. The same assertions must hold
// for both, which is the point: ripgrep and the Go fallback must agree.
func backends(t *testing.T, fn func(t *testing.T, b Backend)) {
	t.Helper()
	for _, b := range []Backend{BackendGo, BackendRipgrep} {
		t.Run(string(b), func(t *testing.T) {
			if b == BackendRipgrep {
				if _, err := exec.LookPath("rg"); err != nil {
					t.Skip("ripgrep not installed")
				}
			}
			fn(t, b)
		})
	}
}

// searchTree builds a small project with ignore files, hidden files, and binaries.
func searchTree(te *testEnv) {
	te.write(".gitignore", "*.log\nbuild/\n!keep.log\n")
	te.write("src/.gitignore", "gen/\n")
	te.write("src/.ignore", "secret.go\n")
	te.write("main.go", "package main\n\nfunc main() {\n\tneedle()\n}\n")
	te.write("src/a.go", "package src\n\n// needle in a\nfunc A() {}\n")
	te.write("src/b.ts", "const NEEDLE = 1\nconst other = 2\n")
	te.write("src/gen/x.go", "needle generated\n")
	te.write("src/secret.go", "needle secret\n")
	te.write("build/out.go", "needle built\n")
	te.write("debug.log", "needle log\n")
	te.write("keep.log", "needle kept\n")
	te.write(".hidden/h.go", "needle hidden\n")
	te.write(".env", "needle dotfile\n")
	te.write("bin.dat", "needle\x00binary\n")
	te.write("latin1.txt", "caf\xe9 needle\n")
}

func grepArgs(pattern string, extra string) string {
	return `{"pattern":` + mustJSON(pattern) + extra + `}`
}

func TestGrepBothBackendsAgree(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		searchTree(te)
		g := GrepWith(b)
		res := te.call(g, grepArgs("needle", ""))
		// Hidden files are searched (pi's --hidden); .git is not.
		want := strings.Join([]string{
			".env:1: needle dotfile",
			".hidden/h.go:1: needle hidden",
			"keep.log:1: needle kept",
			"latin1.txt:1: caf\ufffd needle",
			"main.go:4: \tneedle()",
			"src/a.go:3: // needle in a",
		}, "\n")
		if res.IsError || res.Content.Text() != want {
			t.Errorf("got:\n%s\nwant:\n%s", res.Content.Text(), want)
		}
		d := details[GrepDetails](t, res)
		if d.Matches != 6 || d.Files != 6 || d.Truncated || d.Backend != b {
			t.Errorf("details %+v", d)
		}
	})
}

func TestGrepOptions(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		searchTree(te)
		g := GrepWith(b)
		cases := []struct{ args, want string }{
			{grepArgs("needle", `,"ignoreCase":true,"path":"src"`), "src/a.go:3: // needle in a\nsrc/b.ts:1: const NEEDLE = 1"},
			// A glob overrides the ignore files for the paths it matches (ripgrep's --glob, as pi runs it).
			{grepArgs("needle", `,"glob":"*.go"`), ".hidden/h.go:1: needle hidden\nmain.go:4: \tneedle()\nsrc/a.go:3: // needle in a\nsrc/secret.go:1: needle secret"},
			{grepArgs("needle", `,"glob":"src/**"`), "src/a.go:3: // needle in a\nsrc/gen/x.go:1: needle generated\nsrc/secret.go:1: needle secret"},
			{grepArgs("needle", `,"glob":"./src/*.go"`), "src/a.go:3: // needle in a\nsrc/secret.go:1: needle secret"}, // a leading ./ is dropped
			{grepArgs("needle", `,"glob":"!*.go"`), ".env:1: needle dotfile\nkeep.log:1: needle kept\nlatin1.txt:1: caf\ufffd needle"},
			{grepArgs("needle", `,"glob":"*.go","path":"src"`), "src/a.go:3: // needle in a\nsrc/secret.go:1: needle secret"}, // relative to the search path
			{grepArgs("needle", `,"path":"src/gen/x.go"`), "src/gen/x.go:1: needle generated"},                                // explicit file: searched
			{grepArgs("func A()", `,"literal":true`), "src/a.go:4: func A() {}"},
			{grepArgs("func A()", ""), "src/a.go:4: func A() {}"},                            // "()" is an empty group in both dialects
			{grepArgs("needle", `,"path":"main.go","glob":"*.ts"`), "main.go:4: \tneedle()"}, // glob ignored for a file
			{grepArgs("needle", `,"context":1,"path":"main.go"`), "main.go-3- func main() {\nmain.go:4: \tneedle()\nmain.go-5- }"},
			{grepArgs("zzz_nothing", ""), "No matches found"},
		}
		for _, c := range cases {
			res := te.call(g, c.args)
			if res.IsError || res.Content.Text() != c.want {
				t.Errorf("%s:\ngot:\n%s\nwant:\n%s", c.args, res.Content.Text(), c.want)
			}
		}
	})
}

func TestGrepLimitAndLongLines(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		var sb strings.Builder
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&sb, "hit %d\n", i)
		}
		te.write("many.txt", sb.String())
		te.write("wide.txt", "hit "+strings.Repeat("x", 1000)+"\n")
		res := te.call(GrepWith(b), grepArgs("hit", `,"limit":5`))
		text := res.Content.Text()
		if !strings.HasSuffix(text, "\n\n[5 matches limit reached. Use limit=10 for more, or refine pattern]") || strings.Count(text, "many.txt:") != 5 {
			t.Errorf("limit:\n%s", text)
		}
		if d := details[GrepDetails](t, res); !d.Truncated || d.Matches != 5 || d.MatchLimitReached != 5 {
			t.Errorf("details %+v", d)
		}
		wideRes := te.call(GrepWith(b), grepArgs("hit", `,"path":"wide.txt"`))
		wide := wideRes.Content.Text()
		want := "wide.txt:1: hit " + strings.Repeat("x", grepMaxLineRunes-len("hit ")) + "... [truncated]\n\n[Some lines truncated to 500 chars. Use read tool to see full lines]"
		if wide != want || !details[GrepDetails](t, wideRes).LinesTruncated {
			t.Errorf("long line:\n%q", wide)
		}
	})
}

func TestGrepErrors(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		te.write("a.txt", "x")
		if res := te.call(GrepWith(b), grepArgs("(", "")); !res.IsError || !strings.Contains(res.Content.Text(), "grep failed") {
			t.Errorf("invalid regex: %q", res.Content.Text())
		}
		if res := te.call(GrepWith(b), grepArgs("x", `,"path":"nope"`)); !res.IsError || !strings.Contains(res.Content.Text(), "Path not found: nope") {
			t.Errorf("missing path: %q", res.Content.Text())
		}
	})
	te := newEnv(t)
	for _, bad := range []string{`{"pattern":""}`, grepArgs("x", `,"limit":0`), grepArgs("x", `,"context":-1`)} {
		if res := te.call(Grep(), bad); !res.IsError {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestGrepInsideGitRepoRespectsParentIgnores(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		if err := os.Mkdir(te.path(".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		te.write(".git/info/exclude", "excluded.txt\n")
		te.write(".gitignore", "*.tmp\n")
		te.write("pkg/sub/keep.go", "needle\n")
		te.write("pkg/sub/drop.tmp", "needle\n")
		te.write("pkg/sub/excluded.txt", "needle\n")
		res := te.call(GrepWith(b), grepArgs("needle", `,"path":"pkg/sub"`))
		if res.Content.Text() != "pkg/sub/keep.go:1: needle" {
			t.Errorf("got:\n%s", res.Content.Text())
		}
	})
}

func TestGrepAutoBackendAndConcurrency(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "needle\n")
	res := te.call(Grep(), grepArgs("needle", ""))
	want := BackendGo
	if _, err := te.tc.Env.LookPath("rg"); err == nil { // the Env's PATH: a container has its own
		want = BackendRipgrep
	}
	if d := details[GrepDetails](t, res); d.Backend != want {
		t.Errorf("auto backend %s, want %s", d.Backend, want)
	}
	if c := Grep().Concurrency(json.RawMessage(grepArgs("x", "")), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("%+v", c)
	}
	te.tc.Env = nil
	if res := te.call(Grep(), grepArgs("x", "")); !res.IsError {
		t.Error("no env accepted")
	}
}

func TestGrepLimitWithContextAgrees(t *testing.T) {
	outputs := map[Backend]string{}
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		te.write("f.txt", "hit 1\na\nhit 2\nb\nhit 3\nc\n")
		res := te.call(GrepWith(b), grepArgs("hit", `,"limit":2,"context":1`))
		text := res.Content.Text()
		// The last allowed match keeps its trailing context, as in pi; the notice proves a third match exists.
		want := "f.txt:1: hit 1\nf.txt-2- a\nf.txt:3: hit 2\nf.txt-4- b\n\n[2 matches limit reached. Use limit=4 for more, or refine pattern]"
		if text != want {
			t.Errorf("got:\n%s\nwant:\n%s", text, want)
		}
		outputs[b] = text
	})
	if len(outputs) == 2 && outputs[BackendGo] != outputs[BackendRipgrep] {
		t.Errorf("backends disagree:\ngo:\n%s\nrg:\n%s", outputs[BackendGo], outputs[BackendRipgrep])
	}
}

// noRipgrep hides rg from LookPath.
type noRipgrep struct{ contract.ExecEnv }

func (noRipgrep) LookPath(string) (string, error) { return "", os.ErrNotExist }

func TestGrepWithoutRipgrep(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "needle\n")
	te.tc.Env = noRipgrep{te.tc.Env}
	if d := details[GrepDetails](t, te.call(Grep(), grepArgs("needle", ""))); d.Backend != BackendGo {
		t.Errorf("auto without rg chose %s", d.Backend)
	}
	if os.Getenv("LARP_TEST_DOCKER") != "" {
		return // PATH is the container's there; the auto-backend check above still ran
	}
	t.Setenv("PATH", t.TempDir()) // an empty directory: no rg to run either
	if res := te.call(GrepWith(BackendRipgrep), grepArgs("needle", "")); !res.IsError || !strings.Contains(res.Content.Text(), "rg") {
		t.Errorf("forced ripgrep without rg: %q", res.Content.Text())
	}
}

// Pi's limit rules, in detail: the limit is only "reached" once another match proves it, and a match inside the last
// match's trailing context is shown as context. Both backends must agree.
func TestGrepMatchLimitRules(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		te.write("exact.txt", "hit 1\nhit 2\n")
		te.write("close.txt", "hit 1\nhit 2\nhit 3\nz\nz\nhit 4\n")
		te.write("next/other.txt", "hit elsewhere\n")
		g := GrepWith(b)
		// Exactly as many matches as the limit: nothing was cut off, so no notice.
		res := te.call(g, grepArgs("hit", `,"path":"exact.txt","limit":2`))
		if got := res.Content.Text(); got != "exact.txt:1: hit 1\nexact.txt:2: hit 2" || details[GrepDetails](t, res).Truncated {
			t.Errorf("exact limit:\n%s", got)
		}
		// The next match is inside the last one's trailing context: shown as context, and it proves the limit.
		res = te.call(g, grepArgs("hit", `,"path":"close.txt","limit":2,"context":1`))
		want := "close.txt:1: hit 1\nclose.txt:2: hit 2\nclose.txt-3- hit 3\n\n[2 matches limit reached. Use limit=4 for more, or refine pattern]"
		if got := res.Content.Text(); got != want {
			t.Errorf("close match:\ngot:\n%s\nwant:\n%s", got, want)
		}
		if d := details[GrepDetails](t, res); d.Matches != 2 || d.MatchLimitReached != 2 {
			t.Errorf("details %+v", d)
		}
		// A match in another file proves it as well, with no trailing context beyond the window.
		res = te.call(g, grepArgs("hit", `,"limit":7`))
		if got := res.Content.Text(); strings.Contains(got, "limit reached") || strings.Count(got, "\n") != 6 || !strings.HasSuffix(got, "next/other.txt:1: hit elsewhere") {
			t.Errorf("all matches fit:\n%s", got)
		}
		res = te.call(g, grepArgs("hit", `,"limit":6`)) // the seventh match, in another file, proves the limit
		if got := res.Content.Text(); !strings.HasSuffix(got, "[6 matches limit reached. Use limit=12 for more, or refine pattern]") || strings.Contains(got, "other.txt") {
			t.Errorf("limit across files:\n%s", got)
		}
		res = te.call(g, grepArgs("hit", `,"limit":5`))
		if got := res.Content.Text(); !strings.HasSuffix(got, "[5 matches limit reached. Use limit=10 for more, or refine pattern]") || strings.Contains(got, "other.txt") {
			t.Errorf("limit across files:\n%s", got)
		}
	})
}

func TestGrepByteLimitAndLineEndings(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		var sb strings.Builder
		for i := 0; i < 400; i++ {
			fmt.Fprintf(&sb, "match %03d %s\n", i, strings.Repeat("y", 150))
		}
		te.write("big.txt", sb.String())
		res := te.call(GrepWith(b), grepArgs("match", `,"limit":1000`))
		text := res.Content.Text()
		if !strings.HasSuffix(text, "\n\n[50.0KB limit reached]") || len(text) > 50*1024+64 {
			t.Errorf("byte limit: %d bytes, tail %q", len(text), text[max(0, len(text)-80):])
		}
		d := details[GrepDetails](t, res)
		if !d.BytesTruncated || !d.Truncated || d.MatchLimitReached != 0 {
			t.Errorf("details %+v", d)
		}
		// Only the line terminator is stripped: CRLF files print clean, a lone CR inside a line stays.
		te.write("crlf.txt", "needle one\r\nneedle a\rb\r\n")
		got := te.call(GrepWith(b), grepArgs("needle", `,"path":"crlf.txt"`)).Content.Text()
		if got != "crlf.txt:1: needle one\ncrlf.txt:2: needle a\rb" {
			t.Errorf("%q", got)
		}
	})
}

func TestGrepExcludesDotGitAndKeepsPiWording(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		te.write(".git/config", "needle in git\n")
		te.write(".git/objects/x", "needle\n")
		te.write(".github/ci.yml", "needle in ci\n")
		te.write("a.txt", "needle\n")
		if got := te.call(GrepWith(b), grepArgs("needle", "")).Content.Text(); got != ".github/ci.yml:1: needle in ci\na.txt:1: needle" {
			t.Errorf("%q", got)
		}
	})
	spec := Grep().Spec()
	for _, want := range []string{"Search file contents for a pattern.", "Respects .gitignore.", "100 matches or 50KB (whichever is hit first)", "Long lines are truncated to 500 chars."} {
		if !strings.Contains(spec.Description, want) {
			t.Errorf("description lacks %q:\n%s", want, spec.Description)
		}
	}
	for _, want := range []string{"Search pattern (regex or literal string)", "Directory or file to search (default: current directory)", "relative to path", "Maximum number of matches to return (default: 100)"} {
		if !strings.Contains(string(spec.InputSchema), want) {
			t.Errorf("schema lacks %q", want)
		}
	}
}
