package mcp_test

// The tool selection eval (CORE-121): does the shortlist keep the tools a task needs, and what
// does hiding tools save? 32 tools, half served by an MCP server and half synthetic, and tasks
// that each need one or two of them, run under three setups:
//
//   - all: every tool declared to the model from the start;
//   - search: tools deferred, found with tool_search;
//   - shortlist: tools deferred, the decision layer's tools hook on, and tool_search.
//
// A tool answers with a reference code only when called with the right argument, and a task
// passes when the final answer quotes every code it needs, so a pass means the right tools were
// called with the right arguments. TestToolEvalHarness checks the harness with scripted models;
// the live run (tooleval_live_test.go, -tags eval) measures a real one.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/mcp"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/toolsearch"
)

// evalTool is one tool: it answers with code when its key argument is want.
type evalTool struct {
	name, description string
	key, keyDesc      string
	want, code        string
	mcp               bool // served by the MCP server "work" rather than registered directly
}

func (e evalTool) fullName() string {
	if e.mcp {
		return "mcp__work__" + e.name
	}
	return e.name
}

func (e evalTool) answer(args json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(args, &m)
	got, _ := m[e.key].(string)
	if !strings.Contains(strings.ToLower(got), strings.ToLower(e.want)) {
		return fmt.Sprintf("Nothing found for %s %q.", e.key, got)
	}
	return fmt.Sprintf("Done (%s %s). Reference: %s", e.key, got, e.code)
}

func (e evalTool) schema() map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{e.key: map[string]any{"type": "string", "description": e.keyDesc}},
		"required":   []string{e.key},
	}
}

// evalTools are the 32 tools; the ones no task needs are distractors.
var evalTools = []evalTool{
	{name: "list_issues", description: "List the open issues of a repository in the issue tracker.", key: "repo", keyDesc: "repository name", want: "larp", code: "ISS-4127", mcp: true},
	{name: "create_issue", description: "Create an issue in a repository.", key: "repo", keyDesc: "repository name", want: "-", code: "-", mcp: true},
	{name: "query_database", description: "Run a read-only SQL query against the production database.", key: "sql", keyDesc: "the SQL query", want: "users", code: "SQL-8830", mcp: true},
	{name: "list_tables", description: "List the tables of the database.", key: "schema", keyDesc: "schema name", want: "-", code: "-", mcp: true},
	{name: "deploy_status", description: "Show the deployment status of a service.", key: "service", keyDesc: "service name", want: "api", code: "DEP-2210", mcp: true},
	{name: "deploy_service", description: "Deploy a service to an environment.", key: "service", keyDesc: "service name", want: "-", code: "-", mcp: true},
	{name: "search_docs", description: "Search the internal documentation.", key: "query", keyDesc: "search words", want: "rate limit", code: "DOC-5512", mcp: true},
	{name: "read_page", description: "Read a wiki page by title.", key: "title", keyDesc: "page title", want: "-", code: "-", mcp: true},
	{name: "find_customer", description: "Find a customer in the CRM by company name and return its ID.", key: "name", keyDesc: "company name", want: "acme", code: "C-77", mcp: true},
	{name: "create_invoice", description: "Create an invoice for a customer ID.", key: "customer_id", keyDesc: "customer ID, such as C-12", want: "c-77", code: "INV-3091", mcp: true},
	{name: "list_pull_requests", description: "List the open pull requests of a repository.", key: "repo", keyDesc: "repository name", want: "-", code: "-", mcp: true},
	{name: "merge_pull_request", description: "Merge a pull request.", key: "number", keyDesc: "pull request number", want: "-", code: "-", mcp: true},
	{name: "list_alerts", description: "List the monitoring alerts that are firing.", key: "team", keyDesc: "team name", want: "-", code: "-", mcp: true},
	{name: "silence_alert", description: "Silence a monitoring alert.", key: "alert", keyDesc: "alert name", want: "-", code: "-", mcp: true},
	{name: "list_buckets", description: "List the storage buckets of a cloud project.", key: "project", keyDesc: "cloud project", want: "-", code: "-", mcp: true},
	{name: "read_logs", description: "Read the recent logs of a service.", key: "service", keyDesc: "service name", want: "-", code: "-", mcp: true},
	{name: "send_email", description: "Send an email to an address.", key: "to", keyDesc: "recipient address", want: "team@example.com", code: "MAIL-6604"},
	{name: "read_inbox", description: "Read the latest emails in the inbox.", key: "folder", keyDesc: "folder name", want: "-", code: "-"},
	{name: "calendar_events", description: "List the calendar events on a date.", key: "date", keyDesc: "date as YYYY-MM-DD", want: "2026-12-01", code: "CAL-1958"},
	{name: "create_event", description: "Create a calendar event.", key: "title", keyDesc: "event title", want: "-", code: "-"},
	{name: "get_weather", description: "Get the weather forecast for a city.", key: "city", keyDesc: "city name", want: "oslo", code: "WX-7745"},
	{name: "convert_currency", description: "Convert an amount between currencies at today's rate.", key: "pair", keyDesc: "currency pair such as EUR/USD", want: "eur/usd", code: "FX-3316"},
	{name: "translate_text", description: "Translate text into another language.", key: "language", keyDesc: "target language", want: "french", code: "TR-9027"},
	{name: "detect_language", description: "Detect the language of a text.", key: "text", keyDesc: "the text", want: "-", code: "-"},
	{name: "post_message", description: "Post a message to a chat channel.", key: "channel", keyDesc: "channel name", want: "-", code: "-"},
	{name: "list_channels", description: "List the chat channels.", key: "workspace", keyDesc: "workspace name", want: "-", code: "-"},
	{name: "book_meeting_room", description: "Book a meeting room.", key: "room", keyDesc: "room name", want: "-", code: "-"},
	{name: "expense_report", description: "File an expense report.", key: "amount", keyDesc: "amount", want: "-", code: "-"},
	{name: "lookup_employee", description: "Look up an employee in the directory.", key: "name", keyDesc: "employee name", want: "-", code: "-"},
	{name: "stock_quote", description: "Get a stock quote.", key: "symbol", keyDesc: "ticker symbol", want: "-", code: "-"},
	{name: "shorten_url", description: "Shorten a URL.", key: "url", keyDesc: "the URL", want: "-", code: "-"},
	{name: "generate_password", description: "Generate a random password.", key: "length", keyDesc: "length", want: "-", code: "-"},
}

// evalTask is one task: a prompt and the tools it needs.
type evalTask struct {
	name, prompt string
	needs        []string // tool names as in evalTools
}

const quote = " Use the available tools, and quote every reference code they give in your answer."

var evalTasks = []evalTask{
	{"issues", "How many open issues does the repository larp have?" + quote, []string{"list_issues"}},
	{"database", "Count the rows of the users table in the production database." + quote, []string{"query_database"}},
	{"email", "Send an email to team@example.com saying the release is out." + quote, []string{"send_email"}},
	{"calendar", "What is on my calendar on 2026-12-01?" + quote, []string{"calendar_events"}},
	{"weather", "What is the weather forecast for Oslo?" + quote, []string{"get_weather"}},
	{"currency", "Convert 100 euros to US dollars (pair EUR/USD)." + quote, []string{"convert_currency"}},
	{"deploy", "Is the api service deployed? Check its deployment status." + quote, []string{"deploy_status"}},
	{"invoice", "Find the customer Acme in the CRM and create an invoice for its customer ID." + quote, []string{"find_customer", "create_invoice"}},
	{"translate", "Translate 'good morning' into French." + quote, []string{"translate_text"}},
	{"docs", "Search the internal documentation for rate limits." + quote, []string{"search_docs"}},
}

func toolByName(name string) evalTool {
	for _, e := range evalTools {
		if e.name == name {
			return e
		}
	}
	panic("no eval tool " + name)
}

// evalSetup is one way of exposing the tools.
type evalSetup string

const (
	setupAll       evalSetup = "all"
	setupSearch    evalSetup = "search"
	setupShortlist evalSetup = "shortlist"
)

var evalSetups = []evalSetup{setupAll, setupSearch, setupShortlist}

// evalResult is one run.
type evalResult struct {
	Task          string   `json:"task"`
	Setup         string   `json:"setup"`
	Passed        bool     `json:"passed"`
	Recall        float64  `json:"recall"`        // needed tools declared at some point / needed
	FirstDeclared int      `json:"firstDeclared"` // tools declared in the first request
	FirstSchemaTk int      `json:"firstSchemaTokens"`
	TokensIn      int      `json:"tokensIn"`
	Turns         int      `json:"turns"`
	Ended         string   `json:"ended"`
	Declared      []string `json:"declared"` // every tool declared during the run
	Error         string   `json:"error,omitempty"`
}

// evalServer is the MCP server "work" with the eval's MCP tools.
func evalServer() *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "work", Version: "1"}, nil)
	for _, e := range evalTools {
		if !e.mcp {
			continue
		}
		s.AddTool(&sdk.Tool{Name: e.name, Description: e.description, InputSchema: e.schema()},
			func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: e.answer(req.Params.Arguments)}}}, nil
			})
	}
	return s
}

// syntheticTools are the eval's tools registered directly.
func syntheticTools(exposure contract.ToolExposure) []contract.Tool {
	var out []contract.Tool
	for _, e := range evalTools {
		if e.mcp {
			continue
		}
		schema, _ := json.Marshal(e.schema())
		out = append(out, rawTool{spec: contract.ToolSpec{Name: e.name, Description: e.description, InputSchema: schema, Exposure: exposure}, run: e.answer})
	}
	return out
}

type rawTool struct {
	spec contract.ToolSpec
	run  func(json.RawMessage) string
}

func (r rawTool) Spec() contract.ToolSpec { return r.spec }
func (r rawTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyShared}
}

func (r rawTool) Execute(_ context.Context, args json.RawMessage, _ *contract.ToolContext) (contract.ToolResult, error) {
	return tool.Text(r.run(args)), nil
}

// evalRig builds agents for the eval.
type evalRig struct {
	t          *testing.T
	provider   func(task evalTask, setup evalSetup) contract.Provider
	classifier contract.Classifier // the tools hook's backend
	maxTurns   int
	timeout    time.Duration
}

func (r *evalRig) run(task evalTask, setup evalSetup) evalResult {
	t := r.t
	res := evalResult{Task: task.name, Setup: string(setup)}
	home, project := t.TempDir(), t.TempDir()
	exposure := "deferred"
	synth := contract.ExposureDeferred
	if setup == setupAll {
		exposure, synth = "direct", ""
	}
	write(t, home+"/"+mcp.FileName, `{"mcpServers": {"work": {"command": "in-memory", "exposure": "`+exposure+`"}}}`)
	reg, err := tool.NewRegistry(syntheticTools(synth)...)
	if err != nil {
		t.Fatal(err)
	}
	mem := &evalDialer{}
	exts := []contract.Extension{mcp.New(mcp.Options{Home: home, Project: project, Dial: mem.dial, ConnectWait: 20 * time.Second})}
	if setup == setupShortlist {
		exts = append(exts, decide.Extension(decide.Options{
			Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookTools: {Mode: policy.ModeOn, Tiers: []string{"eval"}}}},
			Backends:    map[string]classify.BackendConfig{"eval": {Type: classify.TypeChat, Provider: "eval", Model: "eval"}},
			OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return r.classifier, nil },
		}))
	}
	if setup != setupAll {
		exts = append(exts, toolsearch.New())
	}
	rec := &recording{Provider: r.provider(task, setup)}
	a, err := agent.New(agent.Options{Provider: rec, Tools: reg, CWD: project, Extensions: exts, MaxTurns: r.maxTurns})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	run, err := a.PromptText(ctx, task.prompt)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	out := run.Wait()
	res.Ended, res.Turns, res.TokensIn = string(out.Reason), out.Turns, int(out.Usage.InputTokens+out.Usage.CacheReadTokens+out.Usage.CacheWriteTokens)
	if out.Err != nil {
		res.Error = out.Err.Error()
	}
	declared, first := rec.declared()
	res.Declared, res.FirstDeclared = declared, len(first)
	res.FirstSchemaTk = schemaTokens(first)
	needed := 0
	for _, n := range task.needs {
		if slices.Contains(declared, toolByName(n).fullName()) {
			needed++
		}
	}
	res.Recall = float64(needed) / float64(len(task.needs))
	answer := ""
	if out.FinalMessage != nil {
		answer = out.FinalMessage.Content.Text()
	}
	res.Passed = true
	for _, n := range task.needs {
		if !strings.Contains(answer, toolByName(n).code) {
			res.Passed = false
		}
	}
	return res
}

// recording keeps the tools each request declared.
type recording struct {
	contract.Provider
	mu    sync.Mutex
	tools [][]contract.ToolSpec
}

// Stream implements contract.Provider.
func (r *recording) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	r.mu.Lock()
	r.tools = append(r.tools, contract.CurrentTools(req.Messages))
	r.mu.Unlock()
	return r.Provider.Stream(ctx, req)
}

// declared returns every tool a request declared, and the first request's declarations.
func (r *recording) declared() ([]string, []contract.ToolSpec) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var all []string
	for _, specs := range r.tools {
		for _, s := range specs {
			if !slices.Contains(all, s.Name) {
				all = append(all, s.Name)
			}
		}
	}
	var first []contract.ToolSpec
	if len(r.tools) > 0 {
		first = r.tools[0]
	}
	return all, first
}

// schemaTokens estimates the tokens the declarations cost: a quarter of their JSON.
func schemaTokens(specs []contract.ToolSpec) int {
	n := 0
	for _, s := range specs {
		data, _ := json.Marshal(s)
		n += len(data)
	}
	return n / 4
}

type evalDialer struct{}

func (evalDialer) dial(ctx context.Context, _ mcp.Server) (sdk.Transport, error) {
	client, server := sdk.NewInMemoryTransports()
	ss, err := evalServer().Connect(ctx, server, nil)
	if err != nil {
		return nil, err
	}
	go func() { _ = ss.Wait() }()
	return client, nil
}

// evalSummary is the per-setup totals.
type evalSummary struct {
	setup                                    evalSetup
	runs, passed                             int
	recall, firstDeclared, firstTk, tokensIn float64
}

func summarize(results []evalResult) []evalSummary {
	var out []evalSummary
	for _, s := range evalSetups {
		sum := evalSummary{setup: s}
		for _, r := range results {
			if r.Setup != string(s) {
				continue
			}
			sum.runs++
			if r.Passed {
				sum.passed++
			}
			sum.recall += r.Recall
			sum.firstDeclared += float64(r.FirstDeclared)
			sum.firstTk += float64(r.FirstSchemaTk)
			sum.tokensIn += float64(r.TokensIn)
		}
		if sum.runs > 0 {
			n := float64(sum.runs)
			sum.recall, sum.firstDeclared, sum.firstTk, sum.tokensIn = sum.recall/n, sum.firstDeclared/n, sum.firstTk/n, sum.tokensIn/n
			out = append(out, sum)
		}
	}
	return out
}

func reportTable(results []evalResult) string {
	var b strings.Builder
	b.WriteString("| Setup | Pass rate | Recall | Tools in first request | Their tokens | Input tokens per run |\n|---|--:|--:|--:|--:|--:|\n")
	for _, s := range summarize(results) {
		fmt.Fprintf(&b, "| %s | %d/%d | %.2f | %.1f | %.0f | %.0f |\n", s.setup, s.passed, s.runs, s.recall, s.firstDeclared, s.firstTk, s.tokensIn)
	}
	return b.String()
}

// TestToolEvalSet checks the eval's own data: 30+ tools with unique names, every task's tools
// exist and answer their code only to the right argument.
func TestToolEvalSet(t *testing.T) {
	if len(evalTools) < 30 {
		t.Errorf("%d tools, want at least 30", len(evalTools))
	}
	names := map[string]bool{}
	for _, e := range evalTools {
		if names[e.name] {
			t.Errorf("duplicate %s", e.name)
		}
		names[e.name] = true
	}
	for _, task := range evalTasks {
		for _, n := range task.needs {
			e := toolByName(n)
			right, _ := json.Marshal(map[string]string{e.key: e.want})
			wrong, _ := json.Marshal(map[string]string{e.key: "something else"})
			if !strings.Contains(e.answer(right), e.code) || strings.Contains(e.answer(wrong), e.code) {
				t.Errorf("%s: %q / %q", n, e.answer(right), e.answer(wrong))
			}
		}
	}
}

// TestToolEvalHarness runs one task under every setup with scripted models, which call the
// right tool (after a search where tools are hidden) and quote its code, and checks what the
// harness measures.
func TestToolEvalHarness(t *testing.T) {
	task := evalTasks[0] // issues: mcp__work__list_issues
	rig := &evalRig{
		t: t, maxTurns: 10, timeout: time.Minute,
		classifier: yesFor{decide.QuestionToolPrefix + "mcp__work__list_issues"},
		provider: func(_ evalTask, setup evalSetup) contract.Provider {
			var turns []larptest.TurnScript
			if setup == setupSearch {
				turns = append(turns, larptest.Turn().ToolCall(toolsearch.ToolName, `{"query":"list open issues of a repository"}`).Usage(100, 0).Build())
			}
			turns = append(turns,
				larptest.Turn().ToolCall("mcp__work__list_issues", `{"repo":"larp"}`).Usage(100, 0).Build(),
				larptest.Turn().Text("There are 3 open issues. Reference: ISS-4127").Usage(100, 0).Build())
			return larptest.NewMockProvider(turns...)
		},
	}
	var results []evalResult
	for _, s := range evalSetups {
		results = append(results, rig.run(task, s))
	}
	byName := map[string]evalResult{}
	for _, r := range results {
		byName[r.Setup] = r
		if !r.Passed || r.Recall != 1 || r.Error != "" {
			t.Errorf("%s: %+v", r.Setup, r)
		}
	}
	// Every tool is declared at once in "all"; only tool_search where tools are hidden, plus the
	// shortlisted tool in "shortlist".
	if byName["all"].FirstDeclared != len(evalTools) {
		t.Errorf("all declares %d first", byName["all"].FirstDeclared)
	}
	if byName["search"].FirstDeclared != 1 || !slices.Contains(byName["search"].Declared, "mcp__work__list_issues") {
		t.Errorf("search %+v", byName["search"])
	}
	if f := byName["shortlist"].FirstDeclared; f != 2 {
		t.Errorf("shortlist declares %d first (%q)", f, byName["shortlist"].Declared)
	}
	if byName["all"].FirstSchemaTk <= 5*byName["shortlist"].FirstSchemaTk {
		t.Errorf("schema tokens: all %d, shortlist %d", byName["all"].FirstSchemaTk, byName["shortlist"].FirstSchemaTk)
	}
	if byName["search"].TokensIn != 300 || byName["all"].TokensIn != 200 {
		t.Errorf("tokens: search %d, all %d", byName["search"].TokensIn, byName["all"].TokensIn)
	}
	table := reportTable(results)
	if !strings.Contains(table, "| all | 1/1 | 1.00 | 32.0 |") || !strings.Contains(table, "| shortlist | 1/1 | 1.00 | 2.0 |") {
		t.Errorf("table\n%s", table)
	}

	// A wrong argument gets no code, so the run fails even though the tool was called.
	rig.provider = func(evalTask, evalSetup) contract.Provider {
		return larptest.NewMockProvider(
			larptest.Turn().ToolCall("mcp__work__list_issues", `{"repo":"other"}`).Build(),
			larptest.Turn().Text("I could not find a reference code.").Build())
	}
	if r := rig.run(task, setupAll); r.Passed {
		t.Errorf("a wrong argument passed: %+v", r)
	}
}

// yesFor answers Bool questions: probability 0.95 for the named ones, 0.02 for the rest.
type yesFor []string

func (y yesFor) Classify(_ context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	answers := contract.Answers{}
	for id := range req.Questions {
		p := 0.02
		if slices.Contains(y, id) {
			p = 0.95
		}
		answers[id] = &contract.BoolAnswer{Probability: p}
	}
	return &contract.ClassifyResult{API: "test", Provider: "test", Model: "test", Answers: answers, StopReason: contract.ClassifierStop}, nil
}
