package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/teabridge"
	"github.com/TangerineGlacier/larp/core/tool"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	}
	r := []rune(s)
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

// dialogModel is a TUI model with one request open. The returned channel carries the answer.
func dialogModel(t *testing.T, req contract.ApprovalRequest) (*tuiModel, <-chan contract.ApprovalResponse) {
	t.Helper()
	a, err := agent.New(agent.Options{Provider: larptest.NewMockProvider(larptest.Turn().Text("ok").Build())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	m := newTUIModel(context.Background(), a, nil, nil, nil)
	t.Cleanup(m.sub.Close)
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
		{"a allows always with the rule", []string{"a"}, contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(rm -rf build)"}, "always allowed: bash"},
		{"n denies", []string{"n"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"esc denies", []string{"esc"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"enter chooses the highlighted first option", []string{"enter"}, contract.ApprovalResponse{Choice: contract.AllowOnce}, "allowed once: bash"},
		{"tab then enter chooses allow always", []string{"tab", "enter"}, contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(rm -rf build)"}, "always allowed: bash"},
		{"deny with a note", []string{"tab", "tab", "enter", "u", "s", "e", " ", "c", "p", "enter"}, contract.ApprovalResponse{Choice: contract.Deny, Message: "use cp"}, "denied: bash (use cp)"},
		{"deny with an empty note", []string{"tab", "tab", "enter", "enter"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
		{"esc in the note denies without it", []string{"tab", "tab", "enter", "x", "esc"}, contract.ApprovalResponse{Choice: contract.Deny}, "denied: bash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, got := dialogModel(t, bashAsk)
			for _, k := range c.keys {
				m.Update(key(k))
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
	m.Update(key("a")) // not offered: nothing happens
	select {
	case r := <-got:
		t.Fatalf("answered %+v with a key that is not offered", r)
	default:
	}
	m.Update(key("y"))
	if r := <-got; r.Choice != contract.AllowOnce {
		t.Errorf("answered %+v", r)
	}
}

func TestTUIApprovalSwallowsTypingAndQueuesAskHeldBehindIt(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	m, got := dialogModel(t, bashAsk)
	m.Update(key("x"))
	m.Update(key("q"))
	if m.input.Value() != "" {
		t.Errorf("typing reached the input: %q", m.input.Value())
	}
	second := bashAsk
	second.ToolCallID, second.ToolName = "call_2", "write"
	var got2 contract.ApprovalResponse
	answered2 := false
	m.Update(teabridge.ApprovalRequestMsg{Request: second, Reply: func(r contract.ApprovalResponse) { got2, answered2 = r, true }})
	if view := plain(m.View().Content); !strings.Contains(view, "bash") || answered2 {
		t.Errorf("the first dialog must stay in front:\n%s", view)
	}
	m.Update(key("y"))
	<-got
	if view := plain(m.View().Content); len(m.dialogs) != 1 || !strings.Contains(view, "write") {
		t.Errorf("the second dialog did not come up:\n%s", view)
	}
	m.Update(key("n"))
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

func askingAgent(t *testing.T, col *msgCollector) *agent.Agent {
	t.Helper()
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("ls", `{"path":"."}`).Build(), larptest.Turn().Text("all done").Build())
	type params struct {
		Path string `json:"path"`
	}
	ls := tool.New(contract.ToolSpec{Name: "ls", Description: "List.", InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("listed " + p.Path), nil
		})
	reg, err := tool.NewRegistry(ls)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Extensions: []contract.Extension{tuiAskExt{}}})
	if err != nil {
		t.Fatal(err)
	}
	a.SetApprover(teabridge.NewApprover(col))
	t.Cleanup(a.Close)
	return a
}

type tuiAskExt struct{}

func (tuiAskExt) Name() string { return "gate" }
func (tuiAskExt) Setup(api contract.ExtensionAPI) error {
	api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return contract.BeforeDecision{Ask: &contract.ApprovalRequest{Title: "List a directory?", Tier: "low"}}, nil
	})
	return nil
}

func TestTUIAnswersAnAskFromARealRun(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	col := &msgCollector{ch: make(chan tea.Msg, 10)}
	a := askingAgent(t, col)
	m := newTUIModel(context.Background(), a, nil, nil, []string{"look"})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Init()
	pumpApproval(t, m, col, func(msg tea.Msg) {
		if _, ok := msg.(teabridge.ApprovalRequestMsg); ok {
			if view := plain(m.View().Content); !strings.Contains(view, "List a directory?") || !strings.Contains(view, "[low risk]") {
				t.Errorf("dialog missing:\n%s", view)
			}
			m.Update(key("y"))
		}
	})
	view := plain(m.View().Content)
	if !strings.Contains(view, "allowed once: ls") || !strings.Contains(view, "all done") {
		t.Errorf("view:\n%s", view)
	}
}

func TestTUIAbortWhileTheDialogIsOpen(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	col := &msgCollector{ch: make(chan tea.Msg, 10)}
	a := askingAgent(t, col)
	m := newTUIModel(context.Background(), a, nil, nil, []string{"look"})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Init()
	sawEnded := false
	pumpApproval(t, m, col, func(msg tea.Msg) {
		switch msg.(type) {
		case teabridge.ApprovalRequestMsg:
			a.Abort() // the run is aborted while the dialog is open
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

func TestHumanDuration(t *testing.T) {
	for ms, want := range map[int64]string{30000: "30s", 60000: "1m", 90000: "1m30s", 300000: "5m"} {
		if got := humanDuration(ms); got != want {
			t.Errorf("%d: %s, want %s", ms, got, want)
		}
	}
}
