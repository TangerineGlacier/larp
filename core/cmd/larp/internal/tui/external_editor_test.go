package tui

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestEditorCommand(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	want := "vi"
	if runtime.GOOS == "windows" {
		want = "notepad"
	}
	if argv, err := editorCommand(); err != nil || len(argv) != 1 || argv[0] != want {
		t.Errorf("default: %q %v", argv, err)
	}
	t.Setenv("EDITOR", `code --wait "my dir/x"`)
	if argv, _ := editorCommand(); strings.Join(argv, "|") != "code|--wait|my dir/x" {
		t.Errorf("EDITOR split: %q", argv)
	}
	t.Setenv("VISUAL", "hx")
	if argv, _ := editorCommand(); strings.Join(argv, "|") != "hx" {
		t.Errorf("VISUAL first: %q", argv)
	}
	t.Setenv("VISUAL", `vim "unclosed`)
	if _, err := editorCommand(); err == nil {
		t.Error("a broken command line was accepted")
	}
}

// fakeEditor writes a shell script that edits its last argument with body, and returns its path.
func fakeEditor(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake editor is a shell script")
	}
	path := filepath.Join(t.TempDir(), "fake-editor")
	script := "#!/bin/sh\nfor f; do :; done\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// runEditor does what ctrl+g does, with the editor run here instead of by the program.
func runEditor(t *testing.T, m *tuiModel) (path string) {
	t.Helper()
	c, path, err := m.externalEditorProcess()
	if err != nil {
		t.Fatal(err)
	}
	m.Update(externalEditorDoneMsg{path: path, err: c.Run()})
	return path
}

// TestExternalEditor (TUI-032): the prompt goes to the editor and its text comes back; a failing or
// missing editor leaves the prompt as it was; the file is removed either way.
func TestExternalEditor(t *testing.T) {
	defer verifyNoLeaks(t)
	t.Setenv("VISUAL", "")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp) // where the prompt files go (os.TempDir)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// The editor sees the draft and its own arguments, and its text replaces the draft.
	t.Setenv("EDITOR", fakeEditor(t, `{ cat "$f"; printf ' + args:%s\n\n' "$1"; } > "$f.new" && mv "$f.new" "$f"`)+" --wait")
	m.editor.setValue("draft")
	m.editor.images = []*attachment{{}}
	path := runEditor(t, m)
	if got := m.editor.value(); got != "draft + args:--wait" {
		t.Errorf("prompt after the editor: %q", got)
	}
	if len(m.editor.images) != 1 {
		t.Error("attached images were dropped")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the temporary file was left behind")
	}

	// A failing editor leaves the prompt.
	t.Setenv("EDITOR", fakeEditor(t, `echo changed > "$f"; exit 3`))
	path = runEditor(t, m)
	if m.editor.value() != "draft + args:--wait" || !strings.Contains(m.status, "the prompt is unchanged") {
		t.Errorf("failing editor: prompt %q, status %q", m.editor.value(), m.status)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the temporary file was left behind after a failure")
	}

	// A missing one too.
	t.Setenv("EDITOR", filepath.Join(t.TempDir(), "no-such-editor"))
	runEditor(t, m)
	if m.editor.value() != "draft + args:--wait" || !strings.Contains(m.status, "the prompt is unchanged") {
		t.Errorf("missing editor: prompt %q, status %q", m.editor.value(), m.status)
	}

	// ctrl+g starts it; with a picker open the key is the picker's.
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}); cmd == nil || !strings.HasPrefix(m.status, "editing the prompt in ") {
		t.Errorf("ctrl+g: status %q", m.status)
	}
	started, _ := filepath.Glob(filepath.Join(tmp, "larp-prompt-*.md"))
	if len(started) != 1 {
		t.Fatalf("prompt files after ctrl+g: %v", started)
	}
	m.Update(externalEditorDoneMsg{path: started[0], err: os.ErrNotExist}) // as the program reports a failed start
	if left, _ := filepath.Glob(filepath.Join(tmp, "larp-prompt-*")); len(left) != 0 {
		t.Errorf("prompt files left: %v", left)
	}
	// While the agent works ctrl+g still opens the editor (the text is then sent as steering).
	m.running = true
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}); cmd == nil || !strings.HasPrefix(m.status, "editing the prompt in ") {
		t.Errorf("ctrl+g during a run: status %q", m.status)
	}
	m.running = false
	more, _ := filepath.Glob(filepath.Join(tmp, "larp-prompt-*.md"))
	for _, f := range more {
		m.Update(externalEditorDoneMsg{path: f, err: os.ErrNotExist})
	}
	m.openModelPicker("")
	m.status = ""
	m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	if m.picker == nil || strings.HasPrefix(m.status, "editing") {
		t.Error("ctrl+g opened the editor over the picker")
	}
}
