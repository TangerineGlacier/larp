package ignore

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/larptest"
)

func TestParseAndMatchBasics(t *testing.T) {
	s := (&Stack{}).Push(Parse("", []byte(strings.Join([]string{
		"# comment", "", "*.log", "!keep.log", "build/", "/root-only.txt", "docs/*.md", "**/tmp/**",
		`\#hash`, `\!bang`, "trailing   ", `space\ `, "a{b}c", "\r",
	}, "\n"))))
	cases := []struct {
		rel  string
		dir  bool
		want bool
	}{
		{"x.log", false, true},
		{"sub/x.log", false, true},
		{"keep.log", false, false},
		{"sub/keep.log", false, false},
		{"build", true, true},
		{"sub/build", true, true},
		{"build", false, false},
		{"root-only.txt", false, true},
		{"sub/root-only.txt", false, false},
		{"docs/a.md", false, true},
		{"docs/sub/a.md", false, false},
		{"x/docs/a.md", false, false},
		{"a/tmp/b", false, true},
		{"tmp/x", false, true},
		{"#hash", false, true},
		{"!bang", false, true},
		{"trailing", false, true},
		{"space ", false, true},
		{"a{b}c", false, true},
		{"abc", false, false},
		{"main.go", false, false},
	}
	for _, c := range cases {
		if got := s.Ignored(c.rel, c.dir); got != c.want {
			t.Errorf("Ignored(%q, dir=%v) = %v, want %v", c.rel, c.dir, got, c.want)
		}
	}
}

func TestDeeperFilesOverride(t *testing.T) {
	s := (&Stack{}).Push(Parse("", []byte("*.txt\n"))).Push(Parse("sub", []byte("!important.txt\n")))
	if !s.Ignored("a.txt", false) || !s.Ignored("sub/a.txt", false) || s.Ignored("sub/important.txt", false) || !s.Ignored("important.txt", false) {
		t.Error("nested override wrong")
	}
	// A file in "sub" says nothing about paths outside "sub".
	if (&Stack{}).Push(Parse("sub", []byte("*\n"))).Ignored("other/x", false) {
		t.Error("sub ignore file applied outside sub")
	}
}

// TestAgainstGit compares the matcher with real `git check-ignore` on a tree with tricky
// patterns. Paths inside ignored directories are compared using the walker rule (a path
// is ignored if it or any parent directory is).
func TestAgainstGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		larptest.SkipMissing(t, "git not installed")
	}
	dir := t.TempDir()
	gitignores := map[string]string{
		".gitignore":           "*.log\n!important.log\nbuild/\n/top.txt\ndocs/**/*.tmp\n*.o\n!keep/*.o\nnode_modules\n**/cache/\nfoo/**\n[ab].bin\n?x.dat\n",
		"src/.gitignore":       "*.gen.go\n!special.gen.go\n/local.txt\ndeep/\n",
		"src/deep2/.gitignore": "!*.log\n",
	}
	files := []string{
		"a.log", "important.log", "src/b.log", "src/important.log", "src/deep2/c.log",
		"build/out", "src/build/out", "top.txt", "src/top.txt",
		"docs/x.tmp", "docs/a/b/y.tmp", "src/docs/z.tmp",
		"x.o", "keep/y.o", "keep/sub/z.o",
		"node_modules/pkg/index.js", "src/node_modules/x",
		"cache/a", "src/cache/b", "foo/bar", "foo/baz/qux", "foo",
		"a.bin", "c.bin", "zx.dat", "zzx.dat",
		"src/a.gen.go", "src/special.gen.go", "src/sub/b.gen.go", "src/local.txt", "src/sub/local.txt",
		"src/deep/f.go", "src/x/deep/g.go", "main.go",
	}
	for name, content := range gitignores {
		write(t, filepath.Join(dir, name), content)
	}
	for _, f := range files {
		if f == "foo" {
			continue // foo is a directory here (foo/bar exists)
		}
		write(t, filepath.Join(dir, f), "x")
	}
	run(t, dir, "git", "init", "-q")

	// Our matcher: build stacks per directory as a walker would.
	stackFor := func(rel string) *Stack {
		s := &Stack{}
		parts := strings.Split(rel, "/")
		for i := 0; i < len(parts); i++ {
			base := strings.Join(parts[:i], "/")
			gi := filepath.Join(dir, filepath.FromSlash(base), ".gitignore")
			if b, err := os.ReadFile(gi); err == nil {
				s = s.Push(Parse(base, b))
			}
		}
		return s
	}
	ours := func(rel string) bool {
		parts := strings.Split(rel, "/")
		for i := 1; i <= len(parts); i++ {
			p := strings.Join(parts[:i], "/")
			fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p)))
			if err != nil {
				t.Fatal(err)
			}
			if stackFor(p).Ignored(p, fi.IsDir()) {
				return true
			}
		}
		return false
	}

	cmd := exec.Command("git", "check-ignore", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(strings.Join(files, "\n") + "\n")
	out, _ := cmd.Output() // exit 1 when nothing is ignored
	gitIgnored := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		gitIgnored[strings.TrimSuffix(l, "/")] = true
	}
	sort.Strings(files)
	for _, f := range files {
		if got, want := ours(f), gitIgnored[f]; got != want {
			t.Errorf("%s: ours=%v git=%v", f, got, want)
		}
	}
}

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}
