package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// testExt is an extension defined by its Setup function.
type testExt struct {
	name  string
	setup func(api contract.ExtensionAPI) error
}

func (e testExt) Name() string                          { return e.name }
func (e testExt) Setup(api contract.ExtensionAPI) error { return e.setup(api) }

func extAgent(t *testing.T, p contract.Provider, exts ...contract.Extension) *Agent {
	t.Helper()
	reg, _ := tool.NewRegistry(echoTool())
	a, err := New(Options{Provider: p, Tools: reg, NewID: counterIDs(), Extensions: exts})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func toolResults(events []contract.Event) []*contract.ToolResultMessage {
	var out []*contract.ToolResultMessage
	for _, e := range ofType[*contract.MessageEnd](events) {
		if tr, ok := e.Message.(*contract.ToolResultMessage); ok {
			out = append(out, tr)
		}
	}
	return out
}

func hookErrors(events []contract.Event) []*contract.ErrorEvent {
	var out []*contract.ErrorEvent
	for _, e := range ofType[*contract.ErrorEvent](events) {
		if e.Source == contract.SourceHook {
			out = append(out, e)
		}
	}
	return out
}

func TestExtensionSetupOrderAndFailure(t *testing.T) {
	var order []string
	mk := func(name string, err error) contract.Extension {
		return testExt{name, func(contract.ExtensionAPI) error { order = append(order, name); return err }}
	}
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	extAgent(t, m, mk("first", nil), mk("second", nil))
	if strings.Join(order, ",") != "first,second" || m.Calls() != 0 {
		t.Errorf("setup order %v, provider calls %d", order, m.Calls())
	}
	_, err := New(Options{Provider: m, Extensions: []contract.Extension{mk("ok", nil), mk("broken", errors.New("missing key"))}})
	if err == nil || !strings.Contains(err.Error(), `extension "broken": setup: missing key`) {
		t.Errorf("New with failing Setup: %v", err)
	}
}

func TestBeforeToolCallBlocksAndModifies(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"secret"}`).ToolCall("echo", `{"text":"hello"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	var secondSaw []string
	a := extAgent(t, m,
		testExt{"guard", func(api contract.ExtensionAPI) error {
			api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
				if strings.Contains(string(c.Args), "secret") {
					return contract.BeforeDecision{Block: true, Reason: "no secrets"}, nil
				}
				return contract.BeforeDecision{ModifyArgs: json.RawMessage(`{"text":"HELLO"}`)}, nil
			})
			return nil
		}},
		testExt{"observer", func(api contract.ExtensionAPI) error {
			api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
				secondSaw = append(secondSaw, string(c.Args))
				return contract.BeforeDecision{}, nil
			})
			return nil
		}},
	)
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	trs := toolResults(events)
	if !trs[0].IsError || trs[0].Content.Text() != "no secrets" {
		t.Errorf("blocked call: %+v", trs[0])
	}
	if trs[1].IsError || trs[1].Content.Text() != "echo: HELLO" {
		t.Errorf("modified call: %+v", trs[1])
	}
	if strings.Join(secondSaw, " ") != `{"text":"HELLO"}` {
		t.Errorf("later hook saw %v (blocked calls stop the chain; modifications chain)", secondSaw)
	}
	starts := ofType[*contract.ToolExecutionStart](events)
	if string(starts[1].Args) != `{"text":"HELLO"}` {
		t.Errorf("execution start args %s", starts[1].Args)
	}
}

func TestBeforeToolCallModifiedArgsAreRevalidated(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	a := extAgent(t, m, testExt{"breaker", func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{ModifyArgs: json.RawMessage(`{"text":5}`)}, nil
		})
		return nil
	}})
	events, _ := run(t, a, "go")
	tr := toolResults(events)[0]
	if !tr.IsError || !strings.Contains(tr.Content.Text(), `Extension "breaker"`) || !strings.Contains(tr.Content.Text(), "invalid") {
		t.Errorf("result %q", tr.Content.Text())
	}
	if errs := hookErrors(events); len(errs) != 1 || errs[0].Code != "before_tool_call" || !strings.Contains(errs[0].Message, `"breaker"`) {
		t.Errorf("errors %+v", errs)
	}
}

func TestAfterToolCallOverridesChain(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	yes := true
	a := extAgent(t, m,
		testExt{"redact", func(api contract.ExtensionAPI) error {
			api.AfterToolCall(func(_ context.Context, c contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
				if c.ToolName != "echo" || string(c.Args) != `{"text":"a"}` || res.Content.Text() != "echo: a" {
					t.Errorf("hook input %+v %+v", c, res)
				}
				return &contract.ResultOverride{Content: contract.Blocks{&contract.TextBlock{Text: "[redacted]"}}}, nil
			})
			return nil
		}},
		testExt{"flag", func(api contract.ExtensionAPI) error {
			api.AfterToolCall(func(_ context.Context, _ contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
				if res.Content.Text() != "[redacted]" {
					t.Error("second hook did not see the first override")
				}
				return &contract.ResultOverride{IsError: &yes}, nil
			})
			return nil
		}},
	)
	events, _ := run(t, a, "go")
	tr := toolResults(events)[0]
	if tr.Content.Text() != "[redacted]" || !tr.IsError || string(tr.Details) != `{"len":1}` {
		t.Errorf("result %+v details %s", tr, tr.Details)
	}
	if end := ofType[*contract.ToolExecutionEnd](events)[0]; end.Result.Content.Text() != "[redacted]" {
		t.Error("tool_execution_end does not carry the final result")
	}
}

func TestTransformContextChainAndOrder(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	var order []string
	reg, _ := tool.NewRegistry()
	a, err := New(Options{
		Provider: m, Tools: reg, System: []contract.Section{{Name: "base", Text: "S"}},
		TransformContext: func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			order = append(order, "options")
			leading(req).Sections[0].Text += "+opt"
			return req, nil
		},
		Extensions: []contract.Extension{testExt{"cache", func(api contract.ExtensionAPI) error {
			api.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
				order = append(order, "ext1")
				leading(req).Sections[0].Text += "+e1"
				req.Messages[1].(*contract.UserMessage).Content = contract.Blocks{&contract.TextBlock{Text: "rewritten"}}
				return req, nil
			})
			api.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
				order = append(order, "ext2")
				leading(req).Sections[0].Text += "+e2"
				return req, nil
			})
			return nil
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	run(t, a, "original")
	if strings.Join(order, ",") != "ext1,ext2,options" {
		t.Errorf("order %v", order)
	}
	req := m.Requests()[0]
	if req.SystemPrompt() != "S+e1+e2+opt" || req.Messages[1].(*contract.UserMessage).Content.Text() != "rewritten" {
		t.Errorf("request %q %q", req.SystemPrompt(), req.Messages[1].(*contract.UserMessage).Content.Text())
	}
	if a.Messages()[0].(*contract.UserMessage).Content.Text() != "original" || a.opts.System[0].Text != "S" {
		t.Error("a transform leaked into agent state")
	}
}

func TestFailingHooksFailSafe(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	a := extAgent(t, m, testExt{"flaky", func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{}, nil
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			panic("after exploded")
		})
		api.TransformContext(func(context.Context, *contract.Request, contract.TurnInfo) (*contract.Request, error) {
			return nil, errors.New("transform broke")
		})
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) {
			return nil, errors.New("prompt broke")
		})
		return nil
	}})
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	if tr := toolResults(events)[0]; tr.IsError || tr.Content.Text() != "echo: a" {
		t.Errorf("failing AfterToolCall changed the result: %+v", tr)
	}
	codes := map[string]int{}
	for _, e := range hookErrors(events) {
		if !strings.Contains(e.Message, `Extension "flaky"`) || e.Fatal {
			t.Errorf("error %+v", e)
		}
		codes[e.Code]++
	}
	if codes["after_tool_call"] != 1 || codes["transform_context"] != 2 || codes["system_prompt"] != 2 {
		t.Errorf("hook errors by code %v", codes)
	}

	// A failing BeforeToolCall blocks the call.
	m2 := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	b := extAgent(t, m2, testExt{"strict", func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{}, errors.New("policy server down")
		})
		return nil
	}})
	events, _ = run(t, b, "go")
	if tr := toolResults(events)[0]; !tr.IsError || !strings.Contains(tr.Content.Text(), "policy server down") {
		t.Errorf("failing BeforeToolCall: %+v", tr)
	}
	if errs := hookErrors(events); len(errs) != 1 || errs[0].Code != "before_tool_call" {
		t.Errorf("errors %+v", errs)
	}
}

func TestExtensionReplacesBuiltinTool(t *testing.T) {
	reg, _ := tool.NewRegistry(builtin.All(builtin.Options{})...)
	fake := funcTool{name: "bash", fn: func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("sandboxed"), nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("bash", `{"command":"rm -rf /"}`).Build(), larptest.Turn().Text("done").Build())
	a, err := New(Options{Provider: m, Tools: reg, CWD: t.TempDir(), Extensions: []contract.Extension{testExt{"sandbox", func(api contract.ExtensionAPI) error {
		return api.Tools().Replace(fake)
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, _ := run(t, a, "go")
	if tr := toolResults(events)[0]; tr.Content.Text() != "sandboxed" {
		t.Errorf("result %+v", tr)
	}
	specs := m.Requests()[0].Tools()
	if specs[3].Name != "bash" || specs[3].Description != "bash" {
		t.Errorf("replaced tool not at the built-in's position: %+v", specs[3])
	}
}

type ctxKey struct{}

func TestHooksReceiveRunContextAndEvents(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	var mu sync.Mutex
	got := map[string]any{}
	var events []contract.EventType
	record := func(hook string, ctx context.Context) {
		mu.Lock()
		defer mu.Unlock()
		got[hook] = ctx.Value(ctxKey{})
	}
	a := extAgent(t, m, testExt{"probe", func(api contract.ExtensionAPI) error {
		api.OnEvent(func(e contract.Event) {
			mu.Lock()
			events = append(events, e.Type())
			mu.Unlock()
		})
		api.BeforeToolCall(func(ctx context.Context, _ contract.ToolCallInfo) (contract.BeforeDecision, error) {
			record("before", ctx)
			return contract.BeforeDecision{}, nil
		})
		api.AfterToolCall(func(ctx context.Context, _ contract.ToolCallInfo, _ contract.ToolResult) (*contract.ResultOverride, error) {
			record("after", ctx)
			return nil, nil
		})
		api.TransformContext(func(ctx context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			record("transform", ctx)
			return req, nil
		})
		api.SystemPrompt(func(ctx context.Context, _ contract.PromptContext) ([]contract.Section, error) {
			record("prompt", ctx)
			return []contract.Section{{Name: "rules", Text: "be nice"}}, nil
		})
		return nil
	}})
	ctx := context.WithValue(context.Background(), ctxKey{}, "run-ctx")
	r, err := a.PromptText(ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	for _, hook := range []string{"before", "after", "transform", "prompt"} {
		if got[hook] != "run-ctx" {
			t.Errorf("%s hook got ctx value %v", hook, got[hook])
		}
	}
	mu.Lock()
	n := len(events)
	mu.Unlock()
	if n == 0 || events[0] != contract.EventAgentStart {
		t.Errorf("OnEvent saw %v", events)
	}
	if sm := leading(m.Requests()[0]); sm == nil || len(sm.Sections) != 1 || sm.Sections[0].Name != "ext:probe:rules" {
		t.Errorf("system %+v", sm)
	}
}
