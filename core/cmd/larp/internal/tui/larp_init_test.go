package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
)

// TestLarpCommand (TUI-031): /larp asks the model to write AGENTS.md in the working directory (here
// a subdirectory of a repository), with the person's notes; the write is asked about; the file is
// in the system prompt of the next run.
func TestLarpCommand(t *testing.T) {
	defer verifyNoLeaks(t)
	root := t.TempDir()
	cwd := filepath.Join(root, "pkg", "sub")
	for _, d := range []string{filepath.Join(root, ".git"), cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(cwd, "AGENTS.md")
	args, _ := json.Marshal(map[string]string{"path": target, "content": "# Agents\n\nTest with: go test ./... MARKER-FROM-AGENTS-MD\n"})
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", string(args)).Build(),
		larptest.Turn().Text("Wrote AGENTS.md.").Build(),
		larptest.Turn().Text("next answer").Build(),
	)
	rt, err := app.Open(context.Background(), app.Config{
		Home: t.TempDir(), CWD: cwd, Provider: p, NoSession: true, Interactive: true, PermissionMode: string(permission.ModeAsk),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	f := newFeeder(t, m)

	asked := false
	submit(m, "/larp we use pnpm, not npm")
	f.pump(t, m, func(m *tuiModel) {
		asked = m.dialogs[0].req.ToolName == "write"
		m.Update(press("y"))
	})
	if !asked {
		t.Error("the write was not asked about")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("AGENTS.md not written: %v", err)
	}
	first, _ := json.Marshal(p.Requests()[0].Messages)
	jsonEscaped := func(s string) string { // the request is JSON: a Windows path's backslashes are doubled in it
		b, _ := json.Marshal(s)
		return string(b[1 : len(b)-1])
	}
	for _, want := range []string{"Write " + target, "a part of the repository at " + root, "read-only", "under about 150 lines", "Notes from the user: we use pnpm, not npm"} {
		if !strings.Contains(string(first), jsonEscaped(want)) {
			t.Errorf("the request does not say %q", want)
		}
	}

	submit(m, "and now?")
	f.pump(t, m, func(m *tuiModel) { m.Update(press("y")) })
	last, _ := json.Marshal(p.Requests()[len(p.Requests())-1].Messages)
	if !strings.Contains(string(last), "MARKER-FROM-AGENTS-MD") {
		t.Error("the new AGENTS.md is not in the next run's system prompt")
	}
}

func TestLarpPrompt(t *testing.T) {
	got := larpPrompt("/repo", "/repo", "", "")
	if !strings.HasPrefix(got, "Write "+filepath.Join("/repo", "AGENTS.md")+", the instructions file for coding agents working in this repository (/repo).") ||
		strings.Contains(got, "Notes from the user") || strings.Contains(got, "Edit that file") || strings.Contains(got, "a part of") {
		t.Errorf("new file:\n%s", got)
	}
	got = larpPrompt("/repo", "/repo", "/repo/CLAUDE.md", "  keep it short ")
	if !strings.HasPrefix(got, "Improve /repo/CLAUDE.md") || !strings.Contains(got, "Edit that file; do not create a second one.") || !strings.HasSuffix(got, "Notes from the user: keep it short") {
		t.Errorf("existing file:\n%s", got)
	}
}

// TestLarpFindsTheRootAndAnExistingFile: without a repository the root is the working directory;
// an existing CLAUDE.md is found when there is no AGENTS.md; /larp waits while the agent runs.
func TestLarpFindsTheRootAndAnExistingFile(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	cwd := rt.Env().CWD()
	if got := m.projectRoot(); got != filepath.Clean(cwd) {
		t.Errorf("root without .git: %s, want %s", got, cwd)
	}
	if got := m.existingContextFile(cwd); got != "" {
		t.Errorf("found %q in an empty directory", got)
	}
	if err := os.WriteFile(filepath.Join(cwd, "CLAUDE.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := m.existingContextFile(cwd); got != filepath.Join(cwd, "CLAUDE.md") {
		t.Errorf("CLAUDE.md: %q", got)
	}
	m.running = true
	submit(m, "/larp")
	if !strings.Contains(m.status, "once the agent is idle") {
		t.Errorf("during a run: %q", m.status)
	}
	m.running = false
}
