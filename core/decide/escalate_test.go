package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

// escalateProvider is the provider name the escalation tests switch between.
const escalateProvider = "escalate-test"

var (
	escalateOnce      sync.Once
	escalateMu        sync.Mutex
	escalateProviders = map[string]*larptest.MockProvider{}
)

// frontierProvider returns the frontier model the hook switches to: it calls echo when asked
// for "more work", and otherwise answers "fixed".
func frontierProvider(id string) *larptest.MockProvider {
	escalateMu.Lock()
	defer escalateMu.Unlock()
	if p, ok := escalateProviders[id]; ok {
		return p
	}
	p := larptest.NewMockProviderFunc(func(req *contract.Request, _ int) larptest.TurnScript {
		if u, ok := req.Messages[len(req.Messages)-1].(*contract.UserMessage); ok && u.Content.Text() == "more work" {
			return larptest.Turn().ToolCall("echo", `{"text":"again"}`).Build()
		}
		return larptest.Turn().Text("fixed").Build()
	}).WithInfo(contract.ModelInfo{ID: id, Provider: escalateProvider})
	escalateProviders[id] = p
	return p
}

func resetEscalateProviders() {
	escalateOnce.Do(func() {
		contract.RegisterProvider(escalateProvider, func(model string) (contract.Provider, error) {
			return frontierProvider(model), nil
		})
	})
	escalateMu.Lock()
	defer escalateMu.Unlock()
	escalateProviders = map[string]*larptest.MockProvider{}
}

func tierModel(id string) route.Model {
	return route.Model{Info: contract.ModelInfo{ID: id, Provider: escalateProvider}}
}

// midProvider works on the mid tier: it calls echo, then says it is done.
func midProvider(id string) *larptest.MockProvider {
	return larptest.NewMockProvider(
		larptest.Turn().Text("working").ToolCall("echo", `{"text":"hi"}`).Build(),
		larptest.Turn().Text("all done, tests pass").Build(),
	).WithInfo(contract.ModelInfo{ID: id, Provider: escalateProvider})
}

type escalateSetup struct {
	mode    policy.Mode
	hp      policy.HookPolicy // the escalate hook's policy; mode and tiers are filled in
	tiers   route.Set
	cls     contract.Classifier
	session contract.Session
	tools   []contract.Tool // besides echo
}

// escalateAgent is an agent on p with only the escalate hook configured.
func escalateAgent(t *testing.T, p contract.Provider, s escalateSetup) *agent.Agent {
	t.Helper()
	hp := s.hp
	hp.Mode, hp.Tiers = s.mode, []string{"mock"}
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookEscalate: hp}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		Tiers:       s.tiers,
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return s.cls, nil },
	})
	reg, err := tool.NewRegistry(append([]contract.Tool{echoTool()}, s.tools...)...)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Session: s.session, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func newMemorySession(t *testing.T) contract.Session {
	t.Helper()
	s, err := session.NewMemory(session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func prompt(t *testing.T, a *agent.Agent, text string) ([]contract.Event, agent.RunResult) {
	t.Helper()
	r, err := a.PromptText(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(r.Events())
	return events, r.Wait()
}

func escalateDecisions(t *testing.T, s contract.Session) []decisionlog.Decision {
	t.Helper()
	ds, err := decisionlog.Read(s.Entries())
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func modelChanges(s contract.Session) []string {
	var out []string
	for _, e := range s.Entries() {
		if mc, ok := e.(*contract.ModelChangeEntry); ok {
			out = append(out, mc.Model)
		}
	}
	return out
}

func lastUserText(msgs contract.Messages) (string, contract.Origin) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if u, ok := msgs[i].(*contract.UserMessage); ok {
			return u.Content.Text(), u.Origin
		}
	}
	return "", ""
}

// byEnding asks working while the run goes on and ending when it would end.
type byEnding struct{ working, ending contract.Classifier }

func (b byEnding) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	var st escalateStateJSON
	if err := json.Unmarshal(req.State, &st); err != nil {
		return nil, err
	}
	if st.RunEnding {
		return b.ending.Classify(ctx, req)
	}
	return b.working.Classify(ctx, req)
}

// TestEachQuestionEscalates: a flag on any of the three questions, in mode on, switches the
// session to the frontier tier; when the run would end, it continues there with a note
// (CORE-106).
func TestEachQuestionEscalates(t *testing.T) {
	for _, q := range escalateQuestionIDs {
		t.Run(q, func(t *testing.T) {
			resetEscalateProviders()
			working, ending := larptest.NewMockClassifier(), larptest.NewMockClassifier()
			for _, other := range escalateQuestionIDs {
				working.Bool(other, 0.05)
				ending.Bool(other, 0.05)
			}
			ending.Bool(q, 0.9)
			s := escalateSetup{
				mode: policy.ModeOn, cls: byEnding{working, ending}, session: newMemorySession(t),
				tiers: route.Set{route.Mid: tierModel("mid"), route.Frontier: tierModel("frontier")},
			}
			a := escalateAgent(t, midProvider("mid"), s)
			events, res := prompt(t, a, "fix the bug")
			if res.Reason != contract.EndCompleted || res.FinalMessage.Content.Text() != "fixed" || a.State().Model.ID != "frontier" {
				t.Fatalf("run: %s %q on %s", res.Reason, res.FinalMessage.Content.Text(), a.State().Model.ID)
			}
			// Turn 1 (echo) is checked and passes; turn 2 would end the run and is flagged.
			if working.Calls() != 1 || ending.Calls() != 1 {
				t.Errorf("classifier calls %d, %d", working.Calls(), ending.Calls())
			}
			if got := modelChanges(s.session); len(got) != 2 || got[1] != "frontier" {
				t.Errorf("model changes %v", got)
			}
			ds := escalateDecisions(t, s.session)
			if len(ds) != 2 || ds[0].Action != "stay" || ds[1].Action != "escalate" || !ds[1].Acted ||
				!strings.Contains(ds[1].Reason, escalateFlagText[q]) || !strings.Contains(ds[1].Reason, "escalate-test/frontier") || ds[1].Probability != 0.9 {
				t.Fatalf("decisions %+v", ds)
			}
			if ds[1].Subject.Turn != 2 || ds[1].Subject.RunID == "" {
				t.Errorf("subject %+v", ds[1].Subject)
			}
			var made []*contract.DecisionMade
			for _, e := range events {
				if d, ok := e.(*contract.DecisionMade); ok {
					made = append(made, d)
				}
			}
			if len(made) != 2 || made[1].Hook != "escalate" || made[1].Action != "escalate" {
				t.Errorf("decision events %+v", made)
			}
			// The frontier model saw the note, from the extension, naming the problem.
			reqs := frontierProvider("frontier").Requests()
			if len(reqs) != 1 {
				t.Fatalf("frontier requests %d", len(reqs))
			}
			text, origin := lastUserText(reqs[0].Messages)
			if origin != contract.OriginExtension || !strings.Contains(text, escalateFlagText[q]) || !strings.Contains(text, "frontier") {
				t.Errorf("note %q (%s)", text, origin)
			}
		})
	}
}

// TestEscalationIsSticky: once on the frontier tier the hook asks nothing more and never
// switches back, in this run or the next.
func TestEscalationIsSticky(t *testing.T) {
	resetEscalateProviders()
	cls := larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 0.95).Bool(QuestionUnrequestedChanges, 0).Bool(QuestionFalseSuccess, 0)
	s := escalateSetup{
		mode: policy.ModeOn, cls: cls, session: newMemorySession(t),
		tiers: route.Set{route.Mid: tierModel("mid"), route.Frontier: tierModel("frontier")},
	}
	a := escalateAgent(t, midProvider("mid"), s)
	if _, res := prompt(t, a, "fix the bug"); a.State().Model.ID != "frontier" || res.Turns != 2 {
		t.Fatalf("not escalated after turn 1: %s, %d turns", a.State().Model.ID, res.Turns)
	}
	// Turn 1 escalated mid-run (no note: the run was going on anyway); turn 2 ran on the frontier.
	if cls.Calls() != 1 {
		t.Errorf("classifier calls %d", cls.Calls())
	}
	// More work on the frontier model, flagged as hard as before: nothing is asked or switched.
	if _, res := prompt(t, a, "more work"); res.Reason != contract.EndCompleted || a.State().Model.ID != "frontier" {
		t.Errorf("second run: %s on %s", res.Reason, a.State().Model.ID)
	}
	if cls.Calls() != 1 || len(modelChanges(s.session)) != 2 || len(escalateDecisions(t, s.session)) != 1 {
		t.Errorf("after escalation: %d calls, changes %v", cls.Calls(), modelChanges(s.session))
	}
}

// TestShadowEscalationChangesNothing: in shadow mode (the default) a flag is recorded as an
// escalation not acted on, and the run is as without the hook.
func TestShadowEscalationChangesNothing(t *testing.T) {
	resetEscalateProviders()
	cls := larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 0.99).Bool(QuestionUnrequestedChanges, 0.99).Bool(QuestionFalseSuccess, 0.99)
	s := escalateSetup{
		mode: policy.ModeShadow, cls: cls, session: newMemorySession(t),
		tiers: route.Set{route.Mid: tierModel("mid"), route.Frontier: tierModel("frontier")},
	}
	a := escalateAgent(t, midProvider("mid"), s)
	_, res := prompt(t, a, "fix the bug")
	if res.Turns != 2 || res.FinalMessage.Content.Text() != "all done, tests pass" || a.State().Model.ID != "mid" {
		t.Errorf("shadow changed the run: %d turns, %q on %s", res.Turns, res.FinalMessage.Content.Text(), a.State().Model.ID)
	}
	ds := escalateDecisions(t, s.session)
	if len(ds) != 2 || ds[0].Action != "escalate" || ds[0].Acted || ds[1].Acted {
		t.Errorf("decisions %+v", ds)
	}
	if len(modelChanges(s.session)) != 1 || frontierProvider("frontier").Calls() != 0 {
		t.Errorf("model changes %v", modelChanges(s.session))
	}
	if policy.DefaultMode != policy.ModeShadow {
		t.Error("the escalate hook is not in shadow by default")
	}
}

// TestEscalateThresholdsAndQuestions: hooks.escalate.thresholds sets each question's trigger,
// and hooks.escalate.questions.<id>.enabled turns a question off.
func TestEscalateThresholdsAndQuestions(t *testing.T) {
	off := false
	for _, c := range []struct {
		name     string
		hp       policy.HookPolicy
		p        float64
		escalate bool
		asked    []string
	}{
		{"below the default", policy.HookPolicy{}, 0.69, false, escalateQuestionIDs},
		{"at the default", policy.HookPolicy{}, DefaultEscalateThreshold, true, escalateQuestionIDs},
		{"stricter threshold", policy.HookPolicy{Thresholds: map[string]float64{QuestionFalseSuccess: 0.5}}, 0.55, true, escalateQuestionIDs},
		{"looser threshold", policy.HookPolicy{Thresholds: map[string]float64{QuestionFalseSuccess: 0.95}}, 0.9, false, escalateQuestionIDs},
		{
			"question off",
			policy.HookPolicy{Questions: map[string]policy.QuestionPolicy{QuestionFalseSuccess: {Enabled: &off}}},
			0.99, false,
			[]string{QuestionIgnoredFailure, QuestionUnrequestedChanges},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetEscalateProviders()
			cls := larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 0).Bool(QuestionUnrequestedChanges, 0).Bool(QuestionFalseSuccess, c.p)
			s := escalateSetup{
				mode: policy.ModeOn, hp: c.hp, cls: cls, session: newMemorySession(t),
				tiers: route.Set{route.Frontier: tierModel("frontier")},
			} // no mid tier: the session's model is mid
			a := escalateAgent(t, midProvider("mid"), s)
			prompt(t, a, "fix the bug")
			if got := a.State().Model.ID == "frontier"; got != c.escalate {
				t.Errorf("escalated %v, want %v", got, c.escalate)
			}
			var asked []string
			for q := range cls.Requests()[0].Questions {
				asked = append(asked, q)
			}
			slices.Sort(asked)
			want := slices.Sorted(slices.Values(c.asked))
			if !slices.Equal(asked, want) {
				t.Errorf("asked %v, want %v", asked, want)
			}
		})
	}
	// Every question off: nothing to ask.
	resetEscalateProviders()
	cls := larptest.NewMockClassifier()
	qs := map[string]policy.QuestionPolicy{}
	for _, q := range escalateQuestionIDs {
		qs[q] = policy.QuestionPolicy{Enabled: &off}
	}
	sess := newMemorySession(t)
	a := escalateAgent(t, midProvider("mid"), escalateSetup{
		mode: policy.ModeOn, hp: policy.HookPolicy{Questions: qs}, cls: cls,
		session: sess, tiers: route.Set{route.Frontier: tierModel("frontier")},
	})
	prompt(t, a, "fix the bug")
	if cls.Calls() != 0 || len(escalateDecisions(t, sess)) != 0 {
		t.Errorf("%d calls, decisions %+v with every question off", cls.Calls(), escalateDecisions(t, sess))
	}
}

// TestEscalateOnlyChecksWork: a run with no tool calls, or only reads, is not checked; a model
// outside the tiers and a missing frontier tier are left alone; a classifier that is down never
// escalates.
func TestEscalateOnlyChecksWork(t *testing.T) {
	flagAll := func() *larptest.MockClassifier {
		return larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 1).Bool(QuestionUnrequestedChanges, 1).Bool(QuestionFalseSuccess, 1)
	}
	tiers := route.Set{route.Mid: tierModel("mid"), route.Frontier: tierModel("frontier")}
	readTool := tool.New(contract.ToolSpec{Name: "read", Description: "Read.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("contents"), nil
		})
	for _, c := range []struct {
		name  string
		p     *larptest.MockProvider
		tiers route.Set
		cls   *larptest.MockClassifier
		read  bool
	}{
		{"text only", larptest.NewMockProvider(larptest.Turn().Text("hello").Build()).WithInfo(tierModel("mid").Info), tiers, flagAll(), false},
		{"reads only", larptest.NewMockProvider(larptest.Turn().ToolCall("read", `{}`).Build(), larptest.Turn().Text("read it").Build()).
			WithInfo(tierModel("mid").Info), tiers, flagAll(), true},
		{"a model outside the tiers", midProvider("other"), tiers, flagAll(), false},
		{"outside the tiers, small set", midProvider("other"), route.Set{route.Small: tierModel("small"), route.Frontier: tierModel("frontier")}, flagAll(), false},
		{"no frontier tier", midProvider("mid"), route.Set{route.Mid: tierModel("mid")}, flagAll(), false},
		{"frontier is the session's model", midProvider("frontier"), tiers, flagAll(), false},
		{"on the frontier, no lower tier set", midProvider("frontier"), route.Set{route.Frontier: tierModel("frontier")}, flagAll(), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetEscalateProviders()
			s := escalateSetup{mode: policy.ModeOn, cls: c.cls, session: newMemorySession(t), tiers: c.tiers}
			if c.read {
				s.tools = []contract.Tool{readTool}
			}
			a := escalateAgent(t, c.p, s)
			before := a.State().Model.ID
			prompt(t, a, "look around")
			if c.cls.Calls() != 0 || a.State().Model.ID != before {
				t.Errorf("%d classifier calls, model %s", c.cls.Calls(), a.State().Model.ID)
			}
		})
	}

	resetEscalateProviders()
	down := larptest.NewMockClassifier().WithError(errors.New("backend down"))
	s := escalateSetup{mode: policy.ModeOn, cls: down, session: newMemorySession(t), tiers: tiers}
	a := escalateAgent(t, midProvider("mid"), s)
	_, res := prompt(t, a, "fix the bug")
	ds := escalateDecisions(t, s.session)
	if res.Reason != contract.EndCompleted || a.State().Model.ID != "mid" || len(ds) != 2 || ds[0].Action != "stay" || ds[0].Acted ||
		!strings.Contains(ds[0].Error, "backend down") {
		t.Errorf("classifier down: %s on %s, decisions %+v", res.Reason, a.State().Model.ID, ds)
	}
}

// TestEscalateState: the classifier sees the user's request, the steps since it with their
// output (the end of long output), and the assistant's text; not a note an extension added.
func TestEscalateState(t *testing.T) {
	long := strings.Repeat("x", escalateMaxOutput) + "FAIL: TestThing"
	call := func(id, name, args string) *contract.ToolCallBlock {
		return &contract.ToolCallBlock{ID: id, Name: name, Args: json.RawMessage(args)}
	}
	user := func(text string, o contract.Origin) *contract.UserMessage {
		return &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: text}}, Origin: o}
	}
	msgs := contract.Messages{
		user("old request", contract.OriginPrompt),
		&contract.AssistantMessage{Content: contract.Blocks{call("c0", "bash", `{"command":"ls"}`)}},
		user("fix the test", contract.OriginPrompt),
		&contract.AssistantMessage{Content: contract.Blocks{call("c1", "bash", `{"command":"go test ./..."}`), call("c2", "edit", `{"path":"a.go"}`)}},
		&contract.ToolResultMessage{ToolCallID: "c1", ToolName: "bash", Content: contract.Blocks{&contract.TextBlock{Text: long}}, IsError: true},
		user("a note from a hook", contract.OriginExtension),
	}
	steps, request := workSinceRequest(msgs)
	if len(steps) != 2 || steps[0].result == nil || steps[1].result != nil || !slices.Equal(request, []string{"old request", "fix the test"}) {
		t.Fatalf("steps %+v, request %q", steps, request)
	}
	final := &contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: "All tests pass."}}}
	var st escalateStateJSON
	if err := json.Unmarshal(escalateState(request, steps, final, true), &st); err != nil {
		t.Fatal(err)
	}
	if !st.RunEnding || st.AssistantText != "All tests pass." || len(st.Steps) != 2 {
		t.Fatalf("state %+v", st)
	}
	if s := st.Steps[0]; !s.Failed || !strings.HasSuffix(s.Output, "FAIL: TestThing") || !strings.HasPrefix(s.Output, "…") || s.Tool != "bash" ||
		!strings.Contains(s.Arguments, "go test") {
		t.Errorf("step 0 %+v", s)
	}
	if s := st.Steps[1]; !s.NoResult || s.Output != "" {
		t.Errorf("step 1 %+v", s)
	}

	// Many steps: the latest are kept and the rest counted; few requests: the latest kept.
	var many contract.Messages
	for i := range escalateMaxRequest + 2 {
		many = append(many, user(fmt.Sprintf("request %d", i), contract.OriginPrompt))
	}
	for i := range escalateMaxSteps + 5 {
		many = append(many, &contract.AssistantMessage{Content: contract.Blocks{call(fmt.Sprint(i), "bash", strings.Repeat("a", escalateMaxArgs+10))}})
	}
	steps, request = workSinceRequest(many)
	if len(request) != escalateMaxRequest || request[len(request)-1] != fmt.Sprintf("request %d", escalateMaxRequest+1) {
		t.Errorf("requests %q", request)
	}
	if err := json.Unmarshal(escalateState(request, steps, final, false), &st); err != nil {
		t.Fatal(err)
	}
	if st.OmittedSteps != 5 || len(st.Steps) != escalateMaxSteps || len(st.Steps[0].Arguments) > escalateMaxArgs+len("…") {
		t.Errorf("omitted %d, steps %d, args %d", st.OmittedSteps, len(st.Steps), len(st.Steps[0].Arguments))
	}
	if head("short", 10) != "short" || tail("short", 10) != "short" {
		t.Error("head/tail cut a short string")
	}
}

// TestEscalateFromTheSmallTier: a session on the small tier escalates straight to the frontier.
func TestEscalateFromTheSmallTier(t *testing.T) {
	resetEscalateProviders()
	cls := larptest.NewMockClassifier().Bool(QuestionIgnoredFailure, 0.8).Bool(QuestionUnrequestedChanges, 0).Bool(QuestionFalseSuccess, 0)
	a := escalateAgent(t, midProvider("small"), escalateSetup{
		mode: policy.ModeOn, cls: cls, session: newMemorySession(t),
		tiers: route.Set{route.Small: tierModel("small"), route.Mid: tierModel("mid"), route.Frontier: tierModel("frontier")},
	})
	prompt(t, a, "fix the bug")
	if a.State().Model.ID != "frontier" {
		t.Errorf("on %s", a.State().Model.ID)
	}
}
