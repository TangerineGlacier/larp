package builtin

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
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
		want := strings.Join([]string{
			"keep.log:1: needle kept",
			"",
			"latin1.txt:1: caf\ufffd needle",
			"",
			"main.go:4: \tneedle()",
			"",
			"src/a.go:3: // needle in a",
		}, "\n")
		if res.IsError || res.Content.Text() != want {
			t.Errorf("got:\n%s\nwant:\n%s", res.Content.Text(), want)
		}
		d := details[GrepDetails](t, res)
		if d.Matches != 4 || d.Files != 4 || d.Truncated || d.Backend != b {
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
			{grepArgs("needle", `,"ignoreCase":true,"path":"src"`), "src/a.go:3: // needle in a\n\nsrc/b.ts:1: const NEEDLE = 1"},
			{grepArgs("needle", `,"glob":"*.go"`), "main.go:4: \tneedle()\n\nsrc/a.go:3: // needle in a"},
			{grepArgs("needle", `,"glob":"src/**"`), "src/a.go:3: // needle in a"},
			{grepArgs("needle", `,"path":"src/gen/x.go"`), "src/gen/x.go:1: needle generated"}, // explicit file: searched
			{grepArgs("func A()", `,"literal":true`), "src/a.go:4: func A() {}"},
			{grepArgs("func A()", ""), "src/a.go:4: func A() {}"},                            // "()" is an empty group in both dialects
			{grepArgs("needle", `,"path":"main.go","glob":"*.ts"`), "main.go:4: \tneedle()"}, // glob ignored for a file
			{grepArgs("needle", `,"context":1,"path":"main.go"`), "main.go-3- func main() {\nmain.go:4: \tneedle()\nmain.go-5- }"},
			{grepArgs("zzz_nothing", ""), "No matches found."},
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
		if !strings.HasSuffix(text, "[limit of 5 matches reached; narrow the pattern or path]") || strings.Count(text, "many.txt:") != 5 {
			t.Errorf("limit:\n%s", text)
		}
		if d := details[GrepDetails](t, res); !d.Truncated || d.Matches != 5 {
			t.Errorf("details %+v", d)
		}
		wide := te.call(GrepWith(b), grepArgs("hit", `,"path":"wide.txt"`)).Content.Text()
		if !strings.HasSuffix(wide, "…") || len([]rune(wide)) > len("wide.txt:1: ")+grepMaxLineRunes+1 {
			t.Errorf("long line not cut: %d runes", len([]rune(wide)))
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
	for _, bad := range []string{`{"pattern":""}`, grepArgs("x", `,"limit":0`), grepArgs("x", `,"context":6`)} {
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
	if _, err := exec.LookPath("rg"); err == nil {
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
		if !strings.Contains(text, "f.txt:3: hit 2") || strings.Contains(text, "hit 3") || strings.Contains(text, "f.txt-4- b") {
			t.Errorf("trailing context after the last kept match should be dropped:\n%s", text)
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
