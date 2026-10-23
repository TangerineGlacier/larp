package prompt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
)

var day = time.Date(2026, 10, 23, 15, 4, 5, 0, time.UTC)

func fixedNow() time.Time { return day }

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree makes home/AGENTS.md and repo/{.git, AGENTS.md, a/AGENTS.md, a/b/} and returns
// the context for repo/a/b.
func tree(t *testing.T) (pc contract.PromptContext, home, repo string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	home, repo = filepath.Join(base, "home"), filepath.Join(base, "repo")
	write(t, filepath.Join(home, "AGENTS.md"), "global rules\n")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(repo, "AGENTS.md"), "repo rules\n")
	write(t, filepath.Join(repo, "a", "AGENTS.md"), "package a rules\n")
	cwd := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(base, "AGENTS.md"), "outside the repo: never included\n")
	env, err := execenv.NewLocal(cwd)
	if err != nil {
		t.Fatal(err)
	}
	tools := []contract.ToolSpec{{Name: "read", Description: "Read a file."}, {Name: "custom", Description: "Does custom things.\nMore."}}
	return contract.PromptContext{CWD: cwd, Tools: tools, Model: contract.ModelInfo{ID: "m"}, Env: env, GlobalDir: home}, home, repo
}

func ids(parts []contract.SystemPart) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.ID
	}
	return out
}

func TestBuildOrderAndContent(t *testing.T) {
	pc, home, repo := tree(t)
	parts, err := Build(context.Background(), pc, Options{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"base", "tools", "agents:" + filepath.Join(home, "AGENTS.md"), "agents:" + filepath.Join(repo, "AGENTS.md"),
		"agents:" + filepath.Join(repo, "a", "AGENTS.md"), "env",
	}
	if !reflect.DeepEqual(ids(parts), want) {
		t.Fatalf("parts %v\nwant  %v", ids(parts), want)
	}
	if parts[0].Text != Base {
		t.Error("base part is not Base")
	}
	if got := parts[1].Text; !strings.HasPrefix(got, "Available tools: read, custom.\n- read: read a file before editing") ||
		!strings.HasSuffix(got, "- custom: Does custom things.") {
		t.Errorf("tools part:\n%s", got)
	}
	if got := parts[3].Text; got != "Instructions from "+filepath.Join(repo, "AGENTS.md")+". Follow them unless the user says otherwise.\n\nrepo rules" {
		t.Errorf("agents part %q", got)
	}
	env := parts[5].Text
	for _, s := range []string{"Working directory: " + pc.CWD, "Repository root: " + repo, "Operating system: " + runtime.GOOS, "Date: 2026-10-23"} {
		if !strings.Contains(env, s) {
			t.Errorf("env lacks %q:\n%s", s, env)
		}
	}
	for _, p := range parts {
		if strings.Contains(p.Text, "outside the repo") {
			t.Error("included an AGENTS.md above the repository root")
		}
	}
}

func TestBuildWithoutRepositoryUsesCWDOnly(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	write(t, filepath.Join(base, "AGENTS.md"), "parent\n")
	cwd := filepath.Join(base, "work")
	write(t, filepath.Join(cwd, "AGENTS.md"), "here\n")
	env, _ := execenv.NewLocal(cwd)
	parts, err := Build(context.Background(), contract.PromptContext{CWD: cwd, Env: env}, Options{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"base", "agents:" + filepath.Join(cwd, "AGENTS.md"), "env"}; !reflect.DeepEqual(ids(parts), want) {
		t.Fatalf("parts %v", ids(parts))
	}
	if !strings.Contains(parts[2].Text, "Repository root: none") {
		t.Error(parts[2].Text)
	}
}

func TestGitFileMarksRepositoryRoot(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	write(t, filepath.Join(base, "wt", ".git"), "gitdir: /elsewhere\n") // a worktree
	write(t, filepath.Join(base, "wt", "AGENTS.md"), "root\n")
	cwd := filepath.Join(base, "wt", "sub")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	env, _ := execenv.NewLocal(cwd)
	parts, _ := Build(context.Background(), contract.PromptContext{CWD: cwd, Env: env}, Options{})
	if len(parts) != 3 || parts[1].ID != "agents:"+filepath.Join(base, "wt", "AGENTS.md") {
		t.Errorf("parts %v", ids(parts))
	}
}

func TestBuildIsByteIdentical(t *testing.T) {
	pc, _, _ := tree(t)
	a, _ := Build(context.Background(), pc, Options{Now: fixedNow})
	b, _ := Build(context.Background(), pc, Options{Now: fixedNow})
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Error("identical inputs gave different prompts")
	}
}

func TestLargeAndEmptyFiles(t *testing.T) {
	pc, _, repo := tree(t)
	big := strings.Repeat("é", 40_000) // 80,000 bytes
	write(t, filepath.Join(repo, "AGENTS.md"), big)
	write(t, filepath.Join(repo, "a", "AGENTS.md"), " \n\t\n")
	parts, _ := Build(context.Background(), pc, Options{})
	var text string
	for _, p := range parts {
		if p.ID == "agents:"+filepath.Join(repo, "AGENTS.md") {
			text = p.Text
		}
		if p.ID == "agents:"+filepath.Join(repo, "a", "AGENTS.md") {
			t.Error("empty file included")
		}
	}
	if !strings.HasSuffix(text, "[Truncated: this file is 80000 bytes; only the first 65536 are included.]") {
		t.Errorf("truncation note missing: %q", text[len(text)-120:])
	}
	if strings.Count(text, "é") != 32768 || !strings.Contains(text, "é\n\n[Truncated") {
		t.Error("truncation split a character or kept the wrong amount")
	}
	parts, _ = Build(context.Background(), pc, Options{MaxFileBytes: 3})
	for _, p := range parts {
		if p.ID == "agents:"+filepath.Join(repo, "AGENTS.md") && !strings.Contains(p.Text, "\n\né\n\n[Truncated: this file is 80000 bytes; only the first 2 are included.]") {
			t.Errorf("odd limit: %q", p.Text)
		}
	}
}

func TestBaseAndBuilderOptions(t *testing.T) {
	pc, _, _ := tree(t)
	parts, _ := Build(context.Background(), pc, Options{Base: "Custom."})
	if parts[0].ID != "base" || parts[0].Text != "Custom." {
		t.Errorf("base %+v", parts[0])
	}
	only := []contract.SystemPart{{ID: "mine", Text: "everything"}}
	builder := func(_ context.Context, got contract.PromptContext) ([]contract.SystemPart, error) {
		if got.CWD != pc.CWD {
			t.Error("builder got a different context")
		}
		return only, nil
	}
	if parts, _ := Build(context.Background(), pc, Options{Builder: builder}); !reflect.DeepEqual(parts, only) {
		t.Errorf("builder %+v", parts)
	}
	if parts, _ := NewCache(Options{Builder: builder}).Build(context.Background(), pc); !reflect.DeepEqual(parts, only) {
		t.Errorf("cache with builder %+v", parts)
	}
}

func TestContributions(t *testing.T) {
	pc, _, _ := tree(t)
	var warnings []string
	parts, err := Build(context.Background(), pc, Options{
		Warn: func(m string) { warnings = append(warnings, m) },
		Contributions: []Contribution{
			{Name: "a", Fn: func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) {
				return []contract.SystemPart{{ID: "ext:a", Text: "from a"}, {ID: "plain", Text: "prefixed"}}, nil
			}},
			{Name: "broken", Fn: func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) {
				return nil, errors.New("boom")
			}},
			{Name: "panics", Fn: func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) { panic("bad") }},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := ids(parts)
	if strings.Join(got[len(got)-3:], ",") != "env,ext:a,ext:a:plain" {
		t.Errorf("parts %v", got)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], `"broken"`) || !strings.Contains(warnings[1], "panic: bad") {
		t.Errorf("warnings %q", warnings)
	}
}

func TestUnreadableFileIsSkippedWithWarning(t *testing.T) {
	pc, _, repo := tree(t)
	pc.Env = failingEnv{ExecEnv: pc.Env, fail: filepath.Join(repo, "AGENTS.md")}
	var warnings []string
	parts, err := Build(context.Background(), pc, Options{Warn: func(m string) { warnings = append(warnings, m) }})
	if err != nil || len(parts) != 5 || len(warnings) != 1 || !strings.Contains(warnings[0], "permission denied") {
		t.Errorf("parts %v warnings %q err %v", ids(parts), warnings, err)
	}
	// Without Warn, problems are dropped silently.
	if _, err := Build(context.Background(), pc, Options{}); err != nil {
		t.Error(err)
	}
}

type failingEnv struct {
	contract.ExecEnv
	fail string
}

func (f failingEnv) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if path == f.fail {
		return nil, os.ErrPermission
	}
	return f.ExecEnv.ReadFile(ctx, path)
}

func TestCancelledContext(t *testing.T) {
	pc, _, _ := tree(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, pc, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
	if _, err := NewCache(Options{}).Build(ctx, pc); !errors.Is(err, context.Canceled) {
		t.Errorf("cache err %v", err)
	}
}

func TestMinimalContext(t *testing.T) {
	parts, err := Build(context.Background(), contract.PromptContext{}, Options{Now: fixedNow})
	if err != nil || !reflect.DeepEqual(ids(parts), []string{"base", "env"}) {
		t.Errorf("%v %v", ids(parts), err)
	}
}

func TestGlobalDirInsideRepositoryIsNotDuplicated(t *testing.T) {
	pc, _, repo := tree(t)
	pc.GlobalDir = repo
	parts, _ := Build(context.Background(), pc, Options{})
	n := 0
	for _, p := range parts {
		if p.ID == "agents:"+filepath.Join(repo, "AGENTS.md") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("repo AGENTS.md appears %d times", n)
	}
}

func TestCacheRebuildsOnlyOnChange(t *testing.T) {
	pc, _, repo := tree(t)
	now := day
	c := NewCache(Options{Now: func() time.Time { return now }})
	build := func() []contract.SystemPart {
		t.Helper()
		parts, err := c.Build(context.Background(), pc)
		if err != nil {
			t.Fatal(err)
		}
		return parts
	}
	first := build()
	build()
	if c.builds != 1 {
		t.Fatalf("%d builds for unchanged inputs", c.builds)
	}
	pc.Tools = append(pc.Tools, contract.ToolSpec{Name: "new"})
	build()
	if c.builds != 2 {
		t.Fatalf("tools change: %d builds", c.builds)
	}
	path := filepath.Join(repo, "a", "AGENTS.md")
	write(t, path, "changed rules, longer\n")
	if !strings.Contains(strings.Join(texts(build()), "\n"), "changed rules") || c.builds != 3 {
		t.Fatalf("file change: %d builds", c.builds)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	build()
	if c.builds != 4 {
		t.Fatalf("file removal: %d builds", c.builds)
	}
	now = now.Add(24 * time.Hour)
	build()
	if c.builds != 5 {
		t.Fatalf("date change: %d builds", c.builds)
	}
	if reflect.DeepEqual(first, build()) {
		t.Error("prompt did not change")
	}
}

func texts(parts []contract.SystemPart) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.Text
	}
	return out
}

func TestClaudeMDFallback(t *testing.T) {
	pc, home, repo := tree(t)
	// repo has AGENTS.md (wins over CLAUDE.md); repo/a has only CLAUDE.md; home has both.
	write(t, filepath.Join(repo, "CLAUDE.md"), "claude repo rules\n")
	if err := os.Remove(filepath.Join(repo, "a", "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "a", "CLAUDE.md"), "claude package rules\n")
	write(t, filepath.Join(home, "CLAUDE.md"), "claude global\n")
	parts, err := Build(context.Background(), pc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"base", "tools", "agents:" + filepath.Join(home, "AGENTS.md"), "agents:" + filepath.Join(repo, "AGENTS.md"),
		"agents:" + filepath.Join(repo, "a", "CLAUDE.md"), "env",
	}
	if !reflect.DeepEqual(ids(parts), want) {
		t.Fatalf("parts %v\nwant  %v", ids(parts), want)
	}
	// Only AGENTS.md when asked; custom names in custom order.
	parts, _ = Build(context.Background(), pc, Options{ContextFileNames: []string{"AGENTS.md"}})
	if len(parts) != 5 {
		t.Errorf("AGENTS.md only: %v", ids(parts))
	}
	parts, _ = Build(context.Background(), pc, Options{ContextFileNames: []string{"CLAUDE.md", "AGENTS.md"}})
	if got := ids(parts); got[2] != "agents:"+filepath.Join(home, "CLAUDE.md") || got[3] != "agents:"+filepath.Join(repo, "CLAUDE.md") {
		t.Errorf("CLAUDE.md first: %v", got)
	}
	// Creating AGENTS.md next to CLAUDE.md switches the cached prompt to it.
	c := NewCache(Options{})
	first, _ := c.Build(context.Background(), pc)
	write(t, filepath.Join(repo, "a", "AGENTS.md"), "now agents\n")
	second, _ := c.Build(context.Background(), pc)
	if reflect.DeepEqual(ids(first), ids(second)) || ids(second)[4] != "agents:"+filepath.Join(repo, "a", "AGENTS.md") {
		t.Errorf("cache did not notice the new AGENTS.md: %v", ids(second))
	}
}
