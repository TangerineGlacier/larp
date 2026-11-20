package extension

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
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
	saved.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) { return nil, nil })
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
			sysSection(req).Text += " +a"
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
			sysSection(req).Text += " +b"
			return req, nil
		})
	})
	in := &contract.Request{Messages: contract.Messages{&contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: "s"}}}}}
	out, failures := r.TransformContext(context.Background(), in, contract.TurnInfo{})
	if sysSection(out).Text != "s +a +b" || sysSection(in).Text != "s" || len(failures) != 3 {
		t.Errorf("out %q in %q failures %d", sysSection(out).Text, sysSection(in).Text, len(failures))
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
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) {
			return []contract.Section{{Name: "ext:x", Text: "a"}, {Name: "rules", Text: "b"}}, nil
		})
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) {
			return nil, errors.New("e")
		})
		api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) { panic("p") })
	})
	parts, failures := r.SystemPrompt(context.Background(), contract.PromptContext{})
	if len(parts) != 2 || parts[0].Name != "ext:x" || parts[1].Name != "ext:x:rules" || len(failures) != 2 {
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

// sysSection returns the first section of the request's leading system message.
func sysSection(req *contract.Request) *contract.Section {
	return &req.Messages[0].(*contract.SystemMessage).Sections[0]
}

func TestDecisionHooksRegistrationAndOrder(t *testing.T) {
	var order []string
	var late contract.ExtensionAPI
	mk := func(name string) contract.Extension {
		return ext{name, func(api contract.ExtensionAPI) error {
			late = api
			api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
				order = append(order, name+":prepare")
				st.Thinking += "!"
				return nil
			})
			api.FinishTurn(func(context.Context, *contract.TurnOutcome) (contract.TurnDecision, error) {
				order = append(order, name+":finish")
				return contract.TurnDecision{}, nil
			})
			api.BeforeCompact(func(_ context.Context, p *contract.CompactionPrep) error {
				order = append(order, name+":compact")
				p.Instructions += name
				return nil
			})
			api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error { order = append(order, name+":end"); return nil })
			return nil
		}}
	}
	r, err := Setup([]contract.Extension{mk("a"), mk("b")}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Empty() || !r.HasPrepareRequest() || !r.HasFinishTurn() || !r.HasBeforeCompact() || !r.HasSessionEnd() {
		t.Error("registered hooks not reported")
	}
	ctx := context.Background()
	st, fails := r.PrepareRequest(ctx, &contract.RequestState{Thinking: "x"})
	if len(fails) != 0 || st.Thinking != "x!!" {
		t.Errorf("prepare: %+v %v", st, fails)
	}
	if _, fails := r.FinishTurn(ctx, &contract.TurnOutcome{}); len(fails) != 0 {
		t.Error(fails)
	}
	prep := &contract.CompactionPrep{}
	if fails := r.BeforeCompact(ctx, prep); len(fails) != 0 || prep.Instructions != "ab" {
		t.Errorf("compact: %+v %v", prep, fails)
	}
	if fails := r.SessionEnd(ctx, &contract.SessionEndInfo{}); len(fails) != 0 {
		t.Error(fails)
	}
	if got := strings.Join(order, " "); got != "a:prepare b:prepare a:finish b:finish a:compact b:compact a:end b:end" {
		t.Errorf("order %s", got)
	}
	// Registrations after Setup returned are ignored.
	before := len(order)
	late.PrepareRequest(func(context.Context, *contract.RequestState) error { order = append(order, "late"); return nil })
	late.FinishTurn(func(context.Context, *contract.TurnOutcome) (contract.TurnDecision, error) {
		return contract.TurnDecision{End: true}, nil
	})
	r.PrepareRequest(ctx, &contract.RequestState{})
	if dec, _ := r.FinishTurn(ctx, &contract.TurnOutcome{}); dec.End || slices.Contains(order, "late") || len(order) != before+4 { // a and b ran twice, "late" never
		t.Errorf("a late registration took effect: %v", order[before:])
	}
	// A nil runner does nothing.
	var none *Runner
	if none.HasPrepareRequest() || none.HasFinishTurn() || none.HasBeforeCompact() || none.HasSessionEnd() {
		t.Error("nil runner has hooks")
	}
	if st, f := none.PrepareRequest(ctx, &contract.RequestState{Thinking: "k"}); st.Thinking != "k" || f != nil {
		t.Error("nil runner changed the state")
	}
	if d, f := none.FinishTurn(ctx, nil); d.End || f != nil || none.BeforeCompact(ctx, nil) != nil || none.SessionEnd(ctx, nil) != nil {
		t.Error("nil runner acted")
	}
}

func TestDecisionHookFailureMessages(t *testing.T) {
	want := map[string]string{
		"PrepareRequest": "its changes to the request were dropped",
		"FinishTurn":     "its decision was ignored",
		"BeforeCompact":  "its changes to the compaction were dropped",
		"SessionEnd":     "the session closed anyway",
	}
	for hook, effect := range want {
		msg := Failure{Extension: "x", Hook: hook, Err: errors.New("boom")}.Message()
		if !strings.Contains(msg, effect) || !strings.Contains(msg, hook+" hook failed (boom)") {
			t.Errorf("%s: %s", hook, msg)
		}
	}
}

func TestRequestStateCloneIsDeep(t *testing.T) {
	st := &contract.RequestState{
		ActiveTools: []string{"a"}, Route: &contract.ModelRef{Provider: "p", Model: "m"},
		Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hi"}}}},
	}
	c, err := st.Clone()
	if err != nil {
		t.Fatal(err)
	}
	c.ActiveTools[0] = "b"
	c.Route.Model = "other"
	c.Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Text = "changed"
	if st.ActiveTools[0] != "a" || st.Route.Model != "m" || st.Messages[0].(*contract.UserMessage).Content.Text() != "hi" {
		t.Error("the clone shares state with the original")
	}
}

func TestBeforeToolCallAsksMergeAndBlockWins(t *testing.T) {
	ask := func(title, tier string) contract.BeforeToolCallHook {
		return func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{Ask: &contract.ApprovalRequest{Title: title, Message: title + " msg", Tier: tier}}, nil
		}
	}
	noValidate := func(json.RawMessage) error { return nil }

	// An ask does not stop the chain: later hooks still run and may change the arguments.
	r := runner(t, func(api contract.ExtensionAPI) {
		api.BeforeToolCall(ask("one", "low"))
		api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{ModifyArgs: json.RawMessage(`{"n":2}`)}, nil
		})
		api.BeforeToolCall(ask("two", "high"))
	})
	dec, failures := r.BeforeToolCall(context.Background(), contract.ToolCallInfo{Args: json.RawMessage(`{"n":1}`)}, noValidate)
	if dec.Blocked || len(failures) != 0 || dec.Ask == nil || string(dec.Args) != `{"n":2}` {
		t.Fatalf("dec %+v %v", dec, failures)
	}
	if dec.Ask.Title != "one" || dec.Ask.Message != "one msg\ntwo msg" || dec.Ask.Tier != "high" {
		t.Errorf("merged ask %+v", dec.Ask)
	}

	// A later block drops the ask, and so does a failing hook.
	for name, later := range map[string]contract.BeforeToolCallHook{
		"block": func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{Block: true, Reason: "no"}, nil
		},
		"failure": func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{}, errors.New("db down")
		},
	} {
		r := runner(t, func(api contract.ExtensionAPI) { api.BeforeToolCall(ask("one", "")); api.BeforeToolCall(later) })
		dec, _ := r.BeforeToolCall(context.Background(), contract.ToolCallInfo{Args: json.RawMessage(`{}`)}, noValidate)
		if !dec.Blocked || dec.Ask != nil {
			t.Errorf("%s: %+v", name, dec)
		}
	}
}

func TestMergeAsks(t *testing.T) {
	if MergeAsks(nil) != nil {
		t.Error("no asks must merge to nil")
	}
	one := &contract.ApprovalRequest{Title: "x"}
	if MergeAsks([]*contract.ApprovalRequest{one}) != one {
		t.Error("one ask must merge to itself")
	}
	// Unknown tiers rank below the conventional ones; the first one named is kept.
	got := MergeAsks([]*contract.ApprovalRequest{{Tier: ""}, {Tier: "custom"}, {Tier: "other"}, {Tier: "medium"}})
	if got.Tier != "medium" {
		t.Errorf("tier %q", got.Tier)
	}
	got = MergeAsks([]*contract.ApprovalRequest{{Tier: "custom"}, {Tier: "other"}})
	if got.Tier != "custom" {
		t.Errorf("tier %q", got.Tier)
	}
	// A callback that panics does not stop the others.
	var called []string
	got = MergeAsks([]*contract.ApprovalRequest{
		{Resolved: func(contract.ApprovalResponse, contract.ApprovalBy) { panic("boom") }},
		{Resolved: func(r contract.ApprovalResponse, by contract.ApprovalBy) {
			called = append(called, string(r.Choice)+"/"+string(by))
		}},
	})
	got.Resolved(contract.ApprovalResponse{Choice: contract.Deny}, contract.ByTimeout)
	if strings.Join(called, ",") != "deny/timeout" {
		t.Errorf("called %v", called)
	}
	// Equal messages are not repeated.
	got = MergeAsks([]*contract.ApprovalRequest{{Message: "same"}, {Message: "same"}})
	if got.Message != "same" {
		t.Errorf("message %q", got.Message)
	}
}
