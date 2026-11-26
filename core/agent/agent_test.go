package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// ---- helpers ----

type echoParams struct {
	Text string `json:"text"`
}

var echoSpec = contract.ToolSpec{Name: "echo", Description: "Echo text back.", InputSchema: json.RawMessage(
	`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`)}

func echoTool() contract.Tool {
	return tool.New(echoSpec, func(_ context.Context, p echoParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: "echoing"})
		return tool.WithDetails(tool.Text("echo: "+p.Text), map[string]int{"len": len(p.Text)}), nil
	})
}

// funcTool is a tool whose behaviour is a plain function (for failure cases).
type funcTool struct {
	name string
	fn   func(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error)
}

func (f funcTool) Spec() contract.ToolSpec {
	return contract.ToolSpec{Name: f.name, Description: f.name, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (funcTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return tool.Exclusive()
}

func (f funcTool) Execute(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
	return f.fn(ctx, args, tc)
}

func counterIDs() func(string) string {
	var mu sync.Mutex
	n := map[string]int{}
	return func(prefix string) string {
		mu.Lock()
		defer mu.Unlock()
		n[prefix]++
		return fmt.Sprintf("%s_%d", prefix, n[prefix])
	}
}

func newAgent(t *testing.T, p contract.Provider, tools ...contract.Tool) *Agent {
	t.Helper()
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.UnixMilli(1792000000000)
	var cmu sync.Mutex
	a, err := New(Options{Provider: p, Tools: reg, NewID: counterIDs(), Clock: func() time.Time {
		cmu.Lock()
		defer cmu.Unlock()
		clock = clock.Add(time.Millisecond)
		return clock
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// run prompts and returns the run's events and result, checking the ordering rules.
func run(t *testing.T, a *Agent, prompt string) ([]contract.Event, RunResult) {
	t.Helper()
	r, err := a.PromptText(context.Background(), prompt)
	if err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(r.Events())
	res := r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatalf("event order:\n%v", err)
	}
	return events, res
}

func types(events []contract.Event) string {
	ts := make([]string, len(events))
	for i, e := range events {
		ts[i] = string(e.Type())
	}
	return strings.Join(ts, " ")
}

func ofType[T contract.Event](events []contract.Event) []T {
	var out []T
	for _, e := range events {
		if x, ok := e.(T); ok {
			out = append(out, x)
		}
	}
	return out
}

// ---- tests ----

func TestNewRequiresProvider(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Error("New accepted no provider")
	}
}

func TestTextOnlyRunGolden(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(5).Text("Hello there").Usage(10, 3).Build())
	a := newAgent(t, m)
	events, res := run(t, a, "hi")
	want := "agent_start turn_start message_start message_end message_start text_delta text_delta text_delta message_end usage turn_end agent_end"
	if got := types(events); got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	if res.Reason != contract.EndCompleted || res.Turns != 1 || res.FinalMessage.Content.Text() != "Hello there" || res.Err != nil {
		t.Errorf("result = %+v", res)
	}
	if res.Usage.InputTokens != 10 || res.Usage.OutputTokens != 3 {
		t.Errorf("usage = %+v", res.Usage)
	}
	msgs := a.Messages()
	if len(msgs) != 2 || msgs[0].Role() != contract.RoleUser || msgs[1].Role() != contract.RoleAssistant {
		t.Fatalf("messages = %v", msgs)
	}
	if u := msgs[0].(*contract.UserMessage); u.Origin != contract.OriginPrompt || u.Content.Text() != "hi" {
		t.Errorf("user message = %+v", u)
	}
	start := events[0].(*contract.AgentStart)
	if start.ContractVersion != contract.ContractVersion || start.Model.ID != "mock-1" {
		t.Errorf("agent_start = %+v", start)
	}
}

func TestToolTurnGolden(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().Chunk(100).Text("Echoing.").ToolCall("echo", `{"text":"x"}`).Usage(20, 5).Build(),
		larptest.Turn().Chunk(100).Text("Done.").Usage(30, 2).Build(),
	)
	a := newAgent(t, m, echoTool())
	events, res := run(t, a, "echo x")
	want := "agent_start " +
		"turn_start message_start message_end message_start text_delta tool_call_start tool_call_args_delta tool_call_end message_end usage " +
		"tool_execution_start tool_execution_update tool_execution_end message_start message_end turn_end " +
		"turn_start message_start text_delta message_end usage turn_end agent_end"
	if got := types(events); got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	if res.Reason != contract.EndCompleted || res.Turns != 2 {
		t.Errorf("result %+v", res)
	}
	end := ofType[*contract.ToolExecutionEnd](events)[0]
	if end.Result.IsError || end.Result.Content.Text() != "echo: x" || string(end.Result.Details) != `{"len":1}` {
		t.Errorf("tool end = %+v", end)
	}
	if res.Usage.InputTokens != 50 || res.Usage.OutputTokens != 7 {
		t.Errorf("cumulative usage = %+v", res.Usage)
	}
	usage := ofType[*contract.UsageReport](events)
	if usage[1].Cumulative.InputTokens != 50 || usage[1].Usage.InputTokens != 30 || usage[1].Turn != 2 {
		t.Errorf("usage events = %+v", usage[1])
	}
	// The second request contains the tool result.
	req := m.Requests()[1]
	last := req.Messages[len(req.Messages)-1].(*contract.ToolResultMessage)
	if last.ToolCallID != "call_1_1" || last.Content.Text() != "echo: x" {
		t.Errorf("tool result sent = %+v", last)
	}
	if tools := req.Tools(); len(tools) != 1 || tools[0].Name != "echo" {
		t.Errorf("tools sent = %+v", tools)
	}
	if a.State().Usage.InputTokens != 50 {
		t.Errorf("state usage = %+v", a.State().Usage)
	}
}

func TestToolFailuresBecomeErrorResults(t *testing.T) {
	failing := []contract.Tool{
		echoTool(),
		funcTool{"boom", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
			return contract.ToolResult{Details: json.RawMessage(`{"code":7}`)}, errors.New("disk on fire")
		}},
		funcTool{"crash", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
			panic("nil map write")
		}},
		funcTool{"soft", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Fail("file not found"), nil
		}},
		funcTool{"weird", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
			return contract.ToolResult{Content: contract.Blocks{&contract.ThinkingBlock{Thinking: "?"}}}, nil
		}},
		funcTool{"baddetails", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
			return contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: "ok"}}, Details: json.RawMessage(`{oops`)}, nil
		}},
	}
	m := larptest.NewMockProvider(
		larptest.Turn().
			ToolCall("nope", `{}`).
			ToolCall("echo", `{"text":5}`).
			ToolCall("echo", `{"text":`).
			ToolCall("boom", `{}`).
			ToolCall("crash", `{}`).
			ToolCall("soft", `{}`).
			ToolCall("weird", `{}`).
			ToolCall("baddetails", `{}`).Build(),
		larptest.Turn().Text("I see the errors.").Build(),
	)
	a := newAgent(t, m, failing...)
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted || res.Turns != 2 {
		t.Fatalf("run did not continue after tool failures: %+v", res)
	}
	ends := ofType[*contract.ToolExecutionEnd](events)
	want := []struct {
		isErr bool
		text  string
	}{
		{true, `Unknown tool "nope". Available tools: echo, boom, crash, soft, weird, baddetails.`},
		{true, `params.text: got number, want string`},
		{true, `was not executed: invalid JSON in tool arguments`},
		{true, "Error: disk on fire"},
		{true, `Tool "crash" crashed: nil map write`},
		{true, "file not found"},
		{true, "returned unsupported content"},
		{false, "ok"},
	}
	if len(ends) != len(want) {
		t.Fatalf("%d tool ends", len(ends))
	}
	for i, w := range want {
		got := ends[i].Result
		if got.IsError != w.isErr || !strings.Contains(got.Content.Text(), w.text) {
			t.Errorf("call %d: isError=%v content %q, want %v %q", i, got.IsError, got.Content.Text(), w.isErr, w.text)
		}
	}
	if string(ends[3].Result.Details) != `{"code":7}` {
		t.Errorf("error result lost details: %s", ends[3].Result.Details)
	}
	crash := ends[4].Result
	if strings.Contains(crash.Content.Text(), "goroutine") || !strings.Contains(string(crash.Details), "goroutine") {
		t.Error("panic stack must be in details, not in model content")
	}
	if ends[7].Result.Details != nil {
		t.Error("invalid details were kept")
	}
	for i, e := range ends[:3] {
		if e.DurationMs != 0 {
			t.Errorf("call %d never ran but has duration %d", i, e.DurationMs)
		}
	}
	// The model received all eight error/ok results in call order.
	req := m.Requests()[1]
	var ids []string
	for _, msg := range req.Messages {
		if tr, ok := msg.(*contract.ToolResultMessage); ok {
			ids = append(ids, tr.ToolCallID)
		}
	}
	if len(ids) != 8 || ids[0] != "call_1_1" || ids[7] != "call_1_8" {
		t.Errorf("results sent: %v", ids)
	}
}

func TestMaxTurnsAnswersLastCalls(t *testing.T) {
	m := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript {
		return larptest.Turn().ToolCall("echo", `{"text":"again"}`).Build()
	})
	reg, _ := tool.NewRegistry(echoTool())
	a, err := New(Options{Provider: m, Tools: reg, MaxTurns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, res := run(t, a, "loop forever")
	if res.Reason != contract.EndMaxTurns || res.Turns != 2 || m.Calls() != 2 {
		t.Errorf("result %+v calls %d", res, m.Calls())
	}
	if n := len(ofType[*contract.ToolExecutionEnd](events)); n != 2 {
		t.Errorf("%d tool executions, want 2", n)
	}
	last := a.Messages()[len(a.Messages())-1]
	if last.Role() != contract.RoleToolResult {
		t.Errorf("last message is %s; the final turn's call must be answered", last.Role())
	}
	if a.opts.MaxTurns != 2 {
		t.Error("MaxTurns not kept")
	}
}

func TestDefaultMaxTurns(t *testing.T) {
	a, _ := New(Options{Provider: larptest.NewMockProvider()})
	defer a.Close()
	if a.opts.MaxTurns != DefaultMaxTurns {
		t.Errorf("MaxTurns = %d", a.opts.MaxTurns)
	}
}

func TestProviderErrorEndsRun(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Retry(1, 10, contract.ErrOverloaded).Error(contract.ErrOverloaded, "still busy").Build())
	a := newAgent(t, m)
	events, res := run(t, a, "hi")
	if res.Reason != contract.EndError || res.Err == nil || !strings.Contains(res.Err.Error(), "still busy") {
		t.Fatalf("result %+v", res)
	}
	errs := ofType[*contract.ErrorEvent](events)
	if len(errs) != 1 || !errs[0].Fatal || errs[0].Source != contract.SourceProvider || errs[0].Code != "overloaded" {
		t.Errorf("error events = %+v", errs)
	}
	if res.FinalMessage.StopReason != contract.StopError || res.FinalMessage.ErrorMessage == "" {
		t.Errorf("final = %+v", res.FinalMessage)
	}
	if len(ofType[*contract.ProviderRetry](events)) != 1 {
		t.Error("retry not surfaced")
	}
}

func TestProviderPanicAndNilChannel(t *testing.T) {
	for name, ts := range map[string]larptest.TurnScript{
		"panic": {Panic: true}, "nil channel": {NilChannel: true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t, larptest.NewMockProvider(ts))
			_, res := run(t, a, "hi")
			if res.Reason != contract.EndError || !strings.Contains(res.Err.Error(), "protocol violation") {
				t.Errorf("result %+v", res)
			}
		})
	}
}

func TestMaxTokensTruncatedToolCall(t *testing.T) {
	ts := larptest.TurnScript{Events: []contract.ProviderEvent{
		&contract.StreamStart{},
		&contract.StreamToolCallStart{Index: 0, ID: "c1", Name: "echo"},
		&contract.StreamToolCallArgsDelta{Index: 0, Delta: `{"text":"unfini`},
		&contract.StreamDone{StopReason: contract.StopMaxTokens},
	}}
	m := larptest.NewMockProvider(ts, larptest.Turn().Text("retrying later").Build())
	a := newAgent(t, m, echoTool())
	events, res := run(t, a, "go")
	end := ofType[*contract.ToolExecutionEnd](events)[0]
	if !end.Result.IsError || !strings.Contains(end.Result.Content.Text(), "output token limit") {
		t.Errorf("truncated call result = %+v", end.Result)
	}
	if res.Reason != contract.EndCompleted || res.Turns != 2 {
		t.Errorf("result %+v", res)
	}
}

func TestPromptValidationAndBusy(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("slow").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 1)
	a := newAgent(t, m)
	if _, err := a.Prompt(context.Background(), nil); err == nil {
		t.Error("empty prompt accepted")
	}
	if _, err := a.Prompt(context.Background(), contract.Blocks{&contract.ToolCallBlock{ID: "x", Name: "y"}}); err == nil {
		t.Error("tool call block accepted in a prompt")
	}
	r, err := a.PromptText(context.Background(), "one")
	if err != nil {
		t.Fatal(err)
	}
	<-p.Reached()
	if _, err := a.PromptText(context.Background(), "two"); !errors.Is(err, ErrBusy) {
		t.Errorf("second prompt err = %v", err)
	}
	if err := a.SetProvider(m); !errors.Is(err, ErrBusy) {
		t.Errorf("SetProvider during run err = %v", err)
	}
	st := a.State()
	if !st.Running || st.RunID != r.ID || a.Running() != r {
		t.Errorf("state = %+v", st)
	}
	p.Resume()
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Errorf("result %+v", res)
	}
	<-r.Done()
	if a.State().Running || a.Running() != nil {
		t.Error("still running after Wait")
	}
}

func TestAbortBasic(t *testing.T) {
	larptest.CheckNoLeaks(t)
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build(), larptest.Turn().Text("again").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 3)
	a := newAgent(t, m)
	if a.Abort() {
		t.Error("Abort while idle reported a run")
	}
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	if !a.Abort() {
		t.Error("Abort found no run")
	}
	events := slices.Collect(r.Events())
	res := r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if res.Reason != contract.EndAborted || res.FinalMessage.StopReason != contract.StopAborted || res.FinalMessage.Content.Text() != "ab" {
		t.Errorf("result %+v final %+v", res, res.FinalMessage)
	}
	// The agent is reusable.
	if _, res2 := run(t, a, "again"); res2.Reason != contract.EndCompleted {
		t.Errorf("second run %+v", res2)
	}
}

func TestCallerContextCancelsRun(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	ctx, cancel := context.WithCancel(context.Background())
	r, _ := a.PromptText(ctx, "go")
	<-p.Reached()
	cancel()
	if res := r.Wait(); res.Reason != contract.EndAborted {
		t.Errorf("result %+v", res)
	}
}

func TestAbortedTurnAnswersFinishedCalls(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Text("then more").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 1)
	a := newAgent(t, m, echoTool())
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	a.Abort()
	events := slices.Collect(r.Events())
	r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	ends := ofType[*contract.ToolExecutionEnd](events)
	if len(ends) != 1 || !ends[0].Result.IsError || !strings.Contains(ends[0].Result.Content.Text(), "Aborted") {
		t.Errorf("ends = %+v", ends)
	}
}

func TestPromptAfterAbortBeforeProvider(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("x").Build())
	a := newAgent(t, m)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := a.PromptText(ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(r.Events())
	if res := r.Wait(); res.Reason != contract.EndAborted || m.Calls() != 0 {
		t.Errorf("result %+v calls %d", res, m.Calls())
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Error(err)
	}
}

func TestTransformContext(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("x").Build(), larptest.Turn().Text("y").Build(),
		larptest.Turn().Text("z").Build(), larptest.Turn().Text("w").Build())
	var calls int
	var mode string
	reg, _ := tool.NewRegistry(echoTool())
	a, _ := New(Options{
		Provider: m, Tools: reg,
		System: []contract.Section{{Name: "base", Text: "be brief", Cache: &contract.CacheHint{TTL: "1h"}}},
		TransformContext: func(_ context.Context, req *contract.Request, info contract.TurnInfo) (*contract.Request, error) {
			calls++
			switch mode {
			case "error":
				return nil, errors.New("cache backend down")
			case "panic":
				panic("hook bug")
			case "nil":
				return nil, nil
			}
			if info.Turn != 1 || info.Model.ID != "mock-1" || info.RunID == "" {
				t.Errorf("info = %+v", info)
			}
			sm := contract.InitialSystemMessage(req.Messages)
			sm.Sections[0].Cache.Breakpoint = true
			sm.ToolsAdded[0].Cache = &contract.CacheHint{Breakpoint: true}
			last := req.Messages[len(req.Messages)-1].(*contract.UserMessage)
			last.Content[0].(*contract.TextBlock).Text = "rewritten"
			return req, nil
		},
	})
	defer a.Close()
	_, res := run(t, a, "original")
	if res.Reason != contract.EndCompleted || calls != 1 {
		t.Fatalf("res %+v calls %d", res, calls)
	}
	sent := m.Requests()[0]
	ssm := contract.InitialSystemMessage(sent.Messages)
	if !ssm.Sections[0].Cache.Breakpoint || ssm.Sections[0].Cache.TTL != "1h" || !ssm.ToolsAdded[0].Cache.Breakpoint {
		t.Errorf("hints not sent: %+v %+v", ssm.Sections[0].Cache, ssm.ToolsAdded[0].Cache)
	}
	if sent.Messages[1].(*contract.UserMessage).Content.Text() != "rewritten" {
		t.Error("transformed message not sent")
	}
	if a.Messages()[0].(*contract.UserMessage).Content.Text() != "original" || a.opts.System[0].Cache.Breakpoint {
		t.Error("TransformContext changed agent state")
	}
	for _, m2 := range []string{"error", "panic", "nil"} {
		mode = m2
		events, res := run(t, a, "again")
		errs := ofType[*contract.ErrorEvent](events)
		if res.Reason != contract.EndCompleted || len(errs) != 1 || errs[0].Source != contract.SourceHook || errs[0].Fatal {
			t.Errorf("%s: result %+v errors %+v", m2, res, errs)
		}
	}
	if last := m.Requests()[3]; last.Messages[len(last.Messages)-1].(*contract.UserMessage).Content.Text() != "again" {
		t.Error("failed hook must send the untransformed request")
	}
}

func TestCacheHintsPassThroughUntouched(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("x").Build())
	hint := &contract.CacheHint{Breakpoint: true, TTL: "5m", Meta: json.RawMessage(`{"slot":1}`)}
	seed := &contract.UserMessage{ID: "old", Timestamp: 1, Content: contract.Blocks{&contract.TextBlock{Text: "earlier", Cache: hint}}, Cache: hint}
	reg, _ := tool.NewRegistry()
	a, _ := New(Options{
		Provider: m, Tools: reg, Messages: contract.Messages{seed},
		System: []contract.Section{{Name: "base", Text: "s", Cache: hint}}, MaxOutputTokens: 123, Thinking: contract.ThinkingHigh,
	})
	defer a.Close()
	run(t, a, "now")
	req := m.Requests()[0]
	got := req.Messages[1].(*contract.UserMessage) // [0] is the system message
	if string(got.Cache.Meta) != `{"slot":1}` || got.Content[0].(*contract.TextBlock).Cache.TTL != "5m" ||
		contract.InitialSystemMessage(req.Messages).Sections[0].Cache.TTL != "5m" {
		t.Errorf("hints changed: %+v", got)
	}
	if req.MaxOutputTokens != 123 || req.Thinking != contract.ThinkingHigh || !strings.Contains(string(req.Metadata), `"runId"`) {
		t.Errorf("request settings = %d %s %s", req.MaxOutputTokens, req.Thinking, req.Metadata)
	}
}

func TestSetProviderBetweenRuns(t *testing.T) {
	a := newAgent(t, larptest.NewMockProvider(larptest.Turn().Text("one").Build()))
	run(t, a, "first")
	other := larptest.NewMockProvider(larptest.Turn().Text("two").Build()).WithInfo(contract.ModelInfo{ID: "other", Provider: "mock2"})
	if err := a.SetProvider(other); err != nil {
		t.Fatal(err)
	}
	if err := a.SetProvider(nil); err == nil {
		t.Error("nil provider accepted")
	}
	events, res := run(t, a, "second")
	if res.FinalMessage.Model != "other" || res.FinalMessage.Provider != "mock2" || events[0].(*contract.AgentStart).Model.ID != "other" {
		t.Errorf("model not switched: %+v", res.FinalMessage)
	}
	if a.State().Model.ID != "other" {
		t.Error("state model")
	}
}

func TestContinue(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("first").Build(), larptest.Turn().Text("continued").Build())
	a := newAgent(t, m)
	run(t, a, "go")
	r, err := a.Continue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(r.Events())
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.FinalMessage.Content.Text() != "continued" || len(a.Messages()) != 3 {
		t.Errorf("continue: %+v (%d messages)", res, len(a.Messages()))
	}
}

func TestCloseAbortsAndRejects(t *testing.T) {
	larptest.CheckNoLeaks(t)
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abc").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a, _ := New(Options{Provider: m})
	ch := a.Chan(context.Background())
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	a.Close()
	if res := r.Wait(); res.Reason != contract.EndAborted {
		t.Errorf("result %+v", res)
	}
	var last contract.Event
	for e := range ch { // closed by Close
		last = e
	}
	if last == nil || last.Type() != contract.EventAgentEnd {
		t.Errorf("last event = %v", last)
	}
	if _, err := a.PromptText(context.Background(), "x"); !errors.Is(err, ErrClosed) {
		t.Errorf("prompt after close err = %v", err)
	}
	a.Close() // idempotent
}

func TestStateShowsPendingToolCalls(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	blocker := funcTool{"block", func(_ context.Context, _ json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
		close(entered)
		<-release
		return tool.Text("done"), nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("block", `{}`).Build(), larptest.Turn().Text("ok").Build())
	a := newAgent(t, m, blocker)
	r, _ := a.PromptText(context.Background(), "go")
	<-entered
	if st := a.State(); len(st.PendingToolCalls) != 1 || st.PendingToolCalls[0] != "call_1_1" {
		t.Errorf("pending = %v", st.PendingToolCalls)
	}
	close(release)
	r.Wait()
	if st := a.State(); len(st.PendingToolCalls) != 0 || st.MessageCount != 4 {
		t.Errorf("after run: %+v", st)
	}
}

func TestUpdatesAfterReturnAreDropped(t *testing.T) {
	var saved func(contract.ToolUpdate)
	leaky := funcTool{"leaky", func(_ context.Context, _ json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
		saved = tc.Update
		tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: "during"})
		return tool.Text("ok"), nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("leaky", `{}`).Build(), larptest.Turn().Text("fine").Build())
	a := newAgent(t, m, leaky)
	var updates int
	a.Subscribe(func(e contract.Event) {
		if _, ok := e.(*contract.ToolExecutionUpdate); ok {
			updates++
		}
	})
	run(t, a, "go")
	saved(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: "after"})
	if updates != 1 {
		t.Errorf("%d updates, want 1 (late update must be dropped)", updates)
	}
}

func TestMessagesIsDeepCopy(t *testing.T) {
	a := newAgent(t, larptest.NewMockProvider(larptest.Turn().Text("x").Build()))
	if len(a.Messages()) != 0 {
		t.Error("new agent has messages")
	}
	run(t, a, "hi")
	ms := a.Messages()
	ms[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Text = "mutated"
	if a.Messages()[0].(*contract.UserMessage).Content.Text() != "hi" {
		t.Error("Messages returned shared data")
	}
}

func TestRandomIDs(t *testing.T) {
	a, b := randomID("run"), randomID("run")
	if a == b || !strings.HasPrefix(a, "run_") || len(a) != len("run_")+16 {
		t.Errorf("ids %q %q", a, b)
	}
}

func TestAgentEventsIteratorAndEdgeResults(t *testing.T) {
	empty := funcTool{"empty", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
		return contract.ToolResult{}, nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("empty", `{}`).Build(), larptest.Turn().Text("ok").Build())
	a := newAgent(t, m, empty)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	all := a.Events(ctx)
	_, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted {
		t.Fatal(res)
	}
	var seen []contract.Event
	for e := range all {
		seen = append(seen, e)
		if e.Type() == contract.EventAgentEnd {
			break
		}
	}
	if err := larptest.CheckEventOrder(seen); err != nil {
		t.Error(err)
	}
	tr := ofType[*contract.MessageEnd](seen)[2].Message.(*contract.ToolResultMessage)
	if tr.Content == nil || len(tr.Content) != 0 || tr.IsError {
		t.Errorf("nil content result = %+v", tr)
	}

	bare := newAgent(t, larptest.NewMockProvider(larptest.Turn().ToolCall("ghost", `{}`).Build(), larptest.Turn().Text("ok").Build()))
	events, _ := run(t, bare, "go")
	if got := ofType[*contract.ToolExecutionEnd](events)[0].Result.Content.Text(); !strings.Contains(got, "Available tools: (none)") {
		t.Errorf("unknown tool text = %q", got)
	}
}

// TestSetMaxTurns: a changed limit applies to the next run; 0 restores Options.MaxTurns.
func TestSetMaxTurns(t *testing.T) {
	m := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript {
		return larptest.Turn().ToolCall("echo", `{"text":"again"}`).Build()
	})
	reg, _ := tool.NewRegistry(echoTool())
	a, err := New(Options{Provider: m, Tools: reg, MaxTurns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.SetMaxTurns(3)
	if _, res := run(t, a, "loop"); res.Reason != contract.EndMaxTurns || res.Turns != 3 || a.MaxTurns() != 3 {
		t.Errorf("result %+v, limit %d", res, a.MaxTurns())
	}
	a.SetMaxTurns(0)
	if _, res := run(t, a, "loop"); res.Turns != 2 {
		t.Errorf("restored: %d turns", res.Turns)
	}
}
