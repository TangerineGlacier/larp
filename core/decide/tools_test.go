package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// hidden is a deferred tool; shown is an active one.
func fakeTool(name, description string, deferred bool) contract.Tool {
	spec := contract.ToolSpec{Name: name, Description: description, InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
	if deferred {
		spec.Exposure = contract.ExposureDeferred
	}
	return tool.New(spec, func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("ran " + name), nil
	})
}

func toolRegistry(t *testing.T, tools ...contract.Tool) *tool.Registry {
	t.Helper()
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// fourHidden: an active read tool and four hidden ones.
func fourHidden(t *testing.T) *tool.Registry {
	return toolRegistry(t,
		fakeTool("read", "Read a file.", false),
		fakeTool("mcp__gh__list_issues", "List the issues of a repository.", true),
		fakeTool("mcp__gh__create_pr", "Open a pull request.", true),
		fakeTool("mcp__db__query", "Run a SQL query against the database.", true),
		fakeTool("mcp__mail__send", "Send an email.", true),
	)
}

func testShortlist(t *testing.T, mode policy.Mode, cls contract.Classifier, reg contract.ToolRegistry, thresholds map[string]float64) (*shortlist, contract.Session) {
	t.Helper()
	sess := newMemorySession(t)
	return &shortlist{tools: reg, d: Deps{
		Hook: policy.HookTools, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}, Thresholds: thresholds},
		Classifier: cls, Log: decisionlog.New(sess), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}, sess
}

// userRequest is a request whose last message is the user's prompt, declaring active.
func userRequest(text string, active ...string) *contract.RequestState {
	return &contract.RequestState{Turn: 1, RunID: "r1", ActiveTools: active, Messages: contract.Messages{userMsg(text, contract.OriginPrompt)}}
}

func lastDecision(t *testing.T, sess contract.Session) decisionlog.Decision {
	t.Helper()
	ds := decisions(t, sess)
	if len(ds) == 0 {
		t.Fatal("no decision recorded")
	}
	return ds[len(ds)-1]
}

// Above three candidates each is a Bool question. Sure answers decide; an unsure one is decided
// by the tool_search ranking of the user's request.
func TestShortlistAsksPerToolAndFallsBackToRanking(t *testing.T) {
	cls := larptest.NewMockClassifier().
		Bool(QuestionToolPrefix+"mcp__gh__list_issues", 0.9). // sure yes
		Bool(QuestionToolPrefix+"mcp__gh__create_pr", 0.1).   // sure no
		Bool(QuestionToolPrefix+"mcp__db__query", 0.5).       // unsure; the ranking finds it
		Bool(QuestionToolPrefix+"mcp__mail__send", 0.6)       // unsure; the ranking does not
	s, sess := testShortlist(t, policy.ModeOn, cls, fourHidden(t), nil)
	st := userRequest("list the open issues and run a SQL query on the database", "read")
	if err := s.prepare(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.ActiveTools, []string{"read", "mcp__gh__list_issues", "mcp__db__query"}) {
		t.Errorf("active %q", st.ActiveTools)
	}
	req := cls.Requests()[0]
	if len(req.Questions) != 4 {
		t.Errorf("%d questions", len(req.Questions))
	}
	q, _ := req.Questions[QuestionToolPrefix+"mcp__db__query"].(*contract.BoolQuestion)
	if q == nil || !strings.Contains(q.Instructions, "Run a SQL query against the database.") {
		t.Errorf("question %+v", q)
	}
	if !strings.Contains(string(req.State), "list the open issues") {
		t.Errorf("state %s", req.State)
	}
	d := lastDecision(t, sess)
	if d.Hook != "tools" || !d.Acted || d.Action != "shortlist" || d.Classification == nil {
		t.Errorf("decision %+v", d.Record)
	}
	for _, want := range []string{"chose mcp__gh__list_issues, mcp__db__query", "dropped mcp__gh__create_pr, mcp__mail__send", "by ranking mcp__db__query"} {
		if !strings.Contains(d.Reason, want) {
			t.Errorf("reason %q lacks %q", d.Reason, want)
		}
	}
}

// In shadow mode (the default) the hook decides and records, and changes nothing.
func TestShortlistShadowChangesNothing(t *testing.T) {
	cls := larptest.NewMockClassifier()
	for _, n := range []string{"mcp__gh__list_issues", "mcp__gh__create_pr", "mcp__db__query", "mcp__mail__send"} {
		cls.Bool(QuestionToolPrefix+n, 0.95)
	}
	s, sess := testShortlist(t, policy.ModeShadow, cls, fourHidden(t), nil)
	st := userRequest("anything", "read")
	_ = s.prepare(context.Background(), st)
	if !slices.Equal(st.ActiveTools, []string{"read"}) {
		t.Errorf("active %q", st.ActiveTools)
	}
	if d := lastDecision(t, sess); d.Acted || !strings.Contains(d.Reason, "chose mcp__gh__list_issues, mcp__gh__create_pr, mcp__db__query, mcp__mail__send") {
		t.Errorf("decision %+v", d.Record)
	}
}

// Up to three candidates are one Choice question with a "none" option.
func TestShortlistChoiceForSmallSets(t *testing.T) {
	two := func() *tool.Registry {
		return toolRegistry(t, fakeTool("mcp__gh__list_issues", "List the issues of a repository.", true), fakeTool("mcp__db__query", "Run a SQL query.", true))
	}
	for _, c := range []struct {
		name, choice string
		confidence   float64
		request      string
		want         []string
	}{
		{"sure pick", "mcp__db__query", 0.9, "anything", []string{"mcp__db__query"}},
		{"sure none", ChoiceNone, 0.9, "list issues", nil},
		{"unsure: ranking", ChoiceNone, 0.5, "list the issues", []string{"mcp__gh__list_issues"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cls := larptest.NewMockClassifier().Choice(QuestionToolChoice, c.choice, c.confidence)
			s, _ := testShortlist(t, policy.ModeOn, cls, two(), nil)
			st := userRequest(c.request)
			_ = s.prepare(context.Background(), st)
			if !slices.Equal(st.ActiveTools, c.want) {
				t.Errorf("active %q, want %q", st.ActiveTools, c.want)
			}
			q, _ := cls.Requests()[0].Questions[QuestionToolChoice].(*contract.ChoiceQuestion)
			if q == nil || len(q.Criteria) != 3 || q.Criteria[ChoiceNone] == "" || q.Criteria["mcp__db__query"] != "Run a SQL query." {
				t.Errorf("question %+v", q)
			}
		})
	}
}

// A backend that is down is no confidence: the ranking alone decides, and the error is recorded.
func TestShortlistDownBackendUsesTheRanking(t *testing.T) {
	cls := larptest.NewMockClassifier().WithError(errors.New("backend down"))
	s, sess := testShortlist(t, policy.ModeOn, cls, fourHidden(t), nil)
	st := userRequest("send an email to the team", "read")
	_ = s.prepare(context.Background(), st)
	if !slices.Equal(st.ActiveTools, []string{"read", "mcp__mail__send"}) {
		t.Errorf("active %q", st.ActiveTools)
	}
	if d := lastDecision(t, sess); !strings.Contains(d.Error, "backend down") || !strings.Contains(d.Reason, "by ranking mcp__mail__send") {
		t.Errorf("decision %+v", d.Record)
	}
}

// The "sure" threshold moves the line between sure and unsure answers.
func TestShortlistSureThreshold(t *testing.T) {
	cls := larptest.NewMockClassifier()
	for _, n := range []string{"mcp__gh__list_issues", "mcp__gh__create_pr", "mcp__db__query", "mcp__mail__send"} {
		cls.Bool(QuestionToolPrefix+n, 0.65)
	}
	s, _ := testShortlist(t, policy.ModeOn, cls, fourHidden(t), map[string]float64{ThresholdToolSure: 0.6})
	st := userRequest("nothing that ranks")
	_ = s.prepare(context.Background(), st)
	if len(st.ActiveTools) != 4 {
		t.Errorf("active %q", st.ActiveTools)
	}
}

// Only user requests are judged: a continuation keeps the run's tools without asking. Nothing to
// choose from means nothing is asked or recorded.
func TestShortlistOnlyJudgesUserRequestsWithCandidates(t *testing.T) {
	cls := larptest.NewMockClassifier()
	s, sess := testShortlist(t, policy.ModeOn, cls, fourHidden(t), nil)
	cont := userRequest("go", "read")
	cont.Messages = append(cont.Messages, toolResult())
	_ = s.prepare(context.Background(), cont)

	none, sess2 := testShortlist(t, policy.ModeOn, cls, toolRegistry(t, fakeTool("read", "Read.", false)), nil)
	_ = none.prepare(context.Background(), userRequest("go", "read"))
	if cls.Calls() != 0 || len(decisions(t, sess)) != 0 || len(decisions(t, sess2)) != 0 {
		t.Errorf("%d calls", cls.Calls())
	}
}

// Tools already declared are not asked about again, and active tools are never removed.
func TestShortlistOnlyAdds(t *testing.T) {
	cls := larptest.NewMockClassifier().
		Bool(QuestionToolPrefix+"mcp__gh__create_pr", 0.05).
		Bool(QuestionToolPrefix+"mcp__db__query", 0.05).
		Bool(QuestionToolPrefix+"mcp__mail__send", 0.05)
	s, _ := testShortlist(t, policy.ModeOn, cls, fourHidden(t), nil)
	st := userRequest("nothing", "read", "mcp__gh__list_issues")
	_ = s.prepare(context.Background(), st)
	if !slices.Equal(st.ActiveTools, []string{"read", "mcp__gh__list_issues"}) {
		t.Errorf("active %q", st.ActiveTools)
	}
	if _, asked := cls.Requests()[0].Questions[QuestionToolPrefix+"mcp__gh__list_issues"]; asked {
		t.Error("a declared tool was asked about")
	}
}

// With many candidates only the first toolMaxAsked are asked about, those the ranking finds first.
func TestShortlistCapsTheQuestions(t *testing.T) {
	var tools []contract.Tool
	for i := range toolMaxAsked + 10 {
		tools = append(tools, fakeTool(fmt.Sprintf("mcp__x__tool%02d", i), fmt.Sprintf("Tool number %d.", i), true))
	}
	tools = append(tools, fakeTool("mcp__x__deploy", "Deploy the service to production.", true))
	cls := larptest.NewMockClassifier()
	for i := range toolMaxAsked + 10 {
		cls.Bool(fmt.Sprintf("%smcp__x__tool%02d", QuestionToolPrefix, i), 0.1)
	}
	cls.Bool(QuestionToolPrefix+"mcp__x__deploy", 0.1)
	s, _ := testShortlist(t, policy.ModeOn, cls, toolRegistry(t, tools...), nil)
	_ = s.prepare(context.Background(), userRequest("deploy the service"))
	qs := cls.Requests()[0].Questions
	if len(qs) != toolMaxAsked {
		t.Errorf("%d questions", len(qs))
	}
	if _, ok := qs[QuestionToolPrefix+"mcp__x__deploy"]; !ok {
		t.Error("the ranked tool was not asked about")
	}
}

// Through the layer in an agent: the chosen tool is declared from the first request on.
func TestShortlistInAnAgent(t *testing.T) {
	cls := larptest.NewMockClassifier().Choice(QuestionToolChoice, "mcp__db__query", 0.95)
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookTools: {Mode: policy.ModeOn, Tiers: []string{"mock"}}}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	reg := toolRegistry(t, fakeTool("read", "Read a file.", false), fakeTool("mcp__db__query", "Run a SQL query.", true))
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("mcp__db__query", `{}`).Build(), larptest.Turn().Text("done").Build())
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	r, err := a.PromptText(context.Background(), "how many users signed up today?")
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	var declared []string
	for _, s := range contract.CurrentTools(p.Requests()[0].Messages) {
		declared = append(declared, s.Name)
	}
	if !slices.Equal(declared, []string{"read", "mcp__db__query"}) {
		t.Errorf("declared %q", declared)
	}
	if cls.Calls() != 1 {
		t.Errorf("%d classifications (the continuation must not ask)", cls.Calls())
	}
}
