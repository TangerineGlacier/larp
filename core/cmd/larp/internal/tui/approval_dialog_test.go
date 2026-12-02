package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

// dialogModel is a TUI model with one request open. The returned channel carries the answer.
func dialogModel(t *testing.T, req contract.ApprovalRequest) (*tuiModel, <-chan contract.ApprovalResponse) {
	t.Helper()
	rt := newRuntime(t, larptest.NewMockProvider(larptest.Turn().Text("ok").Build()), "")
	m := newTUIModel(context.Background(), rt, nil)
	t.Cleanup(m.close)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	got := make(chan contract.ApprovalResponse, 1)
	m.Update(teabridge.ApprovalRequestMsg{Request: req, Reply: func(r contract.ApprovalResponse) { got <- r }})
	return m, got
}

var bashAsk = contract.ApprovalRequest{
	ToolCallID: "call_1", ToolName: "bash", Args: []byte(`{"command":"rm -rf build"}`), Title: "Run a shell command?",
	Message: "The command deletes a directory.", Tier: "high", Rule: "Bash(rm -rf build)", TimeoutMs: 300000,
}

func TestTUIApprovalDialogShowsTheCall(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	m, _ := dialogModel(t, bashAsk)
	view := plain(m.View().Content)
	for _, want := range []string{
		"Run a shell command?", "[high risk]", "The command deletes a directory.", "bash", "rm -rf build",
		"Allow once", "Allow always", "Deny", "denied automatically after 5m", "waiting for your approval: bash",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Ask anything") {
		t.Errorf("the input is still shown under the dialog:\n%s", view)
	}
	if h := strings.Count(m.View().Content, "\n") + 1; h > 30 {
		t.Errorf("the view is %d lines in a 30 line terminal", h)
	}
}

func TestTUIApprovalAnswers(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	for _, c := range []struct {
		name string
		keys []string
		want contract.ApprovalResponse
		line string
	}{
		{"y allows once", []string{"y"}, contract.ApprovalResponse{Choice: contract.AllowOnce}, "allowed once: bash"},
		{"a then enter allows always with the rule (the narrowest scope)", []string{"a", "enter"}, contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(rm -rf build)"}, "always allowed: bash"},
		{"n denies", []string{"n"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"esc denies", []string{"esc"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"enter chooses the highlighted first option", []string{"enter"}, contract.ApprovalResponse{Choice: contract.AllowOnce}, "allowed once: bash"},
		{"tab then enter chooses allow always", []string{"tab", "enter", "enter"}, contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(rm -rf build)"}, "always allowed: bash"},
		{"deny with a note", []string{"tab", "tab", "enter", "u", "s", "e", " ", "c", "p", "enter"}, contract.ApprovalResponse{Choice: contract.Deny, Message: "use cp"}, "denied: bash (use cp)"},
		{"deny with an empty note", []string{"tab", "tab", "enter", "enter"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"esc in the note denies without it", []string{"tab", "tab", "enter", "x", "esc"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, got := dialogModel(t, bashAsk)
			for _, k := range c.keys {
				m.Update(press(k))
			}
			select {
			case r := <-got:
				if r != c.want {
					t.Errorf("answered %+v, want %+v", r, c.want)
				}
			default:
				t.Fatal("no answer")
			}
			view := plain(m.View().Content)
			if len(m.dialogs) != 0 || !strings.Contains(view, "Ask anything") || strings.Contains(view, "Allow once") {
				t.Errorf("the dialog did not close:\n%s", view)
			}
			if !strings.Contains(view, c.line) {
				t.Errorf("the transcript does not say %q:\n%s", c.line, view)
			}
		})
	}
}

func TestTUIApprovalWithoutRuleDoesNotOfferAlways(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	req := bashAsk
	req.Rule = ""
	m, got := dialogModel(t, req)
	if view := plain(m.View().Content); strings.Contains(view, "Allow always") {
		t.Errorf("allow always offered without a rule:\n%s", view)
	}
	m.Update(press("a")) // not offered: nothing happens
	select {
	case r := <-got:
		t.Fatalf("answered %+v with a key that is not offered", r)
	default:
	}
	m.Update(press("y"))
	if r := <-got; r.Choice != contract.AllowOnce {
		t.Errorf("answered %+v", r)
	}
}

func TestTUIApprovalSwallowsTypingAndQueuesAskHeldBehindIt(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	m, got := dialogModel(t, bashAsk)
	m.Update(press("x"))
	m.Update(press("q"))
	if m.editor.value() != "" {
		t.Errorf("typing reached the editor: %q", m.editor.value())
	}
	second := bashAsk
	second.ToolCallID, second.ToolName = "call_2", "write"
	var got2 contract.ApprovalResponse
	answered2 := false
	m.Update(teabridge.ApprovalRequestMsg{Request: second, Reply: func(r contract.ApprovalResponse) { got2, answered2 = r, true }})
	if view := plain(m.View().Content); !strings.Contains(view, "bash") || answered2 {
		t.Errorf("the first dialog must stay in front:\n%s", view)
	}
	m.Update(press("y"))
	<-got
	if view := plain(m.View().Content); len(m.dialogs) != 1 || !strings.Contains(view, "write") {
		t.Errorf("the second dialog did not come up:\n%s", view)
	}
	m.Update(press("n"))
	if !answered2 || got2.Choice != contract.Deny {
		t.Errorf("second answer %+v (%v)", got2, answered2)
	}
}

func TestTUIApprovalEndedClosesTheDialog(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	for name, c := range map[string]struct {
		msg  tea.Msg
		want string
	}{
		"abort":    {teabridge.ApprovalEndedMsg{ToolCallID: "call_1"}, "approval cancelled"},
		"timeout":  {teabridge.ApprovalEndedMsg{ToolCallID: "call_1", TimedOut: true}, "approval timed out: denied"},
		"resolved": {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := dialogModel(t, bashAsk)
			if c.msg == nil {
				m.apply(&contract.ApprovalResolved{ToolCallID: "call_1", Choice: contract.Deny, By: contract.ByTimeout})
			} else {
				m.Update(c.msg)
			}
			view := plain(m.View().Content)
			if len(m.dialogs) != 0 || !strings.Contains(view, "Ask anything") {
				t.Errorf("the dialog stayed open:\n%s", view)
			}
			if !strings.Contains(m.status, c.want) {
				t.Errorf("status %q, want %q", m.status, c.want)
			}
			// An unrelated call changes nothing.
			m.Update(teabridge.ApprovalEndedMsg{ToolCallID: "other"})
		})
	}
}

// pumpApproval runs the model through one run, delivering what the Approver sent to the program.
func pumpApproval(t *testing.T, m *tuiModel, col *msgCollector, onMsg func(tea.Msg)) {
	t.Helper()
	events := make(chan tea.Msg)
	go func() {
		for {
			msg := m.sub.Next()()
			select {
			case events <- msg:
			case <-time.After(10 * time.Second):
				return
			}
			if _, closed := msg.(teabridge.ClosedMsg); closed {
				return
			}
		}
	}()
	deadline := time.After(15 * time.Second)
	for m.running {
		select {
		case msg := <-events:
			if _, closed := msg.(teabridge.ClosedMsg); closed {
				t.Fatal("stream closed before the run ended")
			}
			m.Update(msg)
		case msg := <-col.ch:
			m.Update(msg)
			onMsg(msg)
		case <-deadline:
			t.Fatal("the run did not finish")
		}
	}
	m.sub.Close()
	for range events {
		break
	}
}

type msgCollector struct{ ch chan tea.Msg }

func (c *msgCollector) Send(m tea.Msg) { c.ch <- m }

// askingModel is a TUI over a runtime in ask mode whose model writes a file, so the permission
// layer asks; the questions go to col.
func askingModel(t *testing.T, col *msgCollector) *tuiModel {
	t.Helper()
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"x.txt","content":"x"}`).Build(), larptest.Turn().Text("all done").Build())
	rt := newRuntime(t, p, permission.ModeAsk)
	rt.Agent().SetApprover(teabridge.NewApprover(col))
	t.Cleanup(func() { rt.Agent().SetApprover(nil) })
	m := newTUIModel(context.Background(), rt, []string{"look"})
	t.Cleanup(m.close)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func TestTUIAnswersAnAskFromARealRun(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	col := &msgCollector{ch: make(chan tea.Msg, 10)}
	m := askingModel(t, col)
	m.Init()
	pumpApproval(t, m, col, func(msg tea.Msg) {
		if _, ok := msg.(teabridge.ApprovalRequestMsg); ok {
			if view := plain(m.View().Content); !strings.Contains(view, "Allow the write tool?") || !strings.Contains(view, "[medium risk]") ||
				!strings.Contains(view, "write x.txt") {
				t.Errorf("dialog missing:\n%s", view)
			}
			m.Update(press("y"))
		}
	})
	view := plain(m.View().Content)
	if !strings.Contains(view, "allowed once: write") || !strings.Contains(view, "all done") {
		t.Errorf("view:\n%s", view)
	}
}

func TestTUIAbortWhileTheDialogIsOpen(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	col := &msgCollector{ch: make(chan tea.Msg, 10)}
	m := askingModel(t, col)
	m.Init()
	sawEnded := false
	pumpApproval(t, m, col, func(msg tea.Msg) {
		switch msg.(type) {
		case teabridge.ApprovalRequestMsg:
			m.agent.Abort() // the run is aborted while the dialog is open
		case teabridge.ApprovalEndedMsg:
			sawEnded = true
			if len(m.dialogs) != 0 {
				t.Error("the dialog stayed open after the abort")
			}
		}
	})
	if !sawEnded {
		t.Error("the program was not told that the question ended")
	}
	if !strings.Contains(m.status, "aborted") {
		t.Errorf("status %q", m.status)
	}
}

// TestTUICtrlCWhileTheDialogIsOpen: ctrl+c with a question open stops the run (the question is
// cancelled) and does not quit.
func TestTUICtrlCWhileTheDialogIsOpen(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	col := &msgCollector{ch: make(chan tea.Msg, 10)}
	m := askingModel(t, col)
	m.Init()
	pumpApproval(t, m, col, func(msg tea.Msg) {
		if _, ok := msg.(teabridge.ApprovalRequestMsg); ok {
			m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		}
	})
	if m.quitting || len(m.dialogs) != 0 || !strings.Contains(m.status, "aborted") {
		t.Errorf("quitting %v, dialogs %d, status %q", m.quitting, len(m.dialogs), m.status)
	}
}

func TestHumanDuration(t *testing.T) {
	for ms, want := range map[int64]string{30000: "30s", 60000: "1m", 90000: "1m30s", 300000: "5m"} {
		if got := humanDuration(ms); got != want {
			t.Errorf("%d: %s, want %s", ms, got, want)
		}
	}
}

// A command run in the background is shown as a command, as bash is.
func TestPreviewOfABackgroundCommand(t *testing.T) {
	got := previewCall("bg_start", []byte(`{"command":"npm run dev\nnpm test"}`))
	if got.Summary != "bg_start" || len(got.Lines) != 2 || got.Lines[0] != "npm run dev" {
		t.Errorf("preview %+v", got)
	}
	if got := previewCall("bash", []byte(`{"command":"ls"}`)); got.Summary != "bash" {
		t.Errorf("bash preview %+v", got)
	}
}

// longCommand is a heredoc of n lines, as a model writes a file through bash.
func longCommand(n int) string {
	var b strings.Builder
	b.WriteString("cat > notes.md <<'EOF'\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %03d of the heredoc\n", i)
	}
	b.WriteString("EOF")
	return b.String()
}

// A command taller than the terminal does not push the buttons off the screen or squeeze the
// transcript away: its text is cut to the rows left and scrolls (ISSUES.md #10).
func TestTUIApprovalLongCommandKeepsTheButtonsAndScrolls(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	cmd := longCommand(60)
	args, _ := json.Marshal(map[string]string{"command": cmd})
	m, got := dialogModel(t, contract.ApprovalRequest{
		ToolCallID: "call_1", ToolName: "bash", Args: args, Title: "Run a shell command?",
		Message: cmd, Tier: "medium", Rule: "Bash(cat)", TimeoutMs: 300000,
	})
	view := plain(m.View().Content)
	for _, want := range []string{"Run a shell command?", "line 001", "Allow once", "Allow always", "Deny", "y allow once", "denied automatically", "pgup/pgdn scroll"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "line 060") {
		t.Errorf("the end of a 60-line command is shown without scrolling:\n%s", view)
	}
	if h := strings.Count(m.View().Content, "\n") + 1; h > 30 {
		t.Errorf("the view is %d lines in a 30 line terminal", h)
	}
	if m.view.Height() < approvalMinTranscript {
		t.Errorf("the transcript has %d rows", m.view.Height())
	}
	// A command shown once, not again as a preview.
	if n := strings.Count(view, "line 001"); n != 1 {
		t.Errorf("the command's first line is shown %d times:\n%s", n, view)
	}

	for range 10 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	view = plain(m.View().Content)
	if !strings.Contains(view, "line 060") || strings.Contains(view, "line 001") {
		t.Errorf("pgdown did not reach the end:\n%s", view)
	}
	if !strings.Contains(view, "Allow once") || !strings.Contains(view, "Deny") {
		t.Errorf("the buttons went when scrolling:\n%s", view)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if v := plain(m.View().Content); strings.Contains(v, "line 060") || !strings.Contains(v, "line 045") {
		t.Errorf("pgup did not move back a page:\n%s", v)
	}
	// The wheel scrolls it too, and the dialog still answers.
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	select {
	case r := <-got:
		if r.Choice != contract.AllowOnce {
			t.Errorf("answer %+v", r)
		}
	default:
		t.Error("y did not answer the dialog")
	}
}

// A command of over 40 lines is shown once, though the preview is capped at 40 (ISSUES.md #11).
func TestTUIApprovalLongCommandIsNotShownTwice(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	cmd := longCommand(70)
	args, _ := json.Marshal(map[string]string{"command": cmd})
	m, _ := dialogModel(t, contract.ApprovalRequest{ToolCallID: "c", ToolName: "bash", Args: args, Message: cmd})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 200}) // tall enough to show everything
	view := plain(m.View().Content)
	if n := strings.Count(view, "line 001"); n != 1 {
		t.Errorf("first line shown %d times:\n%s", n, view)
	}
	if strings.Contains(view, "more lines") {
		t.Errorf("a preview copy was added:\n%s", view)
	}
	// A message that does not quote the command still gets the preview.
	m2, _ := dialogModel(t, contract.ApprovalRequest{ToolCallID: "c", ToolName: "bash", Args: args, Message: "writes a file"})
	if v := plain(m2.View().Content); !strings.Contains(v, "line 001") {
		t.Errorf("no preview of a command the message does not quote:\n%s", v)
	}
}
