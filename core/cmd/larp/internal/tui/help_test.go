package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestHelpIsGenerated(t *testing.T) {
	text := helpText()
	for _, c := range commands {
		switch {
		case c.group == "" && strings.Contains(text, "\n    /"+c.name+" "):
			t.Errorf("alias /%s listed", c.name)
		case c.group != "" && !strings.Contains(text, usage(c)):
			t.Errorf("/%s missing from /help", c.name)
		}
	}
	for _, g := range commandGroups {
		if !strings.Contains(text, "\n  "+g+"\n") {
			t.Errorf("group %s missing", g)
		}
	}
	for _, k := range keyBindings {
		if !strings.Contains(text, k.keys) || !strings.Contains(text, k.what) {
			t.Errorf("key %q missing", k.keys)
		}
	}
	// A new command shows up without touching /help.
	commands = append(commands, command{name: "zzz", help: "a test command", group: "Other"})
	defer func() { commands = commands[:len(commands)-1] }()
	if !strings.Contains(helpText(), "/zzz") {
		t.Error("an added command is not in /help")
	}
}

func TestArgumentCompletion(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	menu := func(typed string) []completion {
		m.editor.setValue("")
		m.editor.menu = nil
		typeText(m, typed)
		return m.editor.menu
	}
	if got := menu("/model son55"); len(got) != 0 {
		t.Errorf("/model takes substrings, not fuzzy matches: %d", len(got))
	}
	if got := menu("/model sonnet-5-5"); len(got) == 0 || !strings.HasSuffix(got[0].text, "claude-sonnet-5-5") || !strings.Contains(m.editor.menuView(120), "/model anthropic/claude-sonnet-5-5") {
		t.Errorf("/model sonnet-5-5: %+v", got)
	}
	if got := menu("/login anth"); len(got) != 1 || got[0].text != "login anthropic" || !strings.Contains(got[0].help, "key from $ANTHROPIC_API_KEY") {
		t.Errorf("/login anth: %+v", got)
	}
	if got := menu("/logout "); len(got) != 0 {
		t.Errorf("/logout offers providers without a stored key: %+v", got)
	}
	if got := menu("/permissions a"); len(got) != 3 || got[0].text != "permissions ask" || got[1].text != "permissions auto" || got[2].text != "permissions save" { // prefix matches first
		t.Errorf("/permissions a: %+v", got)
	}
	// Choosing one with enter runs the command with it.
	menu("/thinking hi")
	m.Update(press("enter"))
	if m.agent.Thinking() != "high" || m.editor.value() != "" {
		t.Errorf("enter on an argument: thinking %q, editor %q", m.agent.Thinking(), m.editor.value())
	}
	// Commands show their group; aliases do not show.
	got := menu("/")
	for _, c := range got {
		if c.text == "approvals" || c.text == "exit" {
			t.Errorf("alias /%s in the menu", c.text)
		}
	}
	if !strings.Contains(m.editor.menuView(120), "Other · list the commands") {
		t.Errorf("no group in the menu:\n%s", m.editor.menuView(120))
	}
}

func TestFailuresStayInTheTranscript(t *testing.T) {
	defer verifyNoLeaks(t)
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	for cmd, want := range map[string]string{
		"/frobnicate": "⚠ Unknown command /frobnicate: see /help.",
		"/name":       "⚠ Usage: /name <text>.",
		"/copy":       "⚠ No code blocks to copy.",
		"/thinking x": "⚠ Thinking levels:",
	} {
		submit(m, cmd)
		if !strings.Contains(plain(m.transcript(100)), want) {
			t.Errorf("%s: transcript lacks %q", cmd, want)
		}
	}
}
