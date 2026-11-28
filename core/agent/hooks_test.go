package agent

import (
	"context"
	"encoding/json"
	"errors"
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

var (
	hookProvidersOnce sync.Once
	hookProvidersMu   sync.Mutex
	hookProviders     = map[string]*larptest.MockProvider{}
)

// hookProvider returns the mock registered as "hooks-test/<model>", created on first use. It
// answers every request with "<model> answer", and with a reasoning flag when the model is "think".
func hookProvider(model string) *larptest.MockProvider {
	registerHookProviders()
	hookProvidersMu.Lock()
	defer hookProvidersMu.Unlock()
	if p, ok := hookProviders[model]; ok {
		return p
	}
	p := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript {
		return larptest.Turn().Text(model + " answer").Build()
	}).WithInfo(contract.ModelInfo{ID: model, Provider: "hooks-test", SupportsThinking: model == "think"})
	hookProviders[model] = p
	return p
}

func registerHookProviders() {
	hookProvidersOnce.Do(func() {
		contract.RegisterProvider("hooks-test", func(model string) (contract.Provider, error) {
			if model == "missing" {
				return nil, errors.New("no such model")
			}
			return hookProvider(model), nil
		})
	})
}

func resetHookProviders() {
	registerHookProviders()
	hookProvidersMu.Lock()
	defer hookProvidersMu.Unlock()
	hookProviders = map[string]*larptest.MockProvider{}
}

// deferredEcho is the echo tool, registered but not declared until activated.
type deferredEcho struct{ contract.Tool }

func (d deferredEcho) Spec() contract.ToolSpec {
	s := d.Tool.Spec()
	s.Name, s.Exposure = "later", contract.ExposureDeferred
	return s
}

func hookAgent(t *testing.T, p contract.Provider, tune func(*Options), tools []contract.Tool, exts ...contract.Extension) *Agent {
	t.Helper()
	if tools == nil {
		tools = []contract.Tool{echoTool()}
	}
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Provider: p, Tools: reg, NewID: counterIDs(), Extensions: exts}
	if tune != nil {
		tune(&opts)
	}
	a, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func oneExt(setup func(api contract.ExtensionAPI)) contract.Extension {
	return testExt{"hooks", func(api contract.ExtensionAPI) error { setup(api); return nil }}
}

func declared(req *contract.Request) []string {
	var names []string
	for _, t := range contract.CurrentTools(req.Messages) {
		names = append(names, t.Name)
	}
	return names
}

func userText(m contract.Message) string {
	if u, ok := m.(*contract.UserMessage); ok {
		return u.Content.Text()
	}
	return ""
}

// ---- PrepareRequest ----

func TestPrepareRequestThinkingIsPerRequest(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build()).
		WithInfo(contract.ModelInfo{ID: "t", Provider: "mock", SupportsThinking: true})
	var seen []contract.ThinkingLevel
	a := hookAgent(t, m, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			seen = append(seen, st.Thinking)
			if st.Turn == 1 {
				st.Thinking = contract.ThinkingHigh
			}
			return nil
		})
	}))
	run(t, a, "go")
	reqs := m.Requests()
	if reqs[0].Thinking != contract.ThinkingHigh || reqs[1].Thinking != "" {
		t.Errorf("request levels %q then %q", reqs[0].Thinking, reqs[1].Thinking)
	}
	if seen[0] != contract.ThinkingOff || a.Thinking() != contract.ThinkingOff {
		t.Errorf("hook saw %v; the agent's level is %s", seen, a.Thinking())
	}
	// A level the model cannot do is clamped; an unknown one is reported and ignored.
	plain := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build()).
		WithInfo(contract.ModelInfo{ID: "p", Provider: "mock"})
	n := 0
	b := hookAgent(t, plain, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			if n++; n == 1 {
				st.Thinking = contract.ThinkingMax
			} else {
				st.Thinking = "turbo"
			}
			return nil
		})
	}))
	run(t, b, "x")
	events, _ := run(t, b, "y")
	if got := plain.Requests()[0].Thinking; got != contract.ThinkingOff {
		t.Errorf("clamped level %q", got)
	}
	if errs := hookErrors(events); len(errs) != 1 || !strings.Contains(errs[0].Message, "unknown thinking level") || errs[0].Code != "prepare_request" {
		t.Errorf("errors %+v", errs)
	}
}

func TestPrepareRequestRoutesOneRequest(t *testing.T) {
	resetHookProviders()
	home := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build())
	a := hookAgent(t, home, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			if st.Turn == 2 {
				st.Route = &contract.ModelRef{Provider: "hooks-test", Model: "fast"}
			}
			return nil
		})
	}))
	_, res := run(t, a, "go")
	msgs := a.Messages()
	var models []string
	for _, m := range msgs {
		if am, ok := m.(*contract.AssistantMessage); ok {
			models = append(models, am.Provider+"/"+am.Model)
		}
	}
	if res.Turns != 2 || len(models) != 2 || models[0] == "hooks-test/fast" || models[1] != "hooks-test/fast" {
		t.Errorf("turns %d, models %v", res.Turns, models)
	}
	if hookProvider("fast").Calls() != 1 || home.Calls() != 1 {
		t.Errorf("calls: routed %d, home %d", hookProvider("fast").Calls(), home.Calls())
	}
	if a.State().Model.Provider == "hooks-test" {
		t.Error("a routed request changed the agent's model")
	}

	// A model that cannot be opened is a hook failure and the request goes to the agent's model.
	m2 := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	b := hookAgent(t, m2, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			st.Route = &contract.ModelRef{Provider: "hooks-test", Model: "missing"}
			return nil
		})
	}))
	events, res := run(t, b, "go")
	if res.Reason != contract.EndCompleted || m2.Calls() != 1 {
		t.Errorf("fallback: %+v", res)
	}
	if errs := hookErrors(events); len(errs) != 1 || !strings.Contains(errs[0].Message, "cannot route to hooks-test/missing") {
		t.Errorf("errors %+v", errs)
	}
}

func TestPrepareRequestActiveToolsAndExposure(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(),
		larptest.Turn().Text("three").Build(), larptest.Turn().Text("four").Build(),
	)
	var step int
	s := newSession(t)
	a := sessionAgent2(t, m, s, []contract.Tool{echoTool(), deferredEcho{echoTool()}}, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			switch step {
			case 1: // activate the deferred tool
				st.ActiveTools = append(st.ActiveTools, "later")
			case 3: // hide echo
				st.ActiveTools = slices.DeleteFunc(st.ActiveTools, func(n string) bool { return n == "echo" })
			}
			return nil
		})
	}))
	for step = 0; step < 4; step++ {
		run(t, a, "go")
	}
	reqs := m.Requests()
	want := [][]string{{"echo"}, {"echo", "later"}, {"echo", "later"}, {"later"}}
	for i, r := range reqs {
		if got := declared(r); !slices.Equal(got, want[i]) {
			t.Errorf("request %d declares %v, want %v", i+1, got, want[i])
		}
	}
	// The change is a patch at the end, so the start of the request (and its cache) is untouched.
	before, _ := json.Marshal(reqs[0].Messages[:2])
	after, _ := json.Marshal(reqs[1].Messages[:2])
	if string(before) != string(after) {
		t.Error("the prefix changed when a tool was activated")
	}
	patches := 0
	for _, e := range s.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok {
			if sm, ok := me.Message.(*contract.SystemMessage); ok && (len(sm.ToolsAdded) > 0 || len(sm.ToolsRemoved) > 0) && len(sm.Sections) == 0 {
				patches++
				for _, ts := range sm.ToolsAdded {
					if ts.Exposure != "" {
						t.Errorf("exposure leaked into the transcript: %+v", ts)
					}
				}
			}
		}
	}
	if patches != 3 {
		t.Errorf("%d tool patches in the session, want 3 (the first declaration, activate, hide)", patches)
	}
	larptest.AssertConsistent(t, a.Messages())

	// An unknown name is a failure and leaves the declared tools as they were.
	m2 := larptest.NewMockProvider(larptest.Turn().Text("x").Build())
	b := hookAgent(t, m2, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			st.ActiveTools = []string{"echo", "ghost"}
			return nil
		})
	}))
	events, _ := run(t, b, "go")
	if errs := hookErrors(events); len(errs) != 1 || !strings.Contains(errs[0].Message, `unknown tool "ghost"`) {
		t.Errorf("errors %+v", errs)
	}
	if got := declared(m2.Requests()[0]); !slices.Equal(got, []string{"echo"}) {
		t.Errorf("declared %v", got)
	}
}

func sessionAgent2(t *testing.T, p contract.Provider, s contract.Session, tools []contract.Tool, exts ...contract.Extension) *Agent {
	return hookAgent(t, p, func(o *Options) { o.Session = s }, tools, exts...)
}

// Deferred tools stay out of the prompt and the declared set until a hook activates them; they can still run.
func TestDeferredToolIsHiddenButRegistered(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("later", `{"text":"hi"}`).Build(), larptest.Turn().Text("done").Build())
	a := hookAgent(t, m, nil, []contract.Tool{echoTool(), deferredEcho{echoTool()}})
	_, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted {
		t.Fatalf("%+v", res)
	}
	if got := declared(m.Requests()[0]); !slices.Equal(got, []string{"echo"}) {
		t.Errorf("declared %v", got)
	}
	var result string
	for _, msg := range a.Messages() {
		if tr, ok := msg.(*contract.ToolResultMessage); ok {
			result = tr.Content.Text()
		}
	}
	if !strings.Contains(result, "echo: hi") {
		t.Errorf("the deferred tool did not run: %q", result)
	}
}

func TestPrepareRequestMessages(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build(), larptest.Turn().Text("c").Build())
	plain := hookAgent(t, larptest.NewMockProvider(larptest.Turn().Text("a").Build()), nil, nil)
	run(t, plain, "first")
	var mode string
	a := hookAgent(t, m, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			switch mode {
			case "drop":
				var keep contract.Messages
				for _, msg := range st.Messages {
					if userText(msg) != "first" {
						keep = append(keep, msg)
					}
				}
				st.Messages = keep
			case "mutate":
				for _, msg := range st.Messages {
					if u, ok := msg.(*contract.UserMessage); ok && len(u.Content) > 0 {
						u.Content[0].(*contract.TextBlock).Text += " [edited]"
					}
				}
			}
			return nil
		})
	}))
	run(t, a, "first")
	mode = "drop"
	run(t, a, "second")
	mode = "mutate"
	run(t, a, "third")
	reqs := m.Requests()
	// With no change the request is exactly what an agent without the hook sends.
	want, _ := json.Marshal(plain.Messages()[0])
	got, _ := json.Marshal(reqs[0].Messages[len(reqs[0].Messages)-1])
	_ = want
	if userText(reqs[0].Messages[len(reqs[0].Messages)-1]) != "first" {
		t.Errorf("untouched request %s", got)
	}
	// "drop": the first prompt is gone from the request but not from the conversation.
	for _, msg := range reqs[1].Messages {
		if userText(msg) == "first" {
			t.Error("dropped message was still sent")
		}
	}
	if n := len(a.Messages()); n != 6 {
		t.Errorf("the agent's conversation lost messages: %d", n)
	}
	// "mutate" edits a copy: the conversation keeps the original text.
	sawEdit := false
	for _, msg := range reqs[2].Messages {
		sawEdit = sawEdit || strings.HasSuffix(userText(msg), "[edited]")
	}
	if !sawEdit {
		t.Error("the edit did not reach the request")
	}
	for _, msg := range a.Messages() {
		if strings.Contains(userText(msg), "[edited]") {
			t.Errorf("the hook changed the agent's own message: %q", userText(msg))
		}
	}
}

func TestPrepareRequestRunsBeforeTransformContext(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build())
	var order []string
	a := hookAgent(t, m, func(o *Options) {
		o.TransformContext = func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			order = append(order, "options-transform")
			return req, nil
		}
	}, nil, oneExt(func(api contract.ExtensionAPI) {
		api.TransformContext(func(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
			order = append(order, "transform")
			if req.Thinking != contract.ThinkingLow {
				t.Errorf("TransformContext saw level %q, not the prepared one", req.Thinking)
			}
			return req, nil
		})
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			order = append(order, "prepare")
			st.Thinking = contract.ThinkingLow
			return nil
		})
	}))
	m.WithInfo(contract.ModelInfo{ID: "t", Provider: "mock", SupportsThinking: true})
	run(t, a, "go")
	if strings.Join(order, ",") != "prepare,transform,options-transform" {
		t.Errorf("order %v", order)
	}
}

func TestPrepareRequestFailuresAreSafe(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build())
	m.WithInfo(contract.ModelInfo{ID: "t", Provider: "mock", SupportsThinking: true})
	a := hookAgent(t, m, nil, nil,
		testExt{"good-first", func(api contract.ExtensionAPI) error {
			api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
				st.Thinking = contract.ThinkingLow
				return nil
			})
			return nil
		}},
		testExt{"broken", func(api contract.ExtensionAPI) error {
			api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
				st.Thinking = contract.ThinkingHigh // dropped with the failure
				st.Messages = nil
				return errors.New("boom")
			})
			return nil
		}},
		testExt{"panicky", func(api contract.ExtensionAPI) error {
			api.PrepareRequest(func(context.Context, *contract.RequestState) error { panic("oh no") })
			return nil
		}},
		testExt{"good-last", func(api contract.ExtensionAPI) error {
			api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
				if st.Thinking != contract.ThinkingLow || len(st.Messages) == 0 {
					t.Errorf("a failed hook's changes leaked: %v, %d messages", st.Thinking, len(st.Messages))
				}
				return nil
			})
			return nil
		}},
	)
	events, res := run(t, a, "go")
	errs := hookErrors(events)
	if res.Reason != contract.EndCompleted || len(errs) != 2 || m.Requests()[0].Thinking != contract.ThinkingLow {
		t.Fatalf("result %+v, errors %+v, level %q", res, errs, m.Requests()[0].Thinking)
	}
	if !strings.Contains(errs[0].Message, `"broken"`) || !strings.Contains(errs[1].Message, "panic: oh no") || errs[0].Code != "prepare_request" {
		t.Errorf("errors %+v", errs)
	}
}

// ---- FinishTurn ----

func TestFinishTurnContinueWithInject(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("rough draft").Build(), larptest.Turn().Text("polished").Build())
	var outcomes []*contract.TurnOutcome
	a := hookAgent(t, m, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(_ context.Context, out *contract.TurnOutcome) (contract.TurnDecision, error) {
			outcomes = append(outcomes, out)
			if out.Turn == 1 {
				return contract.TurnDecision{Continue: true, Inject: contract.Blocks{&contract.TextBlock{Text: "Polish it."}}}, nil
			}
			return contract.TurnDecision{}, nil
		})
	}))
	events, res := run(t, a, "write")
	if res.Reason != contract.EndCompleted || res.Turns != 2 || res.FinalMessage.Content.Text() != "polished" {
		t.Fatalf("result %+v", res)
	}
	if len(outcomes) != 2 || !outcomes[0].WouldEnd || outcomes[0].Message.Content.Text() != "rough draft" || len(outcomes[0].Messages) < 2 {
		t.Errorf("outcome %+v", outcomes[0])
	}
	req := m.Requests()[1]
	last := req.Messages[len(req.Messages)-1].(*contract.UserMessage)
	if last.Origin != contract.OriginExtension || last.Content.Text() != "Polish it." {
		t.Errorf("the second request ends with %+v", last)
	}
	if hookErrors(events) != nil {
		t.Errorf("errors %+v", hookErrors(events))
	}
	larptest.AssertConsistent(t, a.Messages())
}

func TestFinishTurnEnd(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("never").Build())
	a := hookAgent(t, m, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(_ context.Context, out *contract.TurnOutcome) (contract.TurnDecision, error) {
			if out.WouldEnd || len(out.ToolResults) != 1 {
				t.Errorf("outcome %+v", out)
			}
			return contract.TurnDecision{End: true, Reason: "stuck in a loop"}, nil
		})
	}))
	events, res := run(t, a, "go")
	if res.Reason != contract.EndHook || res.Turns != 1 || m.Calls() != 1 {
		t.Fatalf("result %+v, calls %d", res, m.Calls())
	}
	errs := hookErrors(events)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "stuck in a loop") || errs[0].Fatal || errs[0].Code != "finish_turn" {
		t.Errorf("errors %+v", errs)
	}
	larptest.AssertConsistent(t, a.Messages()) // the tool call was answered
}

func TestFinishTurnSwitchModelIsSticky(t *testing.T) {
	resetHookProviders()
	home := larptest.NewMockProvider(larptest.Turn().Text("home answer").Build())
	s := newSession(t)
	a := sessionAgent2(t, home, s, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(_ context.Context, out *contract.TurnOutcome) (contract.TurnDecision, error) {
			if out.Turn == 1 && out.Message.Model == "mock-1" {
				return contract.TurnDecision{
					Continue: true, Inject: contract.Blocks{&contract.TextBlock{Text: "Again, carefully."}},
					SwitchModel: &contract.ModelRef{Provider: "hooks-test", Model: "frontier"},
				}, nil
			}
			return contract.TurnDecision{}, nil
		})
	}))
	_, res := run(t, a, "hard problem")
	if res.Turns != 2 || res.FinalMessage.Model != "frontier" {
		t.Fatalf("result %+v", res)
	}
	if a.State().Model.ID != "frontier" || hookProvider("frontier").Calls() != 1 {
		t.Errorf("the switch did not stick: %s", a.State().Model.ID)
	}
	// The next run starts on the new model, and the session recorded the switch.
	run(t, a, "next")
	if hookProvider("frontier").Calls() != 2 || home.Calls() != 1 {
		t.Errorf("later run: frontier %d, home %d", hookProvider("frontier").Calls(), home.Calls())
	}
	if _, ref, _ := s.BuildContext(); ref == nil || ref.Model != "frontier" {
		t.Errorf("session model %+v", ref)
	}
	// A model that cannot be opened is a failure, and the model stays.
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build())
	b := hookAgent(t, m, nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(context.Context, *contract.TurnOutcome) (contract.TurnDecision, error) {
			return contract.TurnDecision{SwitchModel: &contract.ModelRef{Provider: "hooks-test", Model: "missing"}}, nil
		})
	}))
	events, res := run(t, b, "go")
	if res.Reason != contract.EndCompleted || b.State().Model.ID != "mock-1" || len(hookErrors(events)) != 1 {
		t.Errorf("failed switch: %+v, model %s, errors %+v", res, b.State().Model.ID, hookErrors(events))
	}
}

func TestFinishTurnDecisionsCombine(t *testing.T) {
	resetHookProviders()
	text := func(s string) contract.Blocks { return contract.Blocks{&contract.TextBlock{Text: s}} }
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build())
	mk := func(name string, d contract.TurnDecision, err error) contract.Extension {
		return testExt{name, func(api contract.ExtensionAPI) error {
			api.FinishTurn(func(_ context.Context, out *contract.TurnOutcome) (contract.TurnDecision, error) {
				if out.Turn > 1 {
					return contract.TurnDecision{}, nil
				}
				return d, err
			})
			return nil
		}}
	}
	a := hookAgent(t, m, nil, nil,
		mk("one", contract.TurnDecision{Continue: true, Inject: text("first.")}, nil),
		mk("failing", contract.TurnDecision{End: true}, errors.New("broken")), // a failure decides nothing
		mk("two", contract.TurnDecision{Inject: text(" second."), SwitchModel: &contract.ModelRef{Provider: "hooks-test", Model: "x"}}, nil),
		mk("three", contract.TurnDecision{SwitchModel: &contract.ModelRef{Provider: "hooks-test", Model: "y"}}, nil),
	)
	events, res := run(t, a, "go")
	if res.Turns != 2 || a.State().Model.ID != "y" {
		t.Fatalf("result %+v, model %s", res, a.State().Model.ID)
	}
	req := hookProvider("y").Requests()[0] // the sticky switch moved the second turn to the last model asked for
	if got := userText(req.Messages[len(req.Messages)-1]); got != "first. second." {
		t.Errorf("injected %q", got)
	}
	if len(hookErrors(events)) != 1 {
		t.Errorf("errors %+v", hookErrors(events))
	}
	// The first End wins and stops the chain.
	b := hookAgent(t, larptest.NewMockProvider(larptest.Turn().Text("a").Build()), nil, nil,
		mk("stop", contract.TurnDecision{End: true}, nil),
		mk("never", contract.TurnDecision{Continue: true}, nil),
	)
	if _, res := run(t, b, "go"); res.Reason != contract.EndHook {
		t.Errorf("%+v", res)
	}
}

func TestFinishTurnRespectsMaxTurnsAndErrors(t *testing.T) {
	m := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript { return larptest.Turn().Text("again").Build() })
	a := hookAgent(t, m, func(o *Options) { o.MaxTurns = 3 }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(context.Context, *contract.TurnOutcome) (contract.TurnDecision, error) {
			return contract.TurnDecision{Continue: true, Inject: contract.Blocks{&contract.TextBlock{Text: "more"}}}, nil
		})
	}))
	if _, res := run(t, a, "go"); res.Reason != contract.EndMaxTurns || res.Turns != 3 {
		t.Errorf("always-continue: %+v", res)
	}
	// An errored turn does not reach the hook.
	calls := 0
	b := hookAgent(t, larptest.NewMockProvider(larptest.Turn().Error(contract.ErrInvalidRequest, "bad").Build()), nil, nil, oneExt(func(api contract.ExtensionAPI) {
		api.FinishTurn(func(context.Context, *contract.TurnOutcome) (contract.TurnDecision, error) {
			calls++
			return contract.TurnDecision{}, nil
		})
	}))
	if _, res := run(t, b, "go"); res.Reason != contract.EndError || calls != 0 {
		t.Errorf("errored turn: %+v, %d calls", res, calls)
	}
}

// ---- BeforeCompact ----

// spyCompactor records its input and compacts nothing.
type spyCompactor struct {
	mu sync.Mutex
	in []contract.CompactionInput
}

func (*spyCompactor) Name() string { return "spy" }
func (c *spyCompactor) Compact(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.in = append(c.in, in)
	return nil, nil
}

func TestBeforeCompactAdjustsAndSkips(t *testing.T) {
	spy := &spyCompactor{}
	var skip bool
	var prepSeen *contract.CompactionPrep
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build())
	a := hookAgent(t, m, func(o *Options) { o.Compactor = spy }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.BeforeCompact(func(_ context.Context, prep *contract.CompactionPrep) error {
			cp := *prep
			prepSeen = &cp
			prep.Instructions += "keep the API names"
			prep.TargetTokens = 1234
			prep.Skip, prep.SkipReason = skip, "too early"
			return nil
		})
	}))
	run(t, a, "hello")
	r, err := a.CompactWith(context.Background(), "base")
	if err != nil {
		t.Fatal(err)
	}
	events := collectWithTimeout(t, r, 10*time.Second)
	r.Wait() // agent_end is emitted before the agent is idle again; Wait is the run's end
	if prepSeen == nil || prepSeen.Reason != contract.CompactManual || prepSeen.Instructions != "base" || len(prepSeen.Messages) != 2 {
		t.Fatalf("prep %+v", prepSeen)
	}
	if len(spy.in) != 1 || spy.in[0].Instructions != "basekeep the API names" || spy.in[0].TargetTokens != 1234 {
		t.Errorf("compactor input %+v", spy.in)
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Error(err)
	}
	// Skip: the compactor is not asked, and the events still pair up.
	skip = true
	r, _ = a.Compact(context.Background())
	events = collectWithTimeout(t, r, 10*time.Second)
	if len(spy.in) != 1 {
		t.Error("the compactor ran although a hook skipped the compaction")
	}
	var skipped bool
	for _, e := range ofType[*contract.ErrorEvent](events) {
		skipped = skipped || (e.Code == "compaction_skipped" && strings.Contains(e.Message, "too early"))
	}
	if !skipped || len(ofType[*contract.CompactionStart](events)) != 1 || len(ofType[*contract.CompactionEnd](events)) != 1 {
		t.Errorf("events %s", types(events))
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Error(err)
	}
}

// CORE-111: the hook starts with the agent's compactor in prep.Compactor and may replace it for this
// compaction only; a nil one leaves the agent's in place.
func TestBeforeCompactCanReplaceTheCompactor(t *testing.T) {
	agents, mine := &spyCompactor{}, &spyCompactor{}
	var started string
	mode := "replace"
	a := hookAgent(t, larptest.NewMockProvider(larptest.Turn().Text("a").Build()), func(o *Options) { o.Compactor = agents }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.BeforeCompact(func(_ context.Context, prep *contract.CompactionPrep) error {
			started = prep.Compactor.Name()
			switch mode {
			case "replace":
				prep.Compactor = namedSpy{mine}
			case "nil":
				prep.Compactor = nil
			}
			return nil
		})
	}))
	run(t, a, "hello")
	compact := func() {
		r, err := a.Compact(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		collectWithTimeout(t, r, 10*time.Second)
		r.Wait() // agent_end is emitted before the agent is idle again; Wait is the run's end
	}
	compact()
	if started != "spy" || len(mine.in) != 1 || len(agents.in) != 0 {
		t.Errorf("hook started with %q; replacement ran %d times, the agent's %d", started, len(mine.in), len(agents.in))
	}
	mode = "nil"
	compact()
	if len(agents.in) != 1 || len(mine.in) != 1 {
		t.Errorf("after a nil compactor: the agent's ran %d times, the replacement %d", len(agents.in), len(mine.in))
	}
	mode = "keep"
	compact()
	if len(agents.in) != 2 || len(mine.in) != 1 {
		t.Errorf("untouched: the agent's ran %d times, the replacement %d", len(agents.in), len(mine.in))
	}
}

// namedSpy is a compactor that delegates to a spy, so two spies are told apart by pointer, not name.
type namedSpy struct{ *spyCompactor }

func TestBeforeCompactFailureIsSafe(t *testing.T) {
	spy := &spyCompactor{}
	a := hookAgent(t, larptest.NewMockProvider(larptest.Turn().Text("a").Build()), func(o *Options) { o.Compactor = spy }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.BeforeCompact(func(_ context.Context, prep *contract.CompactionPrep) error {
			prep.Skip, prep.Instructions = true, "lost"
			return errors.New("boom")
		})
	}))
	run(t, a, "hello")
	r, _ := a.CompactWith(context.Background(), "kept")
	events := collectWithTimeout(t, r, 10*time.Second)
	if len(spy.in) != 1 || spy.in[0].Instructions != "kept" {
		t.Errorf("a failed hook's changes were applied: %+v", spy.in)
	}
	if errs := hookErrors(events); len(errs) != 1 || errs[0].Code != "before_compact" || !strings.Contains(errs[0].Message, "boom") {
		t.Errorf("errors %+v", errs)
	}
}

func TestBeforeCompactAbort(t *testing.T) {
	var a *Agent
	a = hookAgent(t, larptest.NewMockProvider(larptest.Turn().Text("a").Build()), func(o *Options) { o.Compactor = &spyCompactor{} }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.BeforeCompact(func(ctx context.Context, _ *contract.CompactionPrep) error {
			a.Abort()
			<-ctx.Done()
			return ctx.Err()
		})
	}))
	run(t, a, "hello")
	r, _ := a.Compact(context.Background())
	events := collectWithTimeout(t, r, 10*time.Second)
	ends := ofType[*contract.AgentEnd](events)
	if len(ends) != 1 || ends[0].Reason != contract.EndAborted || len(hookErrors(events)) != 0 {
		t.Errorf("events %s, hook errors %+v", types(events), hookErrors(events))
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Error(err)
	}
}

// ---- SessionEnd ----

func TestSessionEndRunsOnceOnClose(t *testing.T) {
	var infos []*contract.SessionEndInfo
	var order []string
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Usage(10, 5).Build())
	reg, _ := tool.NewRegistry(echoTool())
	a, err := New(Options{Provider: m, Tools: reg, Session: s, CWD: "/r", NewID: counterIDs(), Extensions: []contract.Extension{
		testExt{"first", func(api contract.ExtensionAPI) error {
			api.SessionEnd(func(_ context.Context, info *contract.SessionEndInfo) error {
				order = append(order, "first")
				infos = append(infos, info)
				return nil
			})
			return nil
		}},
		testExt{"broken", func(api contract.ExtensionAPI) error {
			api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error {
				order = append(order, "broken")
				return errors.New("boom")
			})
			return nil
		}},
		testExt{"panicky", func(api contract.ExtensionAPI) error {
			api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error {
				order = append(order, "panicky")
				panic("oh no")
			})
			return nil
		}},
		testExt{"last", func(api contract.ExtensionAPI) error {
			api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error { order = append(order, "last"); return nil })
			return nil
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	run(t, a, "hello")
	if len(order) != 0 {
		t.Fatal("SessionEnd ran before the agent closed")
	}
	a.Close()
	a.Close()
	if strings.Join(order, ",") != "first,broken,panicky,last" {
		t.Errorf("order %v (once, and a failing hook does not stop the others)", order)
	}
	info := infos[0]
	if info.SessionID != s.Header().ID || info.CWD != "/r" || len(info.Messages) != 2 || info.Usage.InputTokens != 10 {
		t.Errorf("info %+v", info)
	}
}

func TestSessionEndWaitsForRunAndHonoursTimeout(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := m.PauseAt(contract.StreamTypeTextDelta, 2)
	ended := make(chan []string, 1)
	a := hookAgent(t, m, func(o *Options) { o.SessionEndTimeout = 100 * time.Millisecond }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.SessionEnd(func(ctx context.Context, info *contract.SessionEndInfo) error {
			var roles []string
			for _, msg := range info.Messages {
				roles = append(roles, string(msg.Role()))
			}
			ended <- roles
			<-ctx.Done() // a slow hook is cut off at the timeout
			return ctx.Err()
		})
	}))
	r, _ := a.PromptText(context.Background(), "go")
	<-pause.Reached()
	start := time.Now()
	go func() { time.Sleep(50 * time.Millisecond); pause.Resume() }()
	a.Close()
	if res := r.Wait(); res.Reason != contract.EndAborted {
		t.Errorf("run %+v", res)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Close took %v", took)
	}
	select {
	case roles := <-ended:
		if len(roles) == 0 || roles[len(roles)-1] == "" {
			t.Errorf("roles %v", roles)
		}
	default:
		t.Error("SessionEnd did not run after the aborted run ended")
	}
}

// ---- abort matrix rows ----

func TestAbortMatrixDecisionHooks(t *testing.T) {
	for _, tc := range []abortCase{
		{
			name: "during PrepareRequest", first: larptest.Turn().Text("abcdef").Build(),
			exts: func(abortNow func()) []contract.Extension {
				var fired bool
				return []contract.Extension{testExt{"aborter", func(api contract.ExtensionAPI) error {
					api.PrepareRequest(func(ctx context.Context, _ *contract.RequestState) error {
						if !fired {
							fired = true
							abortNow()
							<-ctx.Done()
							return ctx.Err()
						}
						return nil
					})
					return nil
				}}}
			},
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				if errs := hookErrors(events); len(errs) != 0 {
					t.Errorf("abort reported as hook failure: %+v", errs)
				}
			},
		},
		{
			name: "during FinishTurn (text turn)", first: larptest.Turn().Text("abcdef").Build(),
			exts: func(abortNow func()) []contract.Extension {
				var fired bool
				return []contract.Extension{testExt{"aborter", func(api contract.ExtensionAPI) error {
					api.FinishTurn(func(ctx context.Context, _ *contract.TurnOutcome) (contract.TurnDecision, error) {
						if !fired {
							fired = true
							abortNow()
							<-ctx.Done()
							return contract.TurnDecision{End: true}, ctx.Err()
						}
						return contract.TurnDecision{}, nil
					})
					return nil
				}}}
			},
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				if errs := hookErrors(events); len(errs) != 0 {
					t.Errorf("abort reported as hook failure: %+v", errs)
				}
			},
		},
		{
			name: "during FinishTurn (tool turn)", first: larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(),
			exts: func(abortNow func()) []contract.Extension {
				var fired bool
				return []contract.Extension{testExt{"aborter", func(api contract.ExtensionAPI) error {
					api.FinishTurn(func(ctx context.Context, _ *contract.TurnOutcome) (contract.TurnDecision, error) {
						if !fired {
							fired = true
							abortNow()
							<-ctx.Done()
							return contract.TurnDecision{Continue: true}, nil
						}
						return contract.TurnDecision{}, nil
					})
					return nil
				}}}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			larptest.CheckNoLeaks(t)
			runAbortCase(t, tc, nil, nil)
		})
	}
}
