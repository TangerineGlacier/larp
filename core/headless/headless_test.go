package headless

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRunTaskEndToEnd(t *testing.T) {
	dir := tempDir(t)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("todo: ship\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Use tabs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("read", `{"path":"notes.txt"}`).Usage(100, 10).Build(),
		larptest.Turn().ToolCall("edit", `{"path":"notes.txt","edits":[{"oldText":"todo","newText":"done"}]}`).Usage(150, 12).Build(),
		larptest.Turn().Text("Marked as done.").Usage(200, 5).Build(),
	)
	var live int
	res := RunTask(context.Background(), contract.TaskOptions{
		Prompt: "mark it done", CWD: dir, Provider: p,
		OnEvent: func(contract.Event) { live++ },
	})
	if res.EndReason != contract.EndCompleted || res.Error != "" {
		t.Fatalf("result %+v", res)
	}
	if res.FinalMessage == nil || res.FinalMessage.Content.Text() != "Marked as done." {
		t.Errorf("final %+v", res.FinalMessage)
	}
	if res.ToolCallCount != 2 || res.Usage.InputTokens != 450 || res.Usage.OutputTokens != 27 || res.DurationMs < 0 {
		t.Errorf("metrics: calls %d usage %+v", res.ToolCallCount, res.Usage)
	}
	if live != len(res.Events) || len(res.Events) == 0 {
		t.Errorf("OnEvent saw %d events, result has %d", live, len(res.Events))
	}
	if err := larptest.CheckEventOrder(res.Events); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "notes.txt")); string(b) != "done: ship\n" {
		t.Errorf("file = %q", b)
	}
	if len(res.Messages) != 6 || res.Messages[0].(*contract.UserMessage).Content.Text() != "mark it done" {
		t.Errorf("%d messages", len(res.Messages))
	}
	// The system prompt is built from the base instructions, tools, AGENTS.md and env,
	// and is identical in every request.
	sys := contract.InitialSystemMessage(p.Requests()[0].Messages)
	if sys == nil {
		t.Fatal("no leading system message")
	}
	var ids []string
	for _, sec := range sys.Sections {
		ids = append(ids, sec.Name)
	}
	if strings.Join(ids, ",") != "base,tools,agents:"+filepath.Join(dir, "AGENTS.md")+",env" ||
		!strings.Contains(sys.Sections[0].Text, "L.A.R.P.") || !strings.Contains(sys.Sections[2].Text, "Use tabs.") {
		t.Errorf("system %v", ids)
	}
	for _, req := range p.Requests()[1:] {
		if !reflect.DeepEqual(contract.InitialSystemMessage(req.Messages), sys) {
			t.Error("system prompt changed between requests")
		}
		for _, m := range req.Messages[1:] {
			if _, patched := m.(*contract.SystemMessage); patched {
				t.Error("a patch was appended although nothing changed")
			}
		}
	}
	if tools := p.Requests()[0].Tools(); len(tools) != 7 {
		t.Errorf("default tools: %d", len(tools))
	}
}

func TestRunTaskReadOnlyToolsAndSystemPrompt(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("write", `{"path":"x","content":"y"}`).Build(), larptest.Turn().Text("ok").Build())
	res := RunTask(context.Background(), contract.TaskOptions{
		Prompt: "go", CWD: tempDir(t), Provider: p,
		Tools: ReadOnlyTools(), SystemPrompt: "Custom base.", MaxTurns: 3,
	})
	req := p.Requests()[0]
	var names []string
	for _, ts := range req.Tools() {
		names = append(names, ts.Name)
	}
	if strings.Join(names, ",") != "read,grep,find,ls" || contract.InitialSystemMessage(req.Messages).Sections[0].Text != "Custom base." {
		t.Errorf("tools %v system %q", names, contract.InitialSystemMessage(req.Messages).Sections[0].Text)
	}
	if res.EndReason != contract.EndCompleted || !strings.Contains(res.Events[len(res.Events)-1].(*contract.AgentEnd).FinalMessage.Content.Text(), "ok") {
		t.Errorf("result %+v", res.EndReason)
	}
}

func TestRunTaskTimeout(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text(strings.Repeat("slow ", 100)).Chunk(1).Delay(20 * time.Millisecond).Build())
	start := time.Now()
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "go", CWD: tempDir(t), Provider: p, Timeout: 100 * time.Millisecond})
	if res.EndReason != contract.EndTimeout || time.Since(start) > 5*time.Second {
		t.Errorf("reason %s after %s", res.EndReason, time.Since(start))
	}
	// Cancelling the caller's context is an abort, not a timeout.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	p2 := larptest.NewMockProvider(larptest.Turn().Text(strings.Repeat("slow ", 100)).Chunk(1).Delay(20 * time.Millisecond).Build())
	if res := RunTask(ctx, contract.TaskOptions{Prompt: "go", CWD: tempDir(t), Provider: p2, Timeout: time.Minute}); res.EndReason != contract.EndAborted {
		t.Errorf("caller cancel: %s", res.EndReason)
	}
}

func TestRunTaskFailures(t *testing.T) {
	// The "persist" case creates its session before it fails; keep it out of the user's ~/.larp.
	home := tempDir(t)
	t.Setenv("LARP_HOME", home)
	dir := tempDir(t)
	ok := larptest.NewMockProvider()
	cases := map[string]contract.TaskOptions{
		"no provider":   {Prompt: "x", CWD: dir},
		"no cwd":        {Prompt: "x", Provider: ok},
		"no prompt":     {CWD: dir, Provider: ok},
		"missing cwd":   {Prompt: "x", CWD: filepath.Join(dir, "nope"), Provider: ok},
		"persist":       {Prompt: "x", CWD: dir, Provider: ok, Persist: true},
		"nil extension": {Prompt: "x", CWD: dir, Provider: ok, Extensions: []contract.Extension{nil}},
		"bad tools":     {Prompt: "x", CWD: dir, Provider: ok, Tools: []contract.Tool{nil}},
	}
	for name, opts := range cases {
		res := RunTask(context.Background(), opts)
		if res.EndReason != contract.EndError || res.Error == "" || res.Events == nil {
			t.Errorf("%s: %+v", name, res)
		}
	}
	p := larptest.NewMockProvider(larptest.Turn().Error(contract.ErrAuth, "bad key").Build())
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "x", CWD: dir, Provider: p})
	if res.EndReason != contract.EndError || !strings.Contains(res.Error, "bad key") {
		t.Errorf("provider error: %+v", res)
	}
}

type denyBash struct{}

func (denyBash) Name() string { return "deny-bash" }
func (denyBash) Setup(api contract.ExtensionAPI) error {
	api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return contract.BeforeDecision{Block: c.ToolName == "bash", Reason: "bash is disabled in this benchmark"}, nil
	})
	return nil
}

func TestRunTaskWithExtension(t *testing.T) {
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"echo hi"}`).Build(),
		larptest.Turn().Text("ok").Build(),
	)
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "go", CWD: tempDir(t), Provider: p, Extensions: []contract.Extension{denyBash{}}})
	if res.EndReason != contract.EndCompleted {
		t.Fatalf("%+v", res)
	}
	tr := res.Messages[2].(*contract.ToolResultMessage)
	if !tr.IsError || tr.Content.Text() != "bash is disabled in this benchmark" {
		t.Errorf("result %+v", tr)
	}
}

func TestConcurrentTasksDoNotInterfere(t *testing.T) {
	var wg sync.WaitGroup
	results := make([]contract.TaskResult, 6)
	dirs := make([]string, 6)
	for i := range 6 {
		dirs[i] = tempDir(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := larptest.NewMockProvider(
				larptest.Turn().ToolCall("write", fmt.Sprintf(`{"path":"out.txt","content":"task %d"}`, i)).Build(),
				larptest.Turn().Text(fmt.Sprintf("task %d done", i)).Build(),
			)
			results[i] = RunTask(context.Background(), contract.TaskOptions{Prompt: "go", CWD: dirs[i], Provider: p})
		}()
	}
	wg.Wait()
	for i, r := range results {
		b, _ := os.ReadFile(filepath.Join(dirs[i], "out.txt"))
		if r.EndReason != contract.EndCompleted || string(b) != fmt.Sprintf("task %d", i) || r.FinalMessage.Content.Text() != fmt.Sprintf("task %d done", i) {
			t.Errorf("task %d: %s %q", i, r.EndReason, b)
		}
	}
}

func TestImagesOnlyPrompt(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("a cat").Build())
	res := RunTask(context.Background(), contract.TaskOptions{
		CWD: tempDir(t), Provider: p,
		Images: []*contract.ImageBlock{{MimeType: "image/png", Data: "AA=="}},
	})
	if res.EndReason != contract.EndCompleted || len(contract.ConversationMessages(p.Requests()[0].Messages)[0].(*contract.UserMessage).Content) != 1 {
		t.Errorf("%+v", res)
	}
}

func TestRunTaskPersist(t *testing.T) {
	home := tempDir(t)
	t.Setenv("LARP_HOME", home)
	p := larptest.NewMockProvider(larptest.Turn().Text("saved").Build())
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "remember me", CWD: tempDir(t), Provider: p, Persist: true})
	if res.EndReason != contract.EndCompleted || res.SessionID == "" {
		t.Fatalf("%+v", res)
	}
	s, err := session.NewJSONL(home, session.Options{}).Open(context.Background(), res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	// The system message (prompt and tools) is persisted ahead of the conversation, and survives the file.
	if msgs, _, _ := s.BuildContext(); len(msgs) != 3 || msgs[0].Role() != contract.RoleSystem ||
		len(msgs[0].(*contract.SystemMessage).ToolsAdded) != 7 || msgs[2].(*contract.AssistantMessage).Content.Text() != "saved" {
		t.Errorf("persisted %d messages", len(msgs))
	}
}

// asksBash asks about every bash call, as a permission layer would.
type asksBash struct{}

func (asksBash) Name() string { return "asks-bash" }
func (asksBash) Setup(api contract.ExtensionAPI) error {
	api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
		if c.ToolName != "bash" {
			return contract.BeforeDecision{}, nil
		}
		return contract.BeforeDecision{Ask: &contract.ApprovalRequest{Title: "Run it?"}}, nil
	})
	return nil
}

// TaskOptions.Approver answers the questions the extensions ask; without one, a call that asks
// is refused.
func TestRunTaskApprover(t *testing.T) {
	run := func(ap contract.Approver) (contract.TaskResult, *contract.ToolResultMessage) {
		p := larptest.NewMockProvider(
			larptest.Turn().ToolCall("bash", `{"command":"echo hi"}`).Build(),
			larptest.Turn().Text("ok").Build(),
		)
		res := RunTask(context.Background(), contract.TaskOptions{Prompt: "go", CWD: tempDir(t), Provider: p, Extensions: []contract.Extension{asksBash{}}, Approver: ap})
		if res.EndReason != contract.EndCompleted {
			t.Fatalf("%+v", res)
		}
		return res, res.Messages[2].(*contract.ToolResultMessage)
	}
	var asked []string
	_, tr := run(contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		asked = append(asked, req.Title)
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	}))
	if tr.IsError || len(asked) != 1 || asked[0] != "Run it?" {
		t.Errorf("approved: %+v, asked %q", tr, asked)
	}
	_, tr = run(contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		return contract.ApprovalResponse{Choice: contract.Deny}, nil
	}))
	if !tr.IsError {
		t.Errorf("denied: %+v", tr)
	}
	if _, tr = run(nil); !tr.IsError || !strings.Contains(tr.Content.Text(), "no one can be asked") {
		t.Errorf("no approver: %+v", tr)
	}
}

// TaskOptions.Session is the session the run writes to, for a caller that keeps it.
func TestRunTaskUsesTheSessionItIsGiven(t *testing.T) {
	sess, err := session.NewMemory(session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: tempDir(t), ParentSession: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(larptest.Turn().Text("kept").Build())
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "remember me", CWD: tempDir(t), Provider: p, Session: sess, Persist: true})
	if res.EndReason != contract.EndCompleted || res.SessionID != sess.Header().ID {
		t.Fatalf("%+v", res)
	}
	msgs, _, _ := sess.BuildContext()
	if len(msgs) != 3 || msgs[2].(*contract.AssistantMessage).Content.Text() != "kept" {
		t.Errorf("the given session holds %d messages", len(msgs))
	}
}
