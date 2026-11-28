package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/subagent"
)

func statusUpdate(t *testing.T, s subagent.Status) contract.ToolUpdate {
	t.Helper()
	data, err := json.Marshal(subagent.StatusUpdate{Child: s})
	if err != nil {
		t.Fatal(err)
	}
	return contract.ToolUpdate{Kind: contract.UpdateDetails, Details: data}
}

func TestRunningChildrenShowLive(t *testing.T) {
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m.apply(&contract.ToolExecutionStart{ToolCallID: "c1", ToolName: "subagent", Args: []byte(`{"tasks":[]}`)})
	for _, s := range []subagent.Status{
		{Index: 0, Tag: "scout #1", Task: "find the parser", State: "running"},
		{Index: 1, Tag: "scout #2", Task: "find the tests", State: "running"},
		{Index: 0, Tag: "scout #1", Task: "find the parser", State: "running", Turns: 2, Tokens: 12_300, LastTool: "grep"},
		{Index: 1, Tag: "scout #2", Task: "find the tests", State: "failed", Turns: 1, Tokens: 900},
	} {
		m.apply(&contract.ToolExecutionUpdate{ToolCallID: "c1", ToolName: "subagent", Update: statusUpdate(t, s)})
	}
	m.refresh()
	view := plain(m.transcript(110))
	for _, want := range []string{"◌ scout #1 find the parser · running · 2 turns · 12.3k tokens · grep", "✗ scout #2 find the tests · failed · 1 turn · 900 tokens"} {
		if !strings.Contains(view, want) {
			t.Errorf("transcript lacks %q:\n%s", want, view)
		}
	}
	if strings.Index(view, "scout #1") > strings.Index(view, "scout #2") {
		t.Error("children out of order")
	}
	m.apply(&contract.ToolExecutionEnd{ToolCallID: "c1", ToolName: "subagent", Result: contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: "one report"}}}})
	if len(m.children) != 0 || !strings.Contains(plain(m.transcript(110)), "one report") {
		t.Error("the finished call kept its children")
	}
}

func TestChildrenOpenReadOnly(t *testing.T) {
	defer verifyNoLeaks(t)
	ctx := context.Background()
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	parent := rt.Session().Header().ID
	// A child session with an exchange in it…
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	child := rt.Session().Header().ID
	for _, msg := range []contract.Message{
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "find the parser"}}},
		&contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: "It is in parse.go."}}},
	} {
		if _, err := rt.Session().Append(ctx, &contract.MessageEntry{Message: msg}); err != nil {
			t.Fatal(err)
		}
	}
	// …recorded in the parent's session, as the subagent tool does.
	if err := rt.ResumeSession(ctx, parent); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(subagent.Child{Agent: "scout", Task: "find the parser", Session: child, EndReason: "completed", ToolCalls: 3, DurationMs: 4200})
	if _, err := rt.Session().Append(ctx, &contract.CustomEntry{CustomType: subagent.EntryType, Data: data}); err != nil {
		t.Fatal(err)
	}

	m := newTUIModel(ctx, rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	submit(m, "/children")
	if m.picker == nil || m.picker.kind != pickChild || len(m.picker.all) != 1 || !strings.Contains(m.picker.all[0].detail, "3 tool calls · 4.2s") {
		t.Fatalf("/children: %+v", m.picker)
	}
	m.Update(press("enter"))
	view := plain(m.View().Content)
	if m.viewing == nil || !strings.Contains(view, "It is in parse.go.") || !strings.Contains(view, "◆ Subagent scout: find the parser") || strings.Contains(view, "Ask anything") {
		t.Fatalf("viewer:\n%s", view)
	}
	m.Update(press("x")) // typing goes nowhere
	m.Update(press("esc"))
	if m.viewing != nil || strings.Contains(plain(m.transcript(110)), "It is in parse.go.") || m.editor.value() != "" {
		t.Errorf("after esc: viewing %v\n%s", m.viewing != nil, plain(m.transcript(110)))
	}
	if rt.Session().Header().ID != parent {
		t.Error("viewing a child switched the session")
	}
}

func TestJobsListShowAndKill(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bg_start", `{"command":"echo hello from the job","name":"greet"}`).
			ToolCall("bg_start", `{"command":"sleep 30","name":"nap"}`).Build(),
		larptest.Turn().Text("started").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	submit(m, "go")
	drainRun(t, m)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if js := rt.Jobs(); len(js) == 2 && js[0].State == "exited" {
			break
		}
	}
	submit(m, "/jobs")
	if m.picker == nil || m.picker.kind != pickJob || len(m.picker.all) != 2 {
		t.Fatalf("/jobs: %+v", m.picker)
	}
	// The latest first: nap (running), then greet (done). Enter on greet shows its output.
	if !strings.Contains(m.picker.all[0].label, "nap") || !strings.Contains(m.picker.all[1].detail, "exited with code 0") {
		t.Fatalf("jobs %+v", m.picker.all)
	}
	m.Update(press("down"))
	m.Update(press("enter"))
	if m.viewing == nil || !strings.Contains(plain(m.View().Content), "hello from the job") {
		t.Fatalf("job output:\n%s", plain(m.View().Content))
	}
	m.Update(press("esc"))
	// ctrl+x on nap asks; "n" keeps it; then "y" kills it.
	submit(m, "/jobs")
	m.Update(press("ctrl+x"))
	if m.confirm == nil || !strings.Contains(plain(m.View().Content), "Kill background job #2?") {
		t.Fatalf("no question:\n%s", plain(m.View().Content))
	}
	m.Update(press("n"))
	if rt.Jobs()[1].State != "running" || m.status != "cancelled" {
		t.Fatalf("n killed it: %s", rt.Jobs()[1].State)
	}
	submit(m, "/jobs")
	m.Update(press("ctrl+x"))
	m.Update(press("y"))
	if st := rt.Jobs()[1].State; st != "killed" || !strings.Contains(plain(m.transcript(110)), "Killed background job #2.") {
		t.Errorf("after y: %s", st)
	}
}
