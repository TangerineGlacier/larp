package decide

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// The tiers the router tests use; tiered thinking on the frontier.
func routerTiers() route.Set {
	f := tierModel("frontier")
	f.Thinking = contract.ThinkingHigh
	return route.Set{route.Small: tierModel("small"), route.Mid: tierModel("mid"), route.Frontier: f}
}

// difficulty returns a classifier that rates every step at level (0 trivial … 4 very hard).
func difficulty(level float64) *larptest.MockClassifier {
	return larptest.NewMockClassifier().Score(QuestionDifficulty, level, 0.8)
}

// testRouter is the route hook on its own, for calling prepare and finished directly.
func testRouter(t *testing.T, mode policy.Mode, cls contract.Classifier, tiers route.Set, thresholds map[string]float64) (*router, contract.Session) {
	t.Helper()
	sess := newMemorySession(t)
	return &router{d: Deps{
		Hook: policy.HookRoute, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}, Thresholds: thresholds},
		Classifier: cls, Tiers: tiers, Log: decisionlog.New(sess), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}, sess
}

func userMsg(text string, o contract.Origin) *contract.UserMessage {
	return &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: text}}, Origin: o}
}

// request is a RequestState on the selection sel whose last message is last.
func request(run string, turn int, sel string, msgs ...contract.Message) *contract.RequestState {
	return &contract.RequestState{Turn: turn, RunID: run, Model: tierModel(sel).Info, Thinking: contract.ThinkingMedium, Messages: msgs}
}

func toolResult() *contract.ToolResultMessage {
	return &contract.ToolResultMessage{ToolCallID: "c", ToolName: "echo", Content: contract.Blocks{&contract.TextBlock{Text: "ok"}}}
}

func routedTo(st *contract.RequestState) string {
	if st.Route == nil {
		return ""
	}
	return st.Route.Model
}

func finish(r *router, run string) {
	_, _ = r.finished(context.Background(), &contract.TurnOutcome{TurnInfo: contract.TurnInfo{RunID: run}})
}

// TestRouteReasons: a user request is asked about and routed; a continuation stays on the run's
// model without asking; a request after one that did not finish is a retry and asked again;
// a model outside the tiers is direct and never routed (CORE-107).
func TestRouteReasons(t *testing.T) {
	ctx := context.Background()
	cls := difficulty(4)
	r, sess := testRouter(t, policy.ModeOn, cls, routerTiers(), nil)

	// user: very hard → frontier, with the frontier tier's thinking level.
	st := request("r1", 1, "mid", userMsg("redesign the scheduler", contract.OriginPrompt))
	if err := r.prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	if routedTo(st) != "frontier" || st.Thinking != contract.ThinkingHigh || cls.Calls() != 1 {
		t.Fatalf("user: routed to %q at %s, %d calls", routedTo(st), st.Thinking, cls.Calls())
	}
	finish(r, "r1")

	// continuation: the run's model and level, nothing asked.
	st = request("r1", 2, "mid", userMsg("redesign the scheduler", contract.OriginPrompt), toolResult())
	_ = r.prepare(ctx, st)
	if routedTo(st) != "frontier" || st.Thinking != contract.ThinkingHigh || cls.Calls() != 1 {
		t.Errorf("continuation: routed to %q at %s, %d calls", routedTo(st), st.Thinking, cls.Calls())
	}
	// A note an extension added is a continuation too.
	st = request("r1", 3, "mid", userMsg("a hook's note", contract.OriginExtension))
	finish(r, "r1")
	_ = r.prepare(ctx, st)
	if cls.Calls() != 1 || routedTo(st) != "frontier" {
		t.Errorf("extension note: %d calls, routed to %q", cls.Calls(), routedTo(st))
	}

	// retry: turn 3 never finished, so turn 4 follows a failure; it is asked again, and the
	// classifier is told.
	st = request("r1", 4, "mid", toolResult())
	_ = r.prepare(ctx, st)
	if cls.Calls() != 2 {
		t.Errorf("retry: %d calls", cls.Calls())
	}
	var rs routeStateJSON
	if err := json.Unmarshal(cls.Requests()[1].State, &rs); err != nil || !rs.Retry {
		t.Errorf("retry state %s", cls.Requests()[1].State)
	}

	// direct: a model outside the tiers is not touched.
	st = request("r2", 1, "other", userMsg("hi", contract.OriginPrompt))
	_ = r.prepare(ctx, st)
	if st.Route != nil || st.Thinking != contract.ThinkingMedium || cls.Calls() != 2 {
		t.Errorf("direct: %+v, %d calls", st.Route, cls.Calls())
	}

	ds := escalateDecisions(t, sess)
	if len(ds) != 2 || ds[0].Hook != "route" || ds[0].Action != "route:frontier" || !ds[0].Acted ||
		!strings.Contains(ds[0].Reason, "user request: difficulty 1.00 (very hard)") || ds[1].Subject.Turn != 4 ||
		!strings.Contains(ds[1].Reason, "retry request") {
		t.Errorf("decisions %+v", ds)
	}
	if RouteDirect != "direct" || RouteUser != "user" || RouteContinuation != "continuation" || RouteRetry != "retry" {
		t.Error("route reason names")
	}
}

// TestRouteTiersAndThresholds: the difficulty picks the tier by the policy's thresholds; the
// tier's thinking level applies when it sets one; a route to the selection is no route.
func TestRouteTiersAndThresholds(t *testing.T) {
	for _, c := range []struct {
		level      float64
		thresholds map[string]float64
		want       string // the routed model; "" for the selection
	}{
		{0, nil, "small"},
		{1, nil, ""}, // simple → mid, the selection
		{2, nil, ""},
		{3, nil, "frontier"},
		{2, map[string]float64{ThresholdFrontier: 0.5}, "frontier"},
		{1, map[string]float64{ThresholdMid: 0.3}, "small"},
		{-1, nil, ""}, // a score outside the scale is a failed answer (contract): not routed
		{9, nil, ""},
	} {
		r, _ := testRouter(t, policy.ModeOn, difficulty(c.level), routerTiers(), c.thresholds)
		st := request("r", 1, "mid", userMsg("task", contract.OriginPrompt))
		_ = r.prepare(context.Background(), st)
		if got := routedTo(st); got != c.want {
			t.Errorf("level %v, thresholds %v: routed to %q, want %q", c.level, c.thresholds, got, c.want)
		}
		if want := map[string]contract.ThinkingLevel{"frontier": contract.ThinkingHigh}[c.want]; want == "" && st.Thinking != contract.ThinkingMedium ||
			want != "" && st.Thinking != want {
			t.Errorf("level %v: thinking %s", c.level, st.Thinking)
		}
	}
}

// TestRouteStaysWithinARun: within a run the router only moves up (a later user message on an
// easier step keeps the run's tier); a new run starts afresh.
func TestRouteStaysWithinARun(t *testing.T) {
	ctx := context.Background()
	cls := difficulty(3)
	r, _ := testRouter(t, policy.ModeOn, cls, routerTiers(), nil)
	st := request("r1", 1, "mid", userMsg("hard task", contract.OriginPrompt))
	_ = r.prepare(ctx, st)
	finish(r, "r1")
	cls.Score(QuestionDifficulty, 0, 0.9) // the next steps look trivial
	st = request("r1", 2, "mid", userMsg("also rename x", contract.OriginSteer))
	_ = r.prepare(ctx, st)
	if routedTo(st) != "frontier" {
		t.Errorf("steering message moved down to %q", routedTo(st))
	}
	finish(r, "r1")
	st = request("r2", 1, "mid", userMsg("rename y", contract.OriginPrompt))
	_ = r.prepare(ctx, st)
	if routedTo(st) != "small" {
		t.Errorf("new run: routed to %q", routedTo(st))
	}
	// Moving up within a run is allowed.
	finish(r, "r2")
	cls.Score(QuestionDifficulty, 4, 0.9)
	st = request("r2", 2, "mid", userMsg("now redesign it", contract.OriginFollowUp))
	_ = r.prepare(ctx, st)
	if routedTo(st) != "frontier" {
		t.Errorf("moving up within a run: %q", routedTo(st))
	}
}

// TestRouteRespectsEscalation: a session on the frontier tier, where CORE-106 leaves it, is never
// routed down, and nothing is asked; nor when the tiers name one model only.
func TestRouteRespectsEscalation(t *testing.T) {
	cls := difficulty(0)
	r, _ := testRouter(t, policy.ModeOn, cls, routerTiers(), nil)
	st := request("r", 1, "frontier", userMsg("trivial", contract.OriginPrompt))
	_ = r.prepare(context.Background(), st)
	if st.Route != nil || cls.Calls() != 0 || st.Thinking != contract.ThinkingHigh {
		t.Errorf("on the frontier: %+v, %d calls, thinking %s (want the tier's)", st.Route, cls.Calls(), st.Thinking)
	}
	// In shadow mode the level is not changed either.
	r, _ = testRouter(t, policy.ModeShadow, cls, routerTiers(), nil)
	st = request("r", 1, "frontier", userMsg("trivial", contract.OriginPrompt))
	_ = r.prepare(context.Background(), st)
	if st.Thinking != contract.ThinkingMedium {
		t.Errorf("shadow on the frontier: thinking %s", st.Thinking)
	}
	r, _ = testRouter(t, policy.ModeOn, cls, route.Set{}, nil) // every tier is the session's model
	st = request("r", 1, "mid", userMsg("trivial", contract.OriginPrompt))
	_ = r.prepare(context.Background(), st)
	if st.Route != nil || cls.Calls() != 0 {
		t.Errorf("no tiers: %+v, %d calls", st.Route, cls.Calls())
	}
}

// TestRouteShadowAndFailures: in shadow mode a route is recorded, not applied; a classifier that
// fails or skips the question leaves the request where it was going.
func TestRouteShadowAndFailures(t *testing.T) {
	ctx := context.Background()
	r, sess := testRouter(t, policy.ModeShadow, difficulty(4), routerTiers(), nil)
	st := request("r", 1, "mid", userMsg("hard", contract.OriginPrompt))
	_ = r.prepare(ctx, st)
	finish(r, "r")
	st2 := request("r", 2, "mid", toolResult())
	_ = r.prepare(ctx, st2)
	if st.Route != nil || st.Thinking != contract.ThinkingMedium || st2.Route != nil {
		t.Errorf("shadow routed: %+v %+v", st.Route, st2.Route)
	}
	if ds := escalateDecisions(t, sess); len(ds) != 1 || ds[0].Action != "route:frontier" || ds[0].Acted {
		t.Errorf("shadow decisions %+v", ds)
	}

	for name, cls := range map[string]*larptest.MockClassifier{
		"down":       larptest.NewMockClassifier().WithError(errors.New("backend down")),
		"no answer":  larptest.NewMockClassifier().Bool("other", 0.5).Uncalibrated(true),
		"wrong type": larptest.NewMockClassifier().Bool(QuestionDifficulty, 0.5),
	} {
		r, sess := testRouter(t, policy.ModeOn, cls, routerTiers(), nil)
		// The run was routed to the frontier by its first request; a failed later decision keeps it there.
		r.run = runRoute{id: "r", tier: route.Frontier, model: routerTiers()[route.Frontier], thinking: contract.ThinkingHigh, routed: true}
		st := request("r", 2, "mid", userMsg("more", contract.OriginSteer))
		_ = r.prepare(ctx, st)
		ds := escalateDecisions(t, sess)
		if routedTo(st) != "frontier" || len(ds) != 1 || ds[0].Action != "stay" || ds[0].Error == "" {
			t.Errorf("%s: routed to %q, decisions %+v", name, routedTo(st), ds)
		}
	}
}

// TestRouterInAnAgent: through the agent, a hard first request goes to the frontier tier, the
// continuation after its tool call stays there, the session records both model changes, and
// the next run on an easy step goes to the small tier.
func TestRouterInAnAgent(t *testing.T) {
	resetEscalateProviders()
	cls := difficulty(4)
	layer := Extension(Options{
		Policy: policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{
			policy.HookRoute: {Mode: policy.ModeOn, Tiers: []string{"mock"}},
		}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		Tiers:       routerTiers(),
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	sess := newMemorySession(t)
	a, err := agent.New(agent.Options{Provider: frontierProvider("mid"), Tools: reg, Session: sess, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)

	_, res := prompt(t, a, "more work") // the frontier calls echo, then answers
	if res.Turns != 2 || res.FinalMessage.Model != "frontier" || frontierProvider("frontier").Calls() != 2 || frontierProvider("mid").Calls() != 0 {
		t.Fatalf("hard run: %d turns, last on %s; frontier %d calls", res.Turns, res.FinalMessage.Model, frontierProvider("frontier").Calls())
	}
	if cls.Calls() != 1 || a.State().Model.ID != "mid" {
		t.Errorf("%d classifier calls; selection %s", cls.Calls(), a.State().Model.ID)
	}
	cls.Score(QuestionDifficulty, 0, 0.9)
	if _, res = prompt(t, a, "hi"); res.FinalMessage.Model != "small" {
		t.Errorf("easy run on %s", res.FinalMessage.Model)
	}
	if got := modelChanges(sess); len(got) < 3 || got[len(got)-2] != "frontier" || got[len(got)-1] != "small" {
		t.Errorf("model changes %v", got)
	}
}

// TestRouteState: the difficulty question sees the user's latest messages and the reply before
// them, cut.
func TestRouteState(t *testing.T) {
	msgs := contract.Messages{
		userMsg("old", contract.OriginPrompt),
		&contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: strings.Repeat("r", routeMaxReply+50)}}},
		toolResult(),
		userMsg("first", contract.OriginPrompt),
		userMsg("second", contract.OriginSteer),
	}
	var st routeStateJSON
	if err := json.Unmarshal(routeState(msgs, RouteUser), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Request) != 2 || st.Request[0] != "first" || st.Request[1] != "second" || st.Retry ||
		!strings.HasSuffix(st.PreviousReply, "…") || len(st.PreviousReply) > routeMaxReply+len("…") {
		t.Errorf("state %+v", st)
	}
	if err := json.Unmarshal(routeState(contract.Messages{toolResult()}, RouteRetry), &st); err != nil || len(st.Request) != 0 || !st.Retry {
		t.Errorf("no request: %+v %v", st, err)
	}
	if levelName(0) != "trivial" || levelName(3.6) != "very hard" || levelName(-2) != "trivial" {
		t.Error("levelName")
	}
}

// TestRouterAndEscalationTogether: the router sends an easy step to the small tier; the escalate
// hook flags the result and switches the session to the frontier tier; from then on the router
// leaves it there, in this run and the next.
func TestRouterAndEscalationTogether(t *testing.T) {
	resetEscalateProviders()
	route := difficulty(0)
	check := larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 0).Bool(QuestionUnrequestedChanges, 0).Bool(QuestionFalseSuccess, 0.9)
	layer := Extension(Options{
		Policy: policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{
			policy.HookRoute:    {Mode: policy.ModeOn, Tiers: []string{"router"}},
			policy.HookEscalate: {Mode: policy.ModeOn, Tiers: []string{"checker"}},
		}},
		Backends: map[string]classify.BackendConfig{
			"router":  {Type: classify.TypeChat, Provider: "mock", Model: "router"},
			"checker": {Type: classify.TypeChat, Provider: "mock", Model: "checker"},
		},
		Tiers: routerTiers(),
		OpenBackend: func(c classify.BackendConfig) (contract.Classifier, error) {
			if c.Model == "router" {
				return route, nil
			}
			return check, nil
		},
	})
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	sess := newMemorySession(t)
	a, err := agent.New(agent.Options{Provider: frontierProvider("mid"), Tools: reg, Session: sess, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)

	// small calls echo; the check of that turn is flagged, so the rest of the run is on the frontier.
	_, res := prompt(t, a, "more work")
	if a.State().Model.ID != "frontier" || res.FinalMessage.Model != "frontier" || frontierProvider("small").Calls() != 1 {
		t.Fatalf("selection %s, last answer on %s, small %d calls", a.State().Model.ID, res.FinalMessage.Model, frontierProvider("small").Calls())
	}
	routeCalls := route.Calls()
	if _, res = prompt(t, a, "hi"); res.FinalMessage.Model != "frontier" || route.Calls() != routeCalls {
		t.Errorf("after escalation: answered on %s, router asked %d more times", res.FinalMessage.Model, route.Calls()-routeCalls)
	}
}

// emptyClassifier answers nothing, as a broken backend might.
type emptyClassifier struct{}

func (emptyClassifier) Classify(context.Context, *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	return &contract.ClassifyResult{Answers: contract.Answers{}}, nil
}

func TestRouteWithoutAnAnswer(t *testing.T) {
	r, sess := testRouter(t, policy.ModeOn, emptyClassifier{}, routerTiers(), nil)
	st := request("r", 1, "mid", userMsg("task", contract.OriginPrompt))
	if err := r.prepare(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	ds := escalateDecisions(t, sess)
	if st.Route != nil || len(ds) != 1 || ds[0].Action != "stay" || !strings.Contains(ds[0].Error, "did not answer") {
		t.Errorf("route %+v, decisions %+v", st.Route, ds)
	}
}
