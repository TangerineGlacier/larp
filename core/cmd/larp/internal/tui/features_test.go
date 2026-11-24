package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

// noKeys hides every provider key the environment may have.
func noKeys(t *testing.T) {
	t.Helper()
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			t.Setenv(env, "")
		}
	}
}

// feeder delivers a model's events and approval questions, as Bubble Tea would, from one pair of
// goroutines for the model's lifetime (they end when the model is closed).
type feeder struct {
	msgs    chan tea.Msg
	timeout time.Duration // how long a run may take; 10 seconds by default
}

func newFeeder(m *tuiModel) *feeder {
	f := &feeder{msgs: make(chan tea.Msg, 64), timeout: 10 * time.Second}
	next, ask := m.sub.Next(), m.waitApproval()
	go func() {
		for {
			msg := next()
			if _, closed := msg.(teabridge.ClosedMsg); closed {
				return
			}
			f.msgs <- msg
		}
	}()
	go func() {
		for {
			msg := ask()
			if msg == nil {
				return
			}
			f.msgs <- msg
		}
	}()
	return f
}

// pump runs until the run ends. answer is called with every question on screen and must answer it
// with a key press.
func (f *feeder) pump(t *testing.T, m *tuiModel, answer func(m *tuiModel)) {
	t.Helper()
	deadline := time.After(f.timeout)
	for m.running {
		select {
		case msg := <-f.msgs:
			m.Update(msg)
			if m.pending != nil {
				answer(m)
			}
		case <-deadline:
			t.Fatal("run did not end")
		}
	}
}

func press(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func submit(m *tuiModel, text string) tea.Cmd {
	m.editor.setValue(text)
	_, cmd := m.Update(press("enter"))
	return cmd
}

func TestTUIApprovals(t *testing.T) {
	defer verifyNoLeaks(t)
	writeTurn := func(name string) larptest.TurnScript {
		return larptest.Turn().ToolCall("write", `{"path":"`+name+`","content":"hello\n"}`).Build()
	}
	p := larptest.NewMockProvider(
		writeTurn("yes.txt"), larptest.Turn().Text("wrote it").Build(),
		writeTurn("no.txt"), larptest.Turn().Text("ok, I will wait").Build(),
		writeTurn("risky.txt"), larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, approval.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f := newFeeder(m)
	cwd := rt.Env().CWD()

	// Allowed: the question shows what the call does, and the file is written.
	var shown string
	submit(m, "write yes")
	f.pump(t, m, func(m *tuiModel) {
		shown = plain(m.View().Content)
		m.Update(press("y"))
	})
	for _, want := range []string{"Allow write?", "write yes.txt (1 line)", "hello", "always allow write", "APPROVE?", "approvals: ask"} {
		if !strings.Contains(shown, want) {
			t.Errorf("question missing %q:\n%s", want, shown)
		}
	}
	if _, err := os.Stat(filepath.Join(cwd, "yes.txt")); err != nil {
		t.Errorf("allowed write did not run: %v", err)
	}

	// Denied: nothing is written and the model is told.
	submit(m, "write no")
	f.pump(t, m, func(m *tuiModel) { m.Update(press("n")) })
	if _, err := os.Stat(filepath.Join(cwd, "no.txt")); err == nil {
		t.Error("denied write ran")
	}
	if !strings.Contains(plain(m.View().Content), "ok, I will wait") {
		t.Error("run did not continue after the refusal")
	}

	// Risky mode: a new small file is not asked about.
	m.Update(press("shift+tab"))
	if rt.ApprovalMode() != approval.ModeRisky || !strings.Contains(m.status, "destructive") {
		t.Fatalf("shift+tab: mode %s, status %q", rt.ApprovalMode(), m.status)
	}
	submit(m, "write risky")
	f.pump(t, m, func(m *tuiModel) { t.Error("risky mode asked about a new file"); m.Update(press("y")) })
	if _, err := os.Stat(filepath.Join(cwd, "risky.txt")); err != nil {
		t.Errorf("write did not run in risky mode: %v", err)
	}
	if !strings.Contains(plain(m.header()), "approvals: risky") {
		t.Errorf("header %q", plain(m.header()))
	}
}

func TestTUIApprovalAlwaysAndModeSwitch(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"echo one"}`).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"echo two"}`).Build(),
		larptest.Turn().ToolCall("write", `{"path":"a.txt","content":"x"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, approval.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	f := newFeeder(m)
	var asked []string
	submit(m, "go")
	f.pump(t, m, func(m *tuiModel) {
		asked = append(asked, m.pending.Call.ToolName)
		if m.pending.Call.ToolName == "bash" {
			m.Update(press("a")) // always allow bash
			return
		}
		// Switching to a mode that does not ask about this call lets it run: risky does not ask
		// about a small new file.
		m.Update(press("shift+tab"))
	})
	if strings.Join(asked, ",") != "bash,write" {
		t.Errorf("asked about %v, want bash once, then write", asked)
	}
	if rt.ApprovalMode() != approval.ModeRisky {
		t.Errorf("mode %s", rt.ApprovalMode())
	}
	if _, err := os.Stat(filepath.Join(rt.Env().CWD(), "a.txt")); err != nil {
		t.Errorf("write did not run after switching to risky: %v", err)
	}
}

func TestTUIApprovalCommands(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), approval.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()

	submit(m, "/approvals off")
	if rt.ApprovalMode() != approval.ModeOff {
		t.Errorf("/approvals off: %s", rt.ApprovalMode())
	}
	submit(m, "/approvals")
	if rt.ApprovalMode() != approval.ModeAsk {
		t.Errorf("/approvals cycles: %s", rt.ApprovalMode())
	}
	submit(m, "/approvals sometimes")
	if !strings.Contains(m.status, "unknown approval mode") {
		t.Errorf("status %q", m.status)
	}
	submit(m, "/approvals save")
	submit(m, "/approvals reset")
	view := plain(m.View().Content)
	if !strings.Contains(view, `"ask" is now the default`) || !strings.Contains(view, "Forgot the tools") {
		t.Errorf("view:\n%s", view)
	}
}

func TestTUIModelPickerAndLogin(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	submit(m, "/model")
	if m.picker == nil {
		t.Fatal("/model did not open the picker")
	}
	for _, r := range "anthropic opus-5-5" {
		m.Update(press(string(r)))
	}
	view := plain(m.View().Content)
	if !strings.Contains(view, "anthropic/claude-opus-5-5") || !strings.Contains(view, "needs key") || !strings.Contains(view, "Switch model") {
		t.Fatalf("picker view:\n%s", view)
	}
	m.Update(press("enter"))
	if m.picker != nil || m.keyEntry == nil || m.keyEntry.provider != "anthropic" {
		t.Fatalf("choosing a model without a key: picker %v, key entry %+v", m.picker != nil, m.keyEntry)
	}
	view = plain(m.View().Content)
	if !strings.Contains(view, "API key for anthropic") || !strings.Contains(view, "auth.json") {
		t.Errorf("key prompt:\n%s", view)
	}
	m.keyEntry.input.SetValue("sk-secret")
	if strings.Contains(plain(m.View().Content), "sk-secret") {
		t.Error("the key is shown in clear")
	}
	m.Update(press("enter"))
	if m.keyEntry != nil {
		t.Fatal("key prompt still open")
	}
	if info := rt.Agent().Provider().Info(); info.Provider != "anthropic" || !strings.HasPrefix(info.ID, "claude-opus-5-5") {
		t.Errorf("model after login: %s/%s", info.Provider, info.ID)
	}
	if !strings.Contains(plain(m.View().Content), "Stored an API key for anthropic") {
		t.Error("no confirmation")
	}

	// Direct switch, now that the key is stored; then an unknown model.
	submit(m, "/model anthropic/claude-sonnet-5-5")
	if rt.Agent().Provider().Info().ID != "claude-sonnet-5-5" {
		t.Errorf("/model ref: %s", rt.Agent().Provider().Info().ID)
	}
	submit(m, "/model zzzz-nosuch-model")
	if !strings.Contains(plain(m.View().Content), "✗ model") {
		t.Error("unknown model not reported")
	}

	// /login opens the provider list; esc closes it and the key prompt.
	submit(m, "/login")
	if m.picker == nil || m.picker.kind != pickProvider || !strings.Contains(plain(m.picker.view()), "key stored in auth.json") {
		t.Fatalf("/login picker")
	}
	m.Update(press("down"))
	m.Update(press("esc"))
	submit(m, "/login openai")
	if m.keyEntry == nil || m.keyEntry.provider != "openai" {
		t.Fatal("/login openai")
	}
	m.Update(press("enter")) // empty: stays open
	m.Update(press("esc"))
	if m.keyEntry != nil || m.status != "no key stored" {
		t.Errorf("esc in the key prompt: %q", m.status)
	}

	submit(m, "/logout")
	submit(m, "/logout openai")
	if m.status != "no stored API key for openai" {
		t.Errorf("status %q", m.status)
	}
	submit(m, "/logout anthropic")
	if !strings.Contains(plain(m.View().Content), "Removed the stored API key for anthropic") {
		t.Error("/logout anthropic")
	}
}

func TestTUIModelPickerTyped(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	m.openModelPicker("ollama/qwen3.5")
	if len(m.picker.shown) != 0 || !strings.Contains(plain(m.picker.view()), "enter uses") {
		t.Fatalf("typed model hint:\n%s", plain(m.picker.view()))
	}
	m.Update(press("enter"))
	if info := rt.Agent().Provider().Info(); info.Provider != "ollama" || info.ID != "qwen3.5" {
		t.Errorf("typed model: %s/%s", info.Provider, info.ID)
	}
}

func TestTUICommands(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().Delay(100*time.Millisecond).Text("slow").Build(),
		larptest.Turn().Text("path reply").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	submit(m, "/help")
	view := plain(m.View().Content)
	for _, want := range []string{"/model", "/login", "/approvals", "/skill:<name>", "⇧tab"} {
		if !strings.Contains(view, want) {
			t.Errorf("/help missing %q", want)
		}
	}
	submit(m, "/frobnicate")
	if !strings.Contains(m.status, "unknown command /frobnicate") || m.running {
		t.Errorf("unknown command: %q running=%v", m.status, m.running)
	}
	submit(m, "/copy x")
	if m.status != "usage: /copy [block-number]" {
		t.Errorf("status %q", m.status)
	}

	submit(m, "go slow")
	submit(m, "/model anthropic/claude-opus-5-5")
	if !strings.Contains(m.status, "once the agent is idle") {
		t.Errorf("/model while running: %q", m.status)
	}
	drainRun(t, m)

	// A path is a message, not a command.
	submit(m, "/usr/bin/env is missing")
	if !m.running {
		t.Error("a path was taken for a command")
	}
	drainRun(t, m)
	var sent bool
	for _, msg := range rt.Agent().Messages() {
		if u, ok := msg.(*contract.UserMessage); ok && u.Content.Text() == "/usr/bin/env is missing" {
			sent = true
		}
	}
	if !sent {
		t.Error("path message not sent")
	}
}

func TestTUINoModelNotice(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	rt := newRuntime(t, nil, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	if !strings.Contains(plain(m.View().Content), "No model is set up yet") {
		t.Errorf("no notice:\n%s", plain(m.View().Content))
	}
}
