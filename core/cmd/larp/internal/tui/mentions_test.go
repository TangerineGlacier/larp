package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// mentionModel is a TUI model whose working directory holds a small project.
func mentionModel(t *testing.T) (*tuiModel, string) {
	t.Helper()
	rt := newRuntime(t, larptest.NewMockProvider(larptest.Turn().Text("ok").Build()), "")
	m := newTUIModel(context.Background(), rt, nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	cwd := rt.Env().CWD()
	for name, body := range map[string]string{
		"a.go":                "package a\n",
		"docs/guide.md":       "# Guide\n",
		"docs/deep/notes.txt": "notes\n",
		"build/out.bin":       "\x00\x01\x02binary",
		"run.log":             "a log\n",
		".gitignore":          "build/\n*.log\n",
		".env":                "TOKEN=secret\n",
		".hidden":             "x\n",
		"big.txt":             strings.Repeat("0123456789\n", 20000),
	} {
		p := filepath.Join(cwd, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(cwd, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return m, cwd
}

func texts(cs []completion) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.text)
	}
	return out
}

func TestMentionCompletions(t *testing.T) {
	defer verifyNoLeaks(t)
	m, _ := mentionModel(t)
	defer m.close()

	got := texts(m.mentionCompletions(""))
	if strings.Join(got, " ") != "docs/ a.go big.txt" {
		t.Errorf("@ lists %v: directories first, nothing ignored, hidden or secret", got)
	}
	if got := texts(m.mentionCompletions("docs/")); strings.Join(got, " ") != "docs/deep/ docs/guide.md" {
		t.Errorf("@docs/ lists %v", got)
	}
	if got := texts(m.mentionCompletions("docs/g")); strings.Join(got, " ") != "docs/guide.md" {
		t.Errorf("@docs/g lists %v", got)
	}
	// A bare word searches by name below the working directory, the prefix match and the shallow first.
	if got := texts(m.mentionCompletions("not")); strings.Join(got, " ") != "docs/deep/notes.txt" {
		t.Errorf("@not finds %v", got)
	}
	if got := texts(m.mentionCompletions("GUIDE")); strings.Join(got, " ") != "docs/guide.md" {
		t.Errorf("@GUIDE finds %v", got)
	}
	// Ignored files, the secret .env and .git are never offered; a dot asks for hidden ones.
	for _, q := range []string{"out", "run", "env", ".git", "log"} {
		for _, c := range m.mentionCompletions(q) {
			if strings.Contains(c.text, "out.bin") || strings.Contains(c.text, "run.log") || strings.HasPrefix(c.text, ".env") || strings.HasPrefix(c.text, ".git/") {
				t.Errorf("@%s offers %q", q, c.text)
			}
		}
	}
	if got := texts(m.mentionCompletions(".h")); strings.Join(got, " ") != ".hidden" {
		t.Errorf("@.h finds %v", got)
	}
	// A directory outside the working directory can be listed, minus its credentials and hidden entries.
	if got := m.mentionCompletions("../"); len(got) == 0 {
		t.Errorf("@../ lists nothing")
	}
	for _, c := range m.mentionCompletions("/etc/") {
		if strings.HasPrefix(c.text, "/etc/shadow") || strings.HasPrefix(c.text, "/etc/sudoers") {
			t.Errorf("a credential file is offered: %q", c.text)
		}
	}
	if got := m.mentionCompletions("nothing-like-it"); len(got) != 0 {
		t.Errorf("a miss offers %v", texts(got))
	}
}

func TestMentionMenuInTheEditor(t *testing.T) {
	defer verifyNoLeaks(t)
	m, _ := mentionModel(t)
	defer m.close()
	typeText := func(s string) {
		for _, r := range s {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	typeText("look at @doc")
	if len(m.editor.menu) == 0 || m.editor.menu[0].text != "docs/" {
		t.Fatalf("menu after @doc: %v", texts(m.editor.menu))
	}
	if view := plain(m.View().Content); !strings.Contains(view, "@docs/") {
		t.Errorf("menu not drawn:\n%s", view)
	}
	// tab on a directory fills it in and opens its entries; on a file it ends the word.
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := m.editor.value(); got != "look at @docs/" || strings.Join(texts(m.editor.menu), " ") != "docs/deep/ docs/guide.md" {
		t.Errorf("after tab: %q, menu %v", got, texts(m.editor.menu))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // accepts the entry; it does not send
	if got := m.editor.value(); got != "look at @docs/guide.md " || len(m.editor.menu) != 0 || m.running {
		t.Errorf("after enter: %q, menu %v, running %v", got, texts(m.editor.menu), m.running)
	}
	// A slash command is not a mention.
	m.editor.setValue("")
	typeText("/export @do")
	if len(m.editor.menu) != 0 && m.editor.menu[0].mention {
		t.Errorf("mention menu inside a slash command: %v", texts(m.editor.menu))
	}
	// An address is not a mention.
	m.editor.setValue("")
	typeText("mail me at a@do")
	if len(m.editor.menu) != 0 {
		t.Errorf("menu for an address: %v", texts(m.editor.menu))
	}
}

func TestAttachMentions(t *testing.T) {
	defer verifyNoLeaks(t)
	m, _ := mentionModel(t)
	defer m.close()

	got := m.attachMentions("Explain @a.go and @docs/ please, @a.go again")
	for _, want := range []string{
		"Explain @a.go and @docs/ please, @a.go again\n\n<attached path=\"a.go\">\npackage a\n</attached>",
		"<attached path=\"docs/\" kind=\"directory\">\ndeep/\nguide.md\n</attached>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("message lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, `<attached path="a.go">`) != 1 {
		t.Errorf("a repeated mention attached twice:\n%s", got)
	}

	// Credentials, binaries and misses are left out, and the transcript says why.
	got = m.attachMentions("see @.env, @build/out.bin, @google and mail a@a.go")
	if strings.Contains(got, "<attached") {
		t.Errorf("attached what it should not:\n%s", got)
	}
	view := plain(m.View().Content)
	flat := unwrapped(m.View().Content)
	for _, want := range []string{"Not attached @.env: it can hold credentials", "Not attached @build/out.bin: it is a binary file"} {
		if !strings.Contains(flat, unwrapped(want)) {
			t.Errorf("transcript lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "@google") {
		t.Errorf("a word that is no path was reported:\n%s", view)
	}

	// A big file is cut, and the cut is said.
	got = m.attachMentions("read @big.txt")
	if n := len(got); n < mentionFileLimit || n > mentionFileLimit+200 {
		t.Errorf("attached %d bytes of a %d byte file", n, 220000)
	}
	if flat := unwrapped(m.View().Content); !strings.Contains(flat, "Attached@big.txt") || !strings.Contains(flat, "cutat") {
		t.Errorf("no cut noted:\n%s", plain(m.View().Content))
	}
}

// A path outside the working directory can be mentioned: the person named it. The transcript says it is
// outside, and credentials there are still refused.
func TestAttachMentionsOutsideTheWorkingDirectory(t *testing.T) {
	defer verifyNoLeaks(t)
	m, _ := mentionModel(t)
	defer m.close()
	other := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(other); err == nil {
		other = resolved
	}
	if err := os.WriteFile(filepath.Join(other, "shared.md"), []byte("shared\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(other, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := m.attachMentions("@" + filepath.Join(other, "shared.md"))
	if !strings.Contains(got, "shared\n</attached>") {
		t.Errorf("not attached from outside:\n%s", got)
	}
	if !strings.Contains(unwrapped(m.View().Content), unwrapped("outside the working directory")) {
		t.Errorf("the transcript does not say it is outside:\n%s", plain(m.View().Content))
	}
	// A relative path that leaves the directory, through ../ , works the same.
	rel, err := filepath.Rel(m.cwd(), filepath.Join(other, "shared.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.attachMentions("@" + rel); !strings.Contains(got, "shared\n</attached>") {
		t.Errorf("@%s not attached:\n%s", rel, got)
	}
}

// The attachment reaches the model, not only the transcript.
func TestMentionIsSentToTheModel(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if err := os.WriteFile(filepath.Join(rt.Env().CWD(), "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	submit(m, "what does @a.go do?")
	drainRun(t, m)
	reqs := p.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	var sent string
	for _, msg := range reqs[0].Messages {
		if u, ok := msg.(*contract.UserMessage); ok {
			sent += u.Content.Text()
		}
	}
	if !strings.Contains(sent, "what does @a.go do?") || !strings.Contains(sent, "<attached path=\"a.go\">\npackage a\n</attached>") {
		t.Errorf("the request did not carry the file:\n%s", sent)
	}
}
