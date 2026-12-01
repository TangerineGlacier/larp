package decide

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/toolsearch"
)

// everythingTools are 40 hidden tools, like the live runs' MCP servers, among them get_sum,
// whose description shares no word with "add 17 and 25".
func everythingTools(t *testing.T) *tool.Registry {
	tools := []contract.Tool{fakeTool("read", "Read a file.", false)}
	for i := range 39 {
		tools = append(tools, fakeTool(fmt.Sprintf("mcp__fs__op%02d", i), fmt.Sprintf("File operation %d on the project's files.", i), true))
	}
	// Last, as in the live runs, where the ranking never reached it.
	return toolRegistry(t, append(tools, fakeTool("mcp__e__get_sum", "Returns the sum of two numbers.", true))...)
}

// byState answers every Bool question: yes (0.95) for the tools named in yes when the request's
// state contains marker, no (0.02) otherwise.
type byState struct {
	marker string
	yes    []string
	calls  int
}

func (b *byState) Classify(_ context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	b.calls++
	answers := contract.Answers{}
	for id := range req.Questions {
		p := 0.02
		if strings.Contains(string(req.State), b.marker) && slices.Contains(b.yes, strings.TrimPrefix(id, QuestionToolPrefix)) {
			p = 0.95
		}
		answers[id] = &contract.BoolAnswer{Probability: p}
	}
	return &contract.ClassifyResult{Answers: answers}, nil
}

// The live runs' sum problem: with 16 questions the ranking chose which tools were asked about,
// and get_sum was never among them. Now every hidden tool (up to toolMaxAsked) is asked about.
func TestShortlistAsksAboutEveryHiddenTool(t *testing.T) {
	cls := &byState{marker: "17 and 25", yes: []string{"mcp__e__get_sum"}}
	s, sess := testShortlist(t, policy.ModeOn, cls, everythingTools(t), nil)
	st := userRequest("Add 17 and 25 using a tool.")
	_ = s.prepare(context.Background(), st)
	if !slices.Contains(st.ActiveTools, "mcp__e__get_sum") {
		t.Errorf("active %q", st.ActiveTools)
	}
	if d := lastDecision(t, sess); !d.Acted || strings.Contains(d.Reason, "not asked") {
		t.Errorf("decision %+v", d)
	}
}

// searchAgent runs one tool_search call with query in an agent with the decision layer's tools
// hook in mode, answered by cls, and returns the search's result and the provider.
func searchAgent(t *testing.T, mode policy.Mode, cls contract.Classifier, query string) (*contract.ToolResultMessage, *larptest.MockProvider) {
	t.Helper()
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookTools: {Mode: mode, Tiers: []string{"mock"}}}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall(toolsearch.ToolName, fmt.Sprintf(`{"query":%q}`, query)).Build(),
		larptest.Turn().Text("done").Build(),
	)
	// As in larp: the decision layer before tool_search.
	a, err := agent.New(agent.Options{Provider: p, Tools: everythingTools(t), Extensions: []contract.Extension{layer, toolsearch.New()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	r, err := a.PromptText(context.Background(), "do the maths for me")
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason, res.Err)
	}
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			return tr, p
		}
	}
	t.Fatal("no tool result")
	return nil, nil
}

// tool_search asks the hook, which chooses by what a tool does: "calculator math add" finds
// get_sum, which BM25 cannot (live run R1), and the next request declares it (D-110).
func TestSearchAsksTheDecisionModel(t *testing.T) {
	cls := &byState{marker: `"search":"calculator math add"`, yes: []string{"mcp__e__get_sum"}}
	res, p := searchAgent(t, policy.ModeOn, cls, "calculator math add")
	if got := string(res.Details); got != `{"loaded":["mcp__e__get_sum"]}` {
		t.Errorf("loaded %s (%q)", got, res.Content.Text())
	}
	var declared []string
	for _, spec := range contract.CurrentTools(p.Requests()[1].Messages) {
		declared = append(declared, spec.Name)
	}
	if !slices.Contains(declared, "mcp__e__get_sum") {
		t.Errorf("the next request declares %q", declared)
	}
}

// In shadow mode the search is classified and recorded, but BM25 answers.
func TestSearchShadowLeavesItToTheRanking(t *testing.T) {
	cls := &byState{marker: "calculator", yes: []string{"mcp__e__get_sum"}}
	s, sess := testShortlist(t, policy.ModeShadow, cls, everythingTools(t), nil)
	names, ok := s.search(context.Background(), toolsearch.Query{Text: "calculator math add", Candidates: specsOf(s), Limit: 8, CallID: "c1"})
	if ok || names != nil {
		t.Errorf("shadow search answered %q", names)
	}
	d := lastDecision(t, sess)
	if d.Acted || d.Action != ActionSearch || d.Subject.ToolCallID != "c1" || !strings.Contains(d.Reason, "mcp__e__get_sum") {
		t.Errorf("decision %+v", d)
	}
}

// Nothing sure, or a backend that fails, leaves the search to BM25, and both are recorded.
func TestSearchFallsBackToTheRanking(t *testing.T) {
	for name, cls := range map[string]contract.Classifier{
		"none sure": &byState{marker: "never"},
		"down":      larptest.NewMockClassifier().WithError(errors.New("backend down")),
	} {
		t.Run(name, func(t *testing.T) {
			s, sess := testShortlist(t, policy.ModeOn, cls, everythingTools(t), nil)
			if names, ok := s.search(context.Background(), toolsearch.Query{Text: "add", Candidates: specsOf(s), Limit: 8}); ok {
				t.Errorf("answered %q", names)
			}
			if d := lastDecision(t, sess); d.Acted || d.Action != ActionSearchRanking {
				t.Errorf("decision %+v", d)
			}
		})
	}
}

// Sure tools come most probable first, up to the search's limit.
func TestSearchOrdersByProbabilityUpToTheLimit(t *testing.T) {
	cls := larptest.NewMockClassifier()
	reg := everythingTools(t)
	for _, spec := range reg.Specs() {
		cls.Bool(QuestionToolPrefix+spec.Name, 0.02)
	}
	cls.Bool(QuestionToolPrefix+"mcp__fs__op01", 0.8).Bool(QuestionToolPrefix+"mcp__fs__op02", 0.99).Bool(QuestionToolPrefix+"mcp__fs__op03", 0.9)
	s, _ := testShortlist(t, policy.ModeOn, cls, reg, nil)
	names, ok := s.search(context.Background(), toolsearch.Query{Text: "files", Candidates: specsOf(s), Limit: 2})
	if !ok || !slices.Equal(names, []string{"mcp__fs__op02", "mcp__fs__op03"}) {
		t.Errorf("%q, %v", names, ok)
	}
}

func specsOf(s *shortlist) []contract.ToolSpec { return s.candidates(nil) }
