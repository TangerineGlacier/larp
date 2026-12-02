package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

// TestExportCommand (TUI-030): /export writes the conversation as Markdown in the working
// directory, into a directory or file named, asks before overwriting, and copies with "clipboard".
func TestExportCommand(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"note.txt","content":"hi\n"}`).Build(),
		larptest.Turn().Text("Wrote the note.").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	cwd := rt.Env().CWD()

	submit(m, "/export")
	if m.status != "nothing to export yet" {
		t.Fatalf("empty session: %q", m.status)
	}
	submit(m, "Write a note, please!")
	drainRun(t, m)

	// Default: the working directory, named after the first words.
	submit(m, "/export")
	files, _ := filepath.Glob(filepath.Join(cwd, "larp-write-a-note-please-*.md"))
	if len(files) != 1 {
		t.Fatalf("exported files %v; transcript:\n%s", files, plain(m.View().Content))
	}
	data, _ := os.ReadFile(files[0])
	for _, want := range []string{"# Write a note, please!", "## You\n\nWrite a note, please!", "**write**", "+hi", "Wrote the note."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("export missing %q:\n%s", want, data)
		}
	}
	// A long temp path wraps over several rows (and behind the info bar), so compare without them.
	if !strings.Contains(unwrapped(m.View().Content), "Exportedtheconversationto"+unwrapped(files[0])) {
		t.Errorf("no confirmation in the transcript:\n%s", plain(m.View().Content))
	}

	// A directory, then a file name; an existing file asks first.
	dir := filepath.Join(cwd, "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	submit(m, "/export out")
	if got, _ := filepath.Glob(filepath.Join(dir, "larp-*.md")); len(got) != 1 {
		t.Errorf("into a directory: %v", got)
	}
	target := filepath.Join(cwd, "chat.md")
	submit(m, "/export chat.md")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("to a file: %v", err)
	}
	if err := os.WriteFile(target, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	submit(m, "/export chat.md")
	if m.confirm == nil || !strings.Contains(m.confirm.question, "exists. Overwrite it?") {
		t.Fatal("an existing file was not asked about")
	}
	m.Update(press("n"))
	if b, _ := os.ReadFile(target); string(b) != "mine" {
		t.Error("overwritten after no")
	}
	submit(m, "/export chat.md")
	m.Update(press("y"))
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "## You") {
		t.Error("not overwritten after yes")
	}
	submit(m, "/export nosuchdir/chat.md")
	if !strings.Contains(plain(m.View().Content), "no directory") {
		t.Error("a missing directory was not reported")
	}

	// Clipboard: the Markdown goes to the copy function, nothing is written.
	var copied string
	m.copyFn = func(s string) error { copied = s; return nil }
	cmd := submit(m, "/export clipboard")
	if cmd == nil {
		t.Fatal("/export clipboard returned no command")
	}
	for _, msg := range runBatch(cmd) {
		m.Update(msg)
	}
	if !strings.Contains(copied, "## You") || !strings.HasPrefix(m.status, "copied the conversation as Markdown") {
		t.Errorf("clipboard: status %q, copied %d bytes", m.status, len(copied))
	}
	if _, err := os.Stat(filepath.Join(cwd, "clipboard")); err == nil {
		t.Error("clipboard was taken as a file name")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Fix the BUG in calc.go!": "fix-the-bug-in-calc-go", "!!!": "session", strings.Repeat("ab ", 30): strings.TrimSuffix(strings.Repeat("ab-", 13), "-"), "word" + strings.Repeat("x", 50): ("word" + strings.Repeat("x", 50))[:40]} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// runBatch runs cmd and the commands of any batch it returns, and returns the messages they made.
func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}
	var out []tea.Msg
	for _, sub := range batch {
		out = append(out, runBatch(sub)...)
	}
	return out
}

// TestExportPathHome: "/export ~" writes in the home directory, not to a file named "~".
func TestExportPathHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	for _, arg := range []string{"~", "~/"} {
		path, err := m.exportPath(arg, nil, time.Now())
		if err != nil || filepath.Dir(path) != home {
			t.Errorf("exportPath(%q) = %q, %v; want a file in %s", arg, path, err, home)
		}
	}
}
