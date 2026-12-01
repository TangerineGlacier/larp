package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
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

// feeder delivers a model's events and approval questions, as Bubble Tea would: the events from
// a goroutine for the model's lifetime (it ends when the model is closed), the questions through
// the agent's Approver, which it stands in for the program as (Send).
type feeder struct {
	msgs    chan tea.Msg
	timeout time.Duration // how long a run may take; 10 seconds by default
}

func newFeeder(t *testing.T, m *tuiModel) *feeder {
	f := &feeder{msgs: make(chan tea.Msg, 64), timeout: 10 * time.Second}
	m.agent.SetApprover(teabridge.NewApprover(f))
	t.Cleanup(func() { m.agent.SetApprover(nil) })
	f.follow(m)
	return f
}

// follow delivers the events of m's current subscription, until it is closed (a session switch
// starts a new one).
func (f *feeder) follow(m *tuiModel) {
	next := m.sub.Next()
	go func() {
		for {
			msg := next()
			if _, closed := msg.(teabridge.ClosedMsg); closed {
				return
			}
			f.msgs <- msg
		}
	}()
}

// Send implements teabridge.Sender.
func (f *feeder) Send(msg tea.Msg) { f.msgs <- msg }

// pump runs until the run ends. answer is called with every question on screen and must answer it
// with a key press.
func (f *feeder) pump(t *testing.T, m *tuiModel, answer func(m *tuiModel)) {
	t.Helper()
	deadline := time.After(f.timeout)
	for m.running {
		select {
		case msg := <-f.msgs:
			m.Update(msg)
			if len(m.dialogs) > 0 {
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
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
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
		writeTurn("off.txt"), larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f := newFeeder(t, m)
	cwd := rt.Env().CWD()

	// Allowed: the question shows what the call does, and the file is written.
	var shown string
	submit(m, "write yes")
	f.pump(t, m, func(m *tuiModel) {
		shown = plain(m.View().Content)
		m.Update(press("y"))
	})
	for _, want := range []string{"Allow the write tool?", "write yes.txt", "hello", "Allow always", "APPROVE?", "permissions: ask"} {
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

	// ⇧tab cycles ask → auto → off; off does not ask.
	m.Update(press("shift+tab"))
	// No permission hook in hooks.json: auto mode has no classifier, and the status says it asks.
	if rt.PermissionMode() != permission.ModeAuto || !strings.Contains(m.status, "no classifier is set up") {
		t.Fatalf("shift+tab: mode %s, status %q", rt.PermissionMode(), m.status)
	}
	m.Update(press("shift+tab"))
	if rt.PermissionMode() != permission.ModeOff {
		t.Fatalf("shift+tab twice: mode %s", rt.PermissionMode())
	}
	submit(m, "write off")
	f.pump(t, m, func(m *tuiModel) { t.Error("off mode asked"); m.Update(press("y")) })
	if _, err := os.Stat(filepath.Join(cwd, "off.txt")); err != nil {
		t.Errorf("write did not run in off mode: %v", err)
	}
	if !strings.Contains(plain(m.header()), "permissions: off") {
		t.Errorf("header %q", plain(m.header()))
	}
}

// TestTUIAsksAfterNewSession: the agent of a session switched to (/new, /resume, /fork) asks the
// person too. Without the program's approver it has no one to ask, and every question is denied.
func TestTUIAsksAfterNewSession(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"after.txt","content":"hello\n"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f := &feeder{msgs: make(chan tea.Msg, 64), timeout: 10 * time.Second}
	m.approver = teabridge.NewApprover(f) // as Run sets it
	m.agent.SetApprover(m.approver)
	t.Cleanup(func() { m.rt.Agent().SetApprover(nil) })

	first := m.agent
	submit(m, "/new")
	if m.agent == first {
		t.Fatal("/new did not switch sessions")
	}
	f.follow(m)
	asked := false
	submit(m, "write after")
	f.pump(t, m, func(m *tuiModel) { asked = true; m.Update(press("y")) })
	if !asked {
		t.Error("the new session's write was not asked about")
	}
	if _, err := os.Stat(filepath.Join(rt.Env().CWD(), "after.txt")); err != nil {
		t.Errorf("allowed write did not run: %v", err)
	}
}

// TestTUIAllowAlways: "allow always" grants the rule the question names: the command, not the
// whole tool (D-081). The same command runs again without asking; a different one still asks.
func TestTUIAllowAlways(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"touch one.txt"}`).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"touch one.txt"}`).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"touch two.txt"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	f := newFeeder(t, m)
	var asked []string
	submit(m, "go")
	f.pump(t, m, func(m *tuiModel) {
		var cmd struct{ Command string }
		_ = json.Unmarshal(m.dialogs[0].req.Args, &cmd)
		asked = append(asked, cmd.Command)
		if cmd.Command == "touch one.txt" {
			m.Update(press("a"))     // always allow…
			m.Update(press("enter")) // …this command exactly (the first scope)
			return
		}
		m.Update(press("y"))
	})
	if strings.Join(asked, ",") != "touch one.txt,touch two.txt" {
		t.Errorf("asked about %q, want touch one.txt once, then touch two.txt", asked)
	}
	for _, f := range []string{"one.txt", "two.txt"} {
		if _, err := os.Stat(filepath.Join(rt.Env().CWD(), f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestTUIPermissionCommands(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()

	submit(m, "/permissions off")
	if rt.PermissionMode() != permission.ModeOff {
		t.Errorf("/permissions off: %s", rt.PermissionMode())
	}
	submit(m, "/permissions")
	if rt.PermissionMode() != permission.ModeAsk {
		t.Errorf("/permissions cycles: %s", rt.PermissionMode())
	}
	submit(m, "/approvals auto") // the old name still works
	if rt.PermissionMode() != permission.ModeAuto {
		t.Errorf("/approvals auto: %s", rt.PermissionMode())
	}
	submit(m, "/permissions risky")
	if rt.PermissionMode() != permission.ModeAuto || !strings.Contains(m.status, "risky") {
		t.Errorf("unknown mode: %s, status %q", rt.PermissionMode(), m.status)
	}
	submit(m, "/permissions save")
	if view := plain(m.View().Content); !strings.Contains(view, `"auto" is now the default`) {
		t.Errorf("view:\n%s", view)
	}
}

// TestTUIPasteGoesToTheOpenInput: a paste lands where typing would: a picker's filter, and
// nowhere while a question is open. It never reaches the editor behind them.
func TestTUIPasteGoesToTheOpenInput(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	submit(m, "/model")
	m.Update(tea.PasteMsg{Content: "opus-5-5"})
	if m.picker == nil || m.picker.filter.Value() != "opus-5-5" || m.editor.value() != "" {
		t.Fatalf("paste in the picker: filter %q, editor %q", m.picker.filter.Value(), m.editor.value())
	}
	if !strings.Contains(plain(m.View().Content), "claude-opus-5-5") {
		t.Errorf("the pasted filter did not narrow the list:\n%s", plain(m.View().Content))
	}
	m.Update(press("esc"))

	m.Update(teabridge.ApprovalRequestMsg{
		Request: contract.ApprovalRequest{ToolCallID: "c1", ToolName: "bash", Args: []byte(`{"command":"ls"}`)},
		Reply:   func(contract.ApprovalResponse) {},
	})
	m.Update(tea.PasteMsg{Content: "rm -rf /"})
	if m.editor.value() != "" {
		t.Errorf("a paste during a question reached the editor: %q", m.editor.value())
	}

	m.dialogs = nil
	m.Update(tea.PasteMsg{Content: "hello"})
	if m.editor.value() != "hello" {
		t.Errorf("with nothing open a paste goes to the editor: %q", m.editor.value())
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
	m.Update(tea.PasteMsg{Content: "sk-secret"}) // keys are pasted, not typed
	if m.keyEntry.input.Value() != "sk-secret" || m.editor.value() != "" {
		t.Fatalf("paste: key prompt %q, editor %q", m.keyEntry.input.Value(), m.editor.value())
	}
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
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60}) // all of /help on screen

	submit(m, "/help")
	view := plain(m.View().Content)
	for _, want := range []string{"/model", "/login", "/permissions", "/skill:<name>", "⇧tab"} {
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

// TestTUIPermissionsDir: /permissions dir <path> saves a dir(...) allow rule, so reads there stop
// asking; a bad path, the filesystem root and the home directory are refused.
func TestTUIPermissionsDir(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	shared := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(shared); err == nil {
		shared = resolved
	}
	submit(m, "/permissions dir "+shared)
	if got := rt.AllowRules(); len(got) != 1 || got[0] != "dir("+shared+")" {
		t.Fatalf("rules after /permissions dir: %v", got)
	}
	submit(m, "/permissions dir "+shared) // again: still one rule
	if got := rt.AllowRules(); len(got) != 1 {
		t.Errorf("a second add duplicated the rule: %v", got)
	}

	for _, bad := range []string{"", "/nonexistent-dir-for-larp-test", "/", "~", filepath.Join(shared, "missing")} {
		submit(m, "/permissions dir "+bad)
		if got := rt.AllowRules(); len(got) != 1 {
			t.Errorf("/permissions dir %q added a rule: %v", bad, got)
		}
	}
	// A plain file is not a directory.
	f := filepath.Join(shared, "a.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	submit(m, "/permissions dir "+f)
	if got := rt.AllowRules(); len(got) != 1 {
		t.Errorf("a file was added: %v", got)
	}
}

// openAutoRuntime is a runtime in auto mode whose permission hook names backends from settings.json.
func openAutoRuntime(t *testing.T, backends, tiers string) *app.Runtime {
	t.Helper()
	home := t.TempDir()
	for name, body := range map[string]string{
		"settings.json": `{"decide":{"backends":{` + backends + `}}}`,
		"hooks.json":    `{"hooks":{"permission":{"mode":"on","tiers":[` + tiers + `]}}}`,
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), Provider: larptest.NewMockProvider(), NoSession: true, Interactive: true, PermissionMode: "auto",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	return rt
}

// A decision backend that cannot be opened is said so in the transcript, once, and the header shows
// what decides in auto mode (ISSUES.md #7).
func TestTUISaysWhenTheClassifierCannotBeOpened(t *testing.T) {
	defer verifyNoLeaks(t)
	t.Setenv("LARP_TEST_NO_SUCH_KEY", "")
	rt := openAutoRuntime(t,
		`"gemini":{"type":"gemini","apiKeyEnv":"LARP_TEST_NO_SUCH_KEY"}`, `"gemini"`)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	view := plain(m.View().Content)
	if !strings.Contains(view, "Auto mode cannot use its classifier") || !strings.Contains(view, "LARP_TEST_NO_SUCH_KEY is empty") {
		t.Errorf("no notice at start-up:\n%s", view)
	}
	if !strings.Contains(view, "permissions: auto (classifier down: asks)") {
		t.Errorf("header:\n%s", view)
	}
	// Said once: cycling the mode away and back does not repeat it.
	m.cyclePermissionMode() // off
	m.cyclePermissionMode() // ask
	m.cyclePermissionMode() // auto
	if n := strings.Count(plain(m.View().Content), "Auto mode cannot use its classifier"); n != 1 {
		t.Errorf("notice shown %d times", n)
	}
}

// With a working classifier the header names its tiers; without a permission hook it says auto asks.
func TestTUIHeaderNamesWhatDecidesInAutoMode(t *testing.T) {
	defer verifyNoLeaks(t)
	t.Setenv("LARP_TEST_KEY", "k")
	rt := openAutoRuntime(t,
		`"d1":{"type":"system-one","url":"http://127.0.0.1:1/v1","apiKey":"local","model":"d1"},"gemini":{"type":"gemini","apiKeyEnv":"LARP_TEST_KEY"}`,
		`"d1","gemini"`)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	view := plain(m.View().Content)
	if !strings.Contains(view, "permissions: auto · d1→gemini") || strings.Contains(view, "cannot use its classifier") {
		t.Errorf("header:\n%s", view)
	}

	plainRT := newRuntime(t, larptest.NewMockProvider(), permission.ModeAuto)
	m2 := newTUIModel(context.Background(), plainRT, nil)
	defer m2.close()
	m2.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if view := plain(m2.View().Content); !strings.Contains(view, "permissions: auto (no classifier: asks)") {
		t.Errorf("header without a hook:\n%s", view)
	}
}
