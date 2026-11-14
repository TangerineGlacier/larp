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

func findArgs(pattern, extra string) string { return `{"pattern":` + mustJSON(pattern) + extra + `}` }

// findBackends runs a subtest per available find backend (the Go one and fd). Both must give the same results.
func findBackends(t *testing.T, fn func(t *testing.T, b Backend)) {
	t.Helper()
	for _, b := range []Backend{BackendGo, BackendFd} {
		t.Run(string(b), func(t *testing.T) {
			if b == BackendFd {
				if _, err := exec.LookPath("fd"); err != nil {
					if _, err := exec.LookPath("fdfind"); err != nil {
						t.Skip("fd not installed")
					}
				}
			}
			fn(t, b)
		})
	}
}

func findTree(te *testEnv) {
	searchTree(te)
	te.write("src/deep/c_test.go", "x")
	te.write("src/README.md", "x")
	te.write("src/Mixed.TXT", "x")
	te.write("web/app.tsx", "x")
	te.write("web/lib.ts", "x")
	te.write(".git/config", "x")
}

func TestFindBothBackendsAgree(t *testing.T) {
	findBackends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		findTree(te)
		f := FindWith(b)
		// Hidden files are found (pi's --hidden), .git is not, ignored files are not, directories end with "/".
		cases := []struct{ pattern, extra, want string }{
			{"*.go", "", ".hidden/h.go\nmain.go\nsrc/a.go\nsrc/deep/c_test.go"},
			{"**/*_test.go", "", "src/deep/c_test.go"},
			{"src/**", "", "src/.gitignore\nsrc/.ignore\nsrc/Mixed.TXT\nsrc/README.md\nsrc/a.go\nsrc/b.ts\nsrc/deep/\nsrc/deep/c_test.go"},
			{"src/*.go", "", "src/a.go"}, // "*" does not cross a "/"
			{"*.{ts,tsx}", "", "src/b.ts\nweb/app.tsx\nweb/lib.ts"},
			{"*.go", `,"path":"src"`, "src/a.go\nsrc/deep/c_test.go"},
			{"deep/*.go", `,"path":"src"`, "src/deep/c_test.go"},
			{"*.log", "", "keep.log"},
			{"src", "", "src/"},              // a directory matches too
			{"./src/*.go", "", "src/a.go"},   // a leading ./ is dropped
			{".env", "", ".env"},             // dot files
			{"readme*", "", "src/README.md"}, // smart case: all lowercase means case-insensitive
			{"README*", "", "src/README.md"}, // a capital letter makes it exact...
			{"Readme*", "", "No files found matching pattern"},
			{"*.rs", "", "No files found matching pattern"},
			{"config", "", "No files found matching pattern"}, // inside .git
			{"mixed.txt", "", "src/Mixed.TXT"},
		}
		for _, c := range cases {
			res := te.call(f, findArgs(c.pattern, c.extra))
			if res.IsError || res.Content.Text() != c.want {
				t.Errorf("%s %s:\ngot:\n%s\nwant:\n%s", c.pattern, c.extra, res.Content.Text(), c.want)
			}
		}
		if d := details[FindDetails](t, te.call(f, findArgs("*.go", ""))); d.Count != 4 || d.Backend != b || d.Truncated {
			t.Errorf("details %+v", d)
		}
	})
}

func TestFindLimitAndErrors(t *testing.T) {
	findBackends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		for i := range 12 {
			te.write(fmt.Sprintf("f%02d.txt", i), "")
		}
		// Truncation: the notice is pi's, and only more results than the limit trigger it.
		res := te.call(FindWith(b), findArgs("*.txt", `,"limit":5`))
		text := res.Content.Text()
		if !strings.HasSuffix(text, "\n\n[5 results limit reached. Use limit=10 for more, or refine pattern]") || strings.Count(text, ".txt") != 5 {
			t.Errorf("%q", text)
		}
		if d := details[FindDetails](t, res); !d.Truncated || d.ResultLimitReached != 5 || d.Count != 5 {
			t.Errorf("details %+v", d)
		}
		if res := te.call(FindWith(b), findArgs("*.txt", `,"limit":12`)); strings.Contains(res.Content.Text(), "limit reached") || details[FindDetails](t, res).Truncated {
			t.Errorf("exactly the limit is not a truncation: %q", res.Content.Text())
		}
		for args, want := range map[string]string{
			findArgs("*.txt", `,"path":"nope"`):    "Directory not found",
			findArgs("*.txt", `,"path":"f00.txt"`): "is a file",
			findArgs("[", ""):                      "Invalid glob",
			findArgs("src/[a-", ""):                "Invalid glob",
		} {
			if r := te.call(FindWith(b), args); !r.IsError || !strings.Contains(r.Content.Text(), want) {
				t.Errorf("%s: %q", args, r.Content.Text())
			}
		}
	})
	if c := Find().Concurrency(json.RawMessage(findArgs("x", "")), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("%+v", c)
	}
	te := newEnv(t)
	for _, bad := range []string{`{"pattern":""}`, findArgs("x", `,"limit":0`), findArgs("x", `,"limit":-1`)} {
		if res := te.call(Find(), bad); !res.IsError {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestFindByteLimit(t *testing.T) {
	findBackends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		for i := 0; i < 600; i++ {
			te.write(fmt.Sprintf("dir/%s%04d.dat", strings.Repeat("n", 90), i), "")
		}
		res := te.call(FindWith(b), findArgs("*.dat", `,"limit":5000`))
		text := res.Content.Text()
		if !strings.HasSuffix(text, "\n\n[50.0KB limit reached]") || len(text) > 50*1024+40 {
			t.Errorf("%d bytes, tail %q", len(text), text[max(0, len(text)-60):])
		}
		if d := details[FindDetails](t, res); !d.BytesTruncated || !d.Truncated || d.ResultLimitReached != 0 {
			t.Errorf("details %+v", d)
		}
	})
}

// Inside a git repository the repository's own ignore rules apply, including the ones above the search path;
// outside one, .gitignore still applies (fd's --no-require-git).
func TestFindIgnoreRules(t *testing.T) {
	findBackends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		te.write(".gitignore", "*.tmp\n")
		te.write("pkg/keep.go", "x")
		te.write("pkg/drop.tmp", "x")
		if got := te.call(FindWith(b), findArgs("*", `,"path":"pkg"`)).Content.Text(); got != "pkg/keep.go" {
			t.Errorf("outside a repository: %q", got)
		}
		if err := os.Mkdir(te.path(".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		te.write(".git/info/exclude", "excluded.txt\n")
		te.write("pkg/excluded.txt", "x")
		if got := te.call(FindWith(b), findArgs("*", `,"path":"pkg"`)).Content.Text(); got != "pkg/keep.go" {
			t.Errorf("inside a repository: %q", got)
		}
	})
}

func TestFindPatternPreparation(t *testing.T) {
	for _, tc := range []struct {
		in        string
		glob      string
		full, abs bool
		ci        bool
		goMatcher string
		matchPath string
		matchName string
		wantMatch bool
	}{
		{"*.go", "*.go", false, false, true, "*.go", "/r/src/a.go", "a.go", true},
		{"./src/*.go", "**/src/*.go", true, false, true, "**/src/*.go", "/r/src/a.go", "a.go", true},
		{"src/**", "**/src/**", true, false, true, "**/src/**/*", "/r/src", "src", false}, // "src/**" is not "src"
		{"src/**", "**/src/**", true, false, true, "**/src/**/*", "/r/src/x", "x", true},
		{"**", "**", false, false, true, "**", "/r/a", "a", true},
		{"/r/src/*.go", "/r/src/*.go", true, true, true, "/r/src/*.go", "/r/src/a.go", "a.go", true},
		{"Src/*.go", "**/Src/*.go", true, false, false, "**/Src/*.go", "/r/src/a.go", "a.go", false},
		{"README*", "README*", false, false, false, "README*", "/r/readme.md", "readme.md", false},
	} {
		p := newFindPattern(tc.in, nil)
		if p.glob != tc.glob || p.full != tc.full || p.abs != tc.abs || p.ci != tc.ci || p.matcher() != strings.ToLower(tc.goMatcher) && p.ci || (!p.ci && p.matcher() != tc.goMatcher) {
			t.Errorf("%q: %+v (matcher %q)", tc.in, p, p.matcher())
		}
		if got := p.match(tc.matchPath, tc.matchName); got != tc.wantMatch {
			t.Errorf("%q matches %q: %v", tc.in, tc.matchPath, got)
		}
	}
}

// listFd reports a failing fd as an error and no results as an empty list.
func TestFindFdFailure(t *testing.T) {
	if _, err := exec.LookPath("fd"); err != nil {
		t.Skip("fd not installed")
	}
	te := newEnv(t)
	te.write("a.txt", "x")
	t.Setenv("PATH", t.TempDir()) // no fd to run
	if res := te.call(FindWith(BackendFd), findArgs("*.txt", "")); !res.IsError || !strings.Contains(res.Content.Text(), "fd") {
		t.Errorf("forced fd without fd: %q", res.Content.Text())
	}
}
