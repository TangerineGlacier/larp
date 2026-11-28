package tui

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// finishBash delivers a running "!" command's messages until it has ended.
func finishBash(t *testing.T, m *tuiModel) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for m.bash != nil {
		if time.Now().After(deadline) {
			t.Fatal("the command did not end")
		}
		m.Update(m.bash.wait()())
	}
}

func needShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell commands")
	}
}

// TestUserBash (TUI-028): "!cmd" runs in the working directory without a model turn; its output
// shows like a bash call's and the model sees it next turn; "!!cmd" is kept from the model; a
// resumed transcript shows both as they were.
func TestUserBash(t *testing.T) {
	needShell(t)
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("I see it.").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	m.editor.setValue("!echo")
	if view := plain(m.View().Content); !strings.Contains(view, "run in the shell") {
		t.Errorf("no shell hint for a ! prompt:\n%s", view)
	}
	if cmd := submit(m, "!printf 'one\\ntwo\\n'; pwd"); cmd == nil || m.bash == nil || m.running {
		t.Fatalf("! did not start a command (running=%v)", m.running)
	}
	finishBash(t, m)
	view := plain(m.View().Content)
	for _, want := range []string{"!printf 'one\\ntwo\\n'; pwd", "3 lines · exit 0"} {
		if !strings.Contains(view, want) {
			t.Errorf("transcript missing %q:\n%s", want, view)
		}
	}
	if p.Calls() != 0 {
		t.Error("a model turn ran")
	}
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}) // ctrl+o expands it, as a bash call's
	if view := plain(m.View().Content); !strings.Contains(view, "one") || !strings.Contains(view, "two") {
		t.Errorf("ctrl+o did not expand the output:\n%s", view)
	}
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if help := helpText(); !strings.Contains(help, "!cmd") || !strings.Contains(help, "!!cmd") {
		t.Error("/help does not list ! and !!")
	}
	var rec *contract.BashExecutionMessage
	for _, msg := range m.agent.Messages() {
		if b, ok := msg.(*contract.BashExecutionMessage); ok {
			rec = b
		}
	}
	if rec == nil || !strings.Contains(rec.Output, "two") || !strings.Contains(rec.Output, rt.Env().CWD()) || rec.ExitCode == nil {
		t.Fatalf("recorded: %+v", rec)
	}

	submit(m, "!!echo secret-output")
	finishBash(t, m)
	if !strings.Contains(plain(m.View().Content), "not shown to the model") {
		t.Error("!! is not marked")
	}

	submit(m, "what did you see?")
	drainRun(t, m)
	sent, _ := json.Marshal(p.Requests()[0].Messages)
	if !strings.Contains(string(sent), "two") || !strings.Contains(string(sent), "printf") {
		t.Error("the model did not get the ! command")
	}
	if strings.Contains(string(sent), "secret-output") {
		t.Error("the model got the !! command")
	}

	// Resumed: the same transcript from the messages.
	again := newTUIModel(context.Background(), rt, nil)
	defer again.close()
	again.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view = plain(again.View().Content)
	for _, want := range []string{"!printf", "3 lines · exit 0", "!!echo secret-output", "not shown to the model"} {
		if !strings.Contains(view, want) {
			t.Errorf("resumed transcript missing %q:\n%s", want, view)
		}
	}
}

// TestUserBashStopsAndRefuses: esc and ctrl+c stop a command (ctrl+c does not quit); a failing
// command shows its exit code; "!" alone, "!" during a run and a message during a command are
// refused; closing the TUI stops a command still running.
func TestUserBashStopsAndRefuses(t *testing.T) {
	needShell(t)
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	submit(m, "!")
	if !strings.HasPrefix(m.status, "usage: !<command>") {
		t.Errorf("empty: %q", m.status)
	}
	m.running = true
	submit(m, "!ls")
	if !strings.Contains(m.status, "once the agent is idle") || m.bash != nil {
		t.Errorf("during a run: %q", m.status)
	}
	m.running = false

	start := time.Now()
	submit(m, "!echo begun; sleep 30")
	m.Update(m.bash.wait()()) // its first output
	submit(m, "hello")
	if !strings.Contains(m.status, "still running") {
		t.Errorf("a message during a command: %q", m.status)
	}
	m.Update(press("esc"))
	finishBash(t, m)
	if time.Since(start) > 15*time.Second || m.status != "command stopped" || !strings.Contains(plain(m.View().Content), "aborted") {
		t.Errorf("esc: status %q after %v\n%s", m.status, time.Since(start), plain(m.View().Content))
	}

	submit(m, "!sleep 30")
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if m.quitting || !strings.Contains(m.status, "stopping the command") {
		t.Errorf("ctrl+c: quitting %v, status %q", m.quitting, m.status)
	}
	finishBash(t, m)

	submit(m, "!exit 3")
	finishBash(t, m)
	if !strings.Contains(plain(m.View().Content), "exit 3") {
		t.Error("the exit code is not shown")
	}

	submit(m, "!sleep 30")
	m.close() // must stop it and wait
	if m.bash == nil {
		t.Fatal("unexpected: no command")
	}
	select {
	case <-m.bash.done:
	default:
		t.Error("close left the command running")
	}
}

func TestParseUserBash(t *testing.T) {
	for in, want := range map[string]struct {
		cmd         string
		exclude, ok bool
	}{
		"!ls -la": {"ls -la", false, true}, "!! git log": {"git log", true, true}, "! ": {"", false, true}, "ls": {"", false, false},
	} {
		cmd, exclude, ok := parseUserBash(in)
		if cmd != want.cmd || exclude != want.exclude || ok != want.ok {
			t.Errorf("%q: %q %v %v", in, cmd, exclude, ok)
		}
	}
}

// TestUserBashBlocksSessionChanges: while a "!" command runs, the session cannot change (its
// result would be recorded in a closed agent and lost) and /larp and /compact do not start a run,
// as a plain prompt does not.
func TestUserBashBlocksSessionChanges(t *testing.T) {
	needShell(t)
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	submit(m, "hi")
	drainRun(t, m)
	agent := m.agent
	submit(m, "!sleep 0.3; echo done")
	for _, cmd := range []string{"/new", "/resume", "/fork", "/larp", "/compact"} {
		submit(m, cmd)
		if m.agent != agent || m.running || m.picker != nil || !strings.Contains(m.status, "shell command") {
			t.Errorf("%s during a ! command: running=%v picker=%v status %q", cmd, m.running, m.picker != nil, m.status)
		}
		m.picker = nil
	}
	finishBash(t, m)
	if !strings.Contains(m.status, "the model sees it") {
		t.Errorf("after the command: %q", m.status)
	}
	var recorded bool
	for _, msg := range m.agent.Messages() {
		if b, ok := msg.(*contract.BashExecutionMessage); ok && strings.Contains(b.Output, "done") {
			recorded = true
		}
	}
	if !recorded {
		t.Error("the command was not recorded")
	}
}
