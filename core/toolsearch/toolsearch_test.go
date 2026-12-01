package toolsearch_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/toolsearch"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

// fake is a tool that answers with its own name; deferred tools are hidden from the model.
func fake(name, description string, deferred bool) contract.Tool {
	spec := contract.ToolSpec{Name: name, Description: description, InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
	if deferred {
		spec.Exposure = contract.ExposureDeferred
	}
	return tool.New(spec, func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("ran " + name), nil
	})
}

func registry(t *testing.T, tools ...contract.Tool) *tool.Registry {
	t.Helper()
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// github is an active tool and two hidden ones.
func github(t *testing.T) *tool.Registry {
	return registry(t,
		fake("echo", "Repeat the text.", false),
		fake("mcp__github__list_issues", "List issues in a repository.", true),
		fake("mcp__docs__search", "Search the documentation.", true),
	)
}

func newAgent(t *testing.T, p contract.Provider, reg *tool.Registry, sess contract.Session, ext contract.Extension) *agent.Agent {
	t.Helper()
	opts := agent.Options{Provider: p, Tools: reg, CWD: t.TempDir(), Session: sess, Extensions: []contract.Extension{ext}}
	var a *agent.Agent
	var err error
	if sess != nil && len(sess.Entries()) > 0 {
		a, err = agent.FromSession(context.Background(), sess, opts)
	} else {
		a, err = agent.New(opts)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// run runs one prompt to completion; any error event (a failing hook) fails the test.
func run(t *testing.T, a *agent.Agent, prompt string) {
	t.Helper()
	var errs []string
	unsubscribe := a.Subscribe(func(e contract.Event) {
		if ev, ok := e.(*contract.ErrorEvent); ok {
			errs = append(errs, ev.Message)
		}
	})
	defer unsubscribe()
	r, err := a.PromptText(context.Background(), prompt)
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
	if len(errs) > 0 {
		t.Errorf("errors: %q", errs)
	}
}

// declared lists the tools a request declares to the model.
func declared(req *contract.Request) []string {
	var out []string
	for _, spec := range contract.CurrentTools(req.Messages) {
		out = append(out, spec.Name)
	}
	return out
}

// results are the tool results of a, in order.
func results(a *agent.Agent) []*contract.ToolResultMessage {
	var out []*contract.ToolResultMessage
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			out = append(out, tr)
		}
	}
	return out
}

func search(args string) *larptest.TurnBuilder {
	return larptest.Turn().ToolCall(toolsearch.ToolName, args)
}

func TestNotDeclaredWhenNothingIsHidden(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	a := newAgent(t, m, registry(t, fake("echo", "Repeat the text.", false)), nil, toolsearch.New())
	run(t, a, "go")
	if got := declared(m.Requests()[0]); !slices.Equal(got, []string{"echo"}) {
		t.Errorf("declared %q", got)
	}
}

func TestSearchLoadsMatchesForTheNextRequest(t *testing.T) {
	m := larptest.NewMockProvider(
		search(`{"query":"list issues"}`).Build(),
		larptest.Turn().ToolCall("mcp__github__list_issues", `{}`).Build(),
		search(`{"query":"issues"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := newAgent(t, m, github(t), nil, toolsearch.New())
	run(t, a, "go")
	reqs := m.Requests()
	if got := declared(reqs[0]); !slices.Equal(got, []string{"echo", toolsearch.ToolName}) {
		t.Errorf("first request declares %q", got)
	}
	want := []string{"echo", toolsearch.ToolName, "mcp__github__list_issues"} // loaded tools are added at the end
	for i := 1; i < len(reqs); i++ {
		if got := declared(reqs[i]); !slices.Equal(got, want) {
			t.Errorf("request %d declares %q, want %q", i, got, want)
		}
	}
	res := results(a)
	if len(res) != 3 {
		t.Fatalf("%d results", len(res))
	}
	if got := res[0].Content.Text(); got != "Loaded 1 tool. They are available from your next call:\n- mcp__github__list_issues: List issues in a repository." {
		t.Errorf("search result %q", got)
	}
	if string(res[0].Details) != `{"loaded":["mcp__github__list_issues"]}` {
		t.Errorf("details %s", res[0].Details)
	}
	if res[1].Content.Text() != "ran mcp__github__list_issues" {
		t.Errorf("the loaded tool: %q", res[1].Content.Text())
	}
	// A loaded tool is not loaded again: the search says the model already has it.
	if got := res[2].Content.Text(); got != "No new tools found.\n\nAlready available, call them directly:\n- mcp__github__list_issues: List issues in a repository." || res[2].IsError {
		t.Errorf("second search %q", got)
	}
	if string(res[2].Details) != `{"loaded":[],"available":["mcp__github__list_issues"]}` {
		t.Errorf("second search details %s", res[2].Details)
	}
}

func TestSearchLoadsSeveralUpToTheLimit(t *testing.T) {
	reg := registry(t,
		fake("mcp__a__search_code", "Search code.", true),
		fake("mcp__b__search_issues", "Search issues.", true),
		fake("mcp__c__search_docs", "Search docs.", true),
	)
	m := larptest.NewMockProvider(search(`{"query":"search","limit":2}`).Build(), larptest.Turn().Text("done").Build())
	a := newAgent(t, m, reg, nil, toolsearch.New())
	run(t, a, "go")
	text := results(a)[0].Content.Text()
	if !strings.HasPrefix(text, "Loaded 2 tools.") || strings.Count(text, "\n- ") != 2 {
		t.Errorf("%q", text)
	}
	if got := declared(m.Requests()[1]); len(got) != 3 {
		t.Errorf("declared %q", got)
	}
}

func TestSearchRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		`{"query":"  "}`:                 "query must not be empty",
		`{"query":"issues","limit":0}`:   "limit must be a positive integer",
		`{"query":"issues","limit":-3}`:  "limit must be a positive integer",
		`{"query":"issues","limit":1.5}`: "limit must be a positive integer",
	}
	for args, want := range cases {
		m := larptest.NewMockProvider(search(args).Build(), larptest.Turn().Text("done").Build())
		a := newAgent(t, m, github(t), nil, toolsearch.New())
		run(t, a, "go")
		res := results(a)[0]
		if !res.IsError || !strings.Contains(res.Content.Text(), want) {
			t.Errorf("%s: %+v %q", args, res.IsError, res.Content.Text())
		}
		if got := declared(m.Requests()[1]); slices.Contains(got, "mcp__github__list_issues") {
			t.Errorf("%s loaded a tool: %q", args, got)
		}
	}
}

func TestLoadedToolsSurviveResume(t *testing.T) {
	store := session.NewMemory(session.Options{})
	sess, err := store.Create(context.Background(), contract.CreateOptions{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	first := larptest.NewMockProvider(search(`{"query":"documentation"}`).Build(), larptest.Turn().Text("done").Build())
	a := newAgent(t, first, github(t), sess, toolsearch.New())
	run(t, a, "go")
	a.Close()

	second := larptest.NewMockProvider(larptest.Turn().Text("again").Build())
	b := newAgent(t, second, github(t), sess, toolsearch.New())
	run(t, b, "more")
	if got := declared(second.Requests()[0]); !slices.Equal(got, []string{"echo", toolsearch.ToolName, "mcp__docs__search"}) {
		t.Errorf("after resume %q", got)
	}
}

func TestEachAgentSearchesForItself(t *testing.T) {
	ext := toolsearch.New()
	m1 := larptest.NewMockProvider(search(`{"query":"issues"}`).Build(), larptest.Turn().Text("done").Build())
	a := newAgent(t, m1, github(t), nil, ext)
	m2 := larptest.NewMockProvider(larptest.Turn().Text("hi").Build(), larptest.Turn().Text("hi").Build())
	b := newAgent(t, m2, github(t), nil, ext)
	run(t, a, "go")
	run(t, b, "go")
	if got := declared(m2.Requests()[0]); slices.Contains(got, "mcp__github__list_issues") {
		t.Errorf("another agent's search loaded %q", got)
	}
}

// MCP servers connect after the agent starts: tool_search appears once a hidden tool does.
func TestAppearsWhenAHiddenToolIsAdded(t *testing.T) {
	reg := registry(t, fake("echo", "Repeat the text.", false))
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build())
	a := newAgent(t, m, reg, nil, toolsearch.New())
	run(t, a, "one")
	if err := reg.Add(fake("mcp__late__ping", "Ping.", true)); err != nil {
		t.Fatal(err)
	}
	run(t, a, "two")
	if got := declared(m.Requests()[1]); !slices.Equal(got, []string{"echo", toolsearch.ToolName}) {
		t.Errorf("declared %q", got)
	}
}

// A tool removed between the search and the next request (its MCP server stopped) is skipped.
func TestRemovedToolIsSkipped(t *testing.T) {
	reg := github(t)
	remover := tool.New(contract.ToolSpec{Name: "remove", Description: "Remove a tool.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)},
		func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
			reg.Remove("mcp__github__list_issues")
			return tool.Text("removed"), nil
		})
	if err := reg.Add(remover); err != nil {
		t.Fatal(err)
	}
	m := larptest.NewMockProvider(
		search(`{"query":"issues"}`).ToolCall("remove", `{}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := newAgent(t, m, reg, nil, toolsearch.New())
	run(t, a, "go")
	if got := declared(m.Requests()[1]); slices.Contains(got, "mcp__github__list_issues") || !slices.Contains(got, toolsearch.ToolName) {
		t.Errorf("declared %q", got)
	}
}

// setSelector gives the agent's tool_search a Selector, as the decision layer does (D-110).
func setSelector(t *testing.T, reg *tool.Registry, sel toolsearch.Selector) {
	t.Helper()
	ts, ok := reg.Get(toolsearch.ToolName)
	if !ok {
		t.Fatal("tool_search is not registered")
	}
	ts.(interface{ SetSelector(toolsearch.Selector) }).SetSelector(sel)
}

// A Selector answers before the BM25 ranking: it can load a tool that shares no word with the
// query. Names it returns that are not candidates are ignored, and when it does not answer
// (ok false) or answers nothing usable, the ranking does.
func TestSelectorIsAskedFirst(t *testing.T) {
	m := larptest.NewMockProvider(
		search(`{"query":"what is broken in the repo"}`).Build(),
		search(`{"query":"documentation"}`).Build(),
		search(`{"query":"anything at all"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	reg := registry(t,
		fake("echo", "Repeat the text.", false),
		fake("mcp__github__list_issues", "List issues in a repository.", true),
		fake("mcp__docs__search", "Search the documentation.", true),
		fake("mcp__ci__status", "Show the build status.", true),
	)
	a := newAgent(t, m, reg, nil, toolsearch.New())
	var queries []toolsearch.Query
	setSelector(t, reg, func(_ context.Context, q toolsearch.Query) ([]string, bool) {
		queries = append(queries, q)
		switch q.Text {
		case "what is broken in the repo":
			return []string{"no_such_tool", "mcp__github__list_issues", "echo"}, true
		case "documentation":
			return nil, false
		}
		return []string{"no_such_tool"}, true
	})
	run(t, a, "go")
	res := results(a)
	if len(res) != 3 {
		t.Fatalf("%d results", len(res))
	}
	if got := string(res[0].Details); got != `{"loaded":["mcp__github__list_issues"]}` {
		t.Errorf("selector's search loaded %s", got)
	}
	if got := string(res[1].Details); got != `{"loaded":["mcp__docs__search"]}` {
		t.Errorf("ranking's search loaded %s", got)
	}
	if got := res[2].Content.Text(); got != "No matching tools found." {
		t.Errorf("search with no usable answer: %q", got)
	}
	if len(queries) != 3 || queries[0].Limit != toolsearch.DefaultLimit || queries[0].CallID == "" ||
		len(queries[0].Candidates) != 3 || len(queries[1].Candidates) != 3 || len(queries[2].Candidates) != 3 {
		t.Errorf("queries %+v", queries)
	}
}

// A search that matches a tool the model already has and a new one loads the new one and names
// the other as available, so the model calls it instead of searching again. A tool the request
// declared counts as available too, as when the tools hook shortlisted it (live run L2).
func TestSearchNamesToolsAlreadyAvailable(t *testing.T) {
	m := larptest.NewMockProvider(
		search(`{"query":"issues"}`).Build(),
		search(`{"query":"issues documentation"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := newAgent(t, m, github(t), nil, toolsearch.New())
	run(t, a, "go")
	res := results(a)
	if len(res) != 2 {
		t.Fatalf("%d results", len(res))
	}
	want := "Loaded 1 tool. They are available from your next call:\n- mcp__docs__search: Search the documentation.\n\n" +
		"Already available, call them directly:\n- mcp__github__list_issues: List issues in a repository."
	if got := res[1].Content.Text(); got != want {
		t.Errorf("result %q", got)
	}
	if got := string(res[1].Details); got != `{"loaded":["mcp__docs__search"],"available":["mcp__github__list_issues"]}` {
		t.Errorf("details %s", got)
	}

	// Declared by the request (the tools hook's shortlist), not by a search.
	reg := github(t)
	m2 := larptest.NewMockProvider(search(`{"query":"list issues"}`).Build(), larptest.Turn().Text("done").Build())
	shortlisted := &declare{name: "mcp__github__list_issues"}
	a2 := newAgentWith(t, m2, reg, shortlisted, toolsearch.New())
	run(t, a2, "go")
	if got := string(results(a2)[0].Details); got != `{"loaded":[],"available":["mcp__github__list_issues"]}` {
		t.Errorf("shortlisted tool: details %s", got)
	}
}

// declare is an extension that declares one hidden tool on every request, as the tools hook
// does when it shortlists it.
type declare struct{ name string }

func (*declare) Name() string { return "declare" }

func (d *declare) Setup(api contract.ExtensionAPI) error {
	api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
		if !slices.Contains(st.ActiveTools, d.name) {
			st.ActiveTools = append(st.ActiveTools, d.name)
		}
		return nil
	})
	return nil
}

func newAgentWith(t *testing.T, p contract.Provider, reg *tool.Registry, exts ...contract.Extension) *agent.Agent {
	t.Helper()
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, CWD: t.TempDir(), Extensions: exts})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}
