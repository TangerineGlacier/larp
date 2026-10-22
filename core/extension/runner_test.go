package extension

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

type ext struct {
	name  string
	setup func(api contract.ExtensionAPI) error
}

func (e ext) Name() string                          { return e.name }
func (e ext) Setup(api contract.ExtensionAPI) error { return e.setup(api) }

func TestSetupErrors(t *testing.T) {
	ok := ext{"ok", func(contract.ExtensionAPI) error { return nil }}
	cases := map[string]struct {
		exts []contract.Extension
		want string
	}{
		"nil":       {[]contract.Extension{nil}, "nil"},
		"no name":   {[]contract.Extension{ext{"", ok.setup}}, "empty name"},
		"duplicate": {[]contract.Extension{ok, ok}, `"ok" is registered twice`},
		"error":     {[]contract.Extension{ok, ext{"bad", func(contract.ExtensionAPI) error { return errors.New("no config") }}}, `extension "bad": setup: no config`},
		"panic":     {[]contract.Extension{ext{"boom", func(contract.ExtensionAPI) error { panic("oops") }}}, `extension "boom": setup: panic: oops`},
	}
	for name, c := range cases {
		if _, err := Setup(c.exts, Host{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	r, err := Setup(nil, Host{})
	if err != nil || !r.Empty() {
		t.Errorf("no extensions: %v", err)
	}
	var nilRunner *Runner
	if !nilRunner.Empty() {
		t.Error("nil runner not empty")
	}
}

func TestSetupOrderHostAndLateRegistration(t *testing.T) {
	var order []string
	var saved contract.ExtensionAPI
	subscribed := false
	host := Host{CWD: "/w", Subscribe: func(func(contract.Event)) func() { subscribed = true; return func() {} }}
	mk := func(name string) contract.Extension {
		return ext{name, func(api contract.ExtensionAPI) error {
			order = append(order, name)
			if api.CWD() != "/w" || api.Tools() != nil || api.Env() != nil {
				t.Error("host not passed through")
			}
			api.OnEvent(func(contract.Event) {})
			api.OnEvent(nil)()
			saved = api
			return nil
		}}
	}
	r, err := Setup([]contract.Extension{mk("a"), mk("b")}, host)
	if err != nil || strings.Join(order, ",") != "a,b" || !subscribed {
		t.Fatalf("order %v err %v", order, err)
	}
	saved.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return contract.BeforeDecision{Block: true}, nil
	})
	saved.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
		return nil, nil
	})
	saved.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
		return req, nil
	})
	saved.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) { return nil, nil })
	if !r.Empty() {
		t.Error("hooks registered after Setup were kept")
	}
	if (&api{host: Host{}}).OnEvent(func(contract.Event) {}) == nil {
		t.Error("OnEvent without a host returned nil")
	}
}

func runner(t *testing.T, setup func(api contract.ExtensionAPI)) *Runner {
	t.Helper()
	r, err := Setup([]contract.Extension{ext{"x", func(api contract.ExtensionAPI) error { setup(api); return nil }}}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBeforeToolCall(t *testing.T) {
	noValidate := func(json.RawMessage) error { return nil }
	var seen []string
	r := runner(t, func(api contract.ExtensionAPI) {
		api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
			seen = append(seen, "1:"+string(c.Args))
			return contract.BeforeDecision{ModifyArgs: json.RawMessage(`{"n":2}`)}, nil
		})
		api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
			seen = append(seen, "2:"+string(c.Args))
			return contract.BeforeDecision{}, nil
		})
	})
	dec, failures := r.BeforeToolCall(context.Background(), contract.ToolCallInfo{Args: json.RawMessage(`{"n":1}`)}, noValidate)
	if dec.Blocked || string(dec.Args) != `{"n":2}` || len(failures) != 0 || strings.Join(seen, " ") != `1:{"n":1} 2:{"n":2}` {
		t.Errorf("dec %+v seen %v", dec, seen)
	}
	dec, failures = r.BeforeToolCall(context.Background(), contract.ToolCallInfo{Args: json.RawMessage(`{}`)},
		func(json.RawMessage) error { return errors.New("n must be < 2") })
	if !dec.Blocked || string(dec.Args) != `{}` || len(failures) != 1 || !strings.Contains(dec.Reason, "modified arguments are invalid: n must be < 2") {
		t.Errorf("invalid modification: %+v %v", dec, failures)
	}
	var nilRunner *Runner
	if dec, f := nilRunner.BeforeToolCall(context.Background(), contract.ToolCallInfo{Args: json.RawMessage(`{}`)}, noValidate); dec.Blocked || f != nil {
		t.Error("nil runner blocked")
	}
}

func TestBeforeToolCallBlockAndFailures(t *testing.T) {
	calls := 0
	block := func(reason string) contract.BeforeToolCallHook {
		return func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			calls++
			return contract.BeforeDecision{Block: true, Reason: reason}, nil
		}
	}
	r := runner(t, func(api contract.ExtensionAPI) { api.BeforeToolCall(block("")); api.BeforeToolCall(block("second")) })
	dec, _ := r.BeforeToolCall(context.Background(), contract.ToolCallInfo{}, nil)
	if !dec.Blocked || dec.Reason != `Blocked by extension "x".` || calls != 1 {
		t.Errorf("first block must win: %+v after %d calls", dec, calls)
	}
	for _, hook := range []contract.BeforeToolCallHook{
		func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{}, errors.New("db down")
		},
		func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) { panic("kaboom") },
	} {
		r := runner(t, func(api contract.ExtensionAPI) { api.BeforeToolCall(hook) })
		dec, failures := r.BeforeToolCall(context.Background(), contract.ToolCallInfo{}, nil)
		if !dec.Blocked || len(failures) != 1 || failures[0].Extension != "x" || !strings.Contains(dec.Reason, "the tool call was blocked") {
			t.Errorf("failing hook: %+v %+v", dec, failures)
		}
	}
}

func TestAfterToolCall(t *testing.T) {
	yes := true
	r := runner(t, func(api contract.ExtensionAPI) {
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			return &contract.ResultOverride{Details: json.RawMessage(`{"a":1}`)}, nil
		})
		api.AfterToolCall(func(_ context.Context, _ contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
			if string(res.Details) != `{"a":1}` {
				t.Error("second hook does not see the first override")
			}
			return &contract.ResultOverride{Content: contract.Blocks{&contract.TextBlock{Text: "new"}}, IsError: &yes}, nil
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			return nil, nil
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			return nil, errors.New("fail")
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			panic("p")
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			return &contract.ResultOverride{Content: contract.Blocks{&contract.ThinkingBlock{Thinking: "no"}}}, nil
		})
		api.AfterToolCall(func(context.Context, contract.ToolCallInfo, contract.ToolResult) (*contract.ResultOverride, error) {
			return &contract.ResultOverride{Details: json.RawMessage(`{bad`)}, nil
		})
	})
	in := contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: "old"}}, Details: json.RawMessage(`{"z":0}`)}
	out, failures := r.AfterToolCall(context.Background(), contract.ToolCallInfo{}, in)
	if out.Content.Text() != "new" || !out.IsError || string(out.Details) != `{"a":1}` {
		t.Errorf("result %+v", out)
	}
	if len(failures) != 4 || !strings.Contains(failures[0].Message(), "the result was left unchanged") {
		t.Errorf("failures %+v", failures)
	}
	var nilRunner *Runner
	if res, f := nilRunner.AfterToolCall(context.Background(), contract.ToolCallInfo{}, in); res.Content.Text() != "old" || f != nil {
		t.Error("nil runner changed the result")
	}
}

func TestTransformContext(t *testing.T) {
	r := runner(t, func(api contract.ExtensionAPI) {
		api.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			req.System[0].Text += " +a"
			return req, nil
		})
		api.TransformContext(func(context.Context, *contract.Request, contract.TurnInfo) (*contract.Request, error) {
			return nil, errors.New("fail")
		})
		api.TransformContext(func(context.Context, *contract.Request, contract.TurnInfo) (*contract.Request, error) {
			return nil, nil
		})
		api.TransformContext(func(context.Context, *contract.Request, contract.TurnInfo) (*contract.Request, error) {
			panic("p")
		})
		api.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			req.System[0].Text += " +b"
			return req, nil
		})
	})
	in := &contract.Request{System: []contract.SystemPart{{ID: "base", Text: "s"}}, Messages: contract.Messages{}, Tools: []contract.ToolSpec{}}
	out, failures := r.TransformContext(context.Background(), in, contract.TurnInfo{})
	if out.System[0].Text != "s +a +b" || in.System[0].Text != "s" || len(failures) != 3 {
		t.Errorf("out %q in %q failures %d", out.System[0].Text, in.System[0].Text, len(failures))
	}
	if !strings.Contains(failures[0].Message(), "its transformation was skipped") {
		t.Error(failures[0].Message())
	}
	bad := &contract.Request{Metadata: json.RawMessage(`{bad`)}
	if _, failures := r.TransformContext(context.Background(), bad, contract.TurnInfo{}); len(failures) != 5 {
		t.Errorf("uncopyable request: %d failures", len(failures))
	}
	var nilRunner *Runner
	if got, _ := nilRunner.TransformContext(context.Background(), in, contract.TurnInfo{}); got != in {
		t.Error("nil runner changed the request")
	}
}

func TestSystemPrompt(t *testing.T) {
	r := runner(t, func(api contract.ExtensionAPI) {
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) {
			return []contract.SystemPart{{ID: "ext:x", Text: "a"}, {ID: "rules", Text: "b"}}, nil
		})
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) {
			return nil, errors.New("e")
		})
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) { panic("p") })
	})
	parts, failures := r.SystemPrompt(context.Background(), contract.PromptContext{})
	if len(parts) != 2 || parts[0].ID != "ext:x" || parts[1].ID != "ext:x:rules" || len(failures) != 2 {
		t.Errorf("parts %+v failures %+v", parts, failures)
	}
	if !strings.Contains(failures[0].Message(), "its contribution was skipped") {
		t.Error(failures[0].Message())
	}
	var nilRunner *Runner
	if p, f := nilRunner.SystemPrompt(context.Background(), contract.PromptContext{}); p != nil || f != nil {
		t.Error("nil runner contributed")
	}
}
