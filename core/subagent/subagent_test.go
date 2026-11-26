package subagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/subagent"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

// runner is a fake TaskRunner: it records what it was asked to run and answers with a report.
type runner struct {
	mu        sync.Mutex
	opts      []contract.TaskOptions
	cur, peak int
	hold      time.Duration
	reply     func(i int, o contract.TaskOptions) contract.TaskResult
}

func (r *runner) run(_ context.Context, o contract.TaskOptions) contract.TaskResult {
	r.mu.Lock()
	i := len(r.opts)
	r.opts = append(r.opts, o)
	r.cur++
	r.peak = max(r.peak, r.cur)
	r.mu.Unlock()
	time.Sleep(r.hold)
	defer func() {
		r.mu.Lock()
		r.cur--
		r.mu.Unlock()
	}()
	if r.reply != nil {
		return r.reply(i, o)
	}
	return done(fmt.Sprintf("report %d", i))
}

func (r *runner) options() []contract.TaskOptions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.opts)
}

func done(text string) contract.TaskResult {
	return contract.TaskResult{
		FinalMessage: &contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: text}}},
		EndReason:    contract.EndCompleted, ToolCallCount: 2, DurationMs: 1500,
		Usage: contract.Usage{InputTokens: 100, OutputTokens: 20, TotalTokens: 120, Cost: &contract.Cost{Total: 0.0012}},
	}
}

func failed(reason contract.EndReason, msg string) contract.TaskResult {
	return contract.TaskResult{EndReason: reason, Error: msg}
}

func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func agentFile(t *testing.T, dir, name, front, body string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, name+".md"), "---\n"+front+"\n---\n"+body+"\n")
}

// call is one subagent tool call of the parent's model, with its arguments as JSON.
func call(args string) larptest.TurnScript {
	return larptest.Turn().ToolCall("subagent", args).Build()
}

// harness is a parent agent that calls the subagent tool as its model scripts, over a memory
// session, with extra extensions.
type harness struct {
	t      *testing.T
	dir    string
	home   string
	parent *larptest.MockProvider
	agent  *agent.Agent
	sess   contract.Session
}

type setup struct {
	opts       subagent.Options
	approver   contract.Approver
	extensions []contract.Extension
}

func newHarness(t *testing.T, s setup, turns ...larptest.TurnScript) *harness {
	t.Helper()
	h := &harness{t: t, dir: tempDir(t), home: tempDir(t)}
	h.parent = larptest.NewMockProvider(append(turns, larptest.Turn().Text("done").Build())...)
	if s.opts.Home == "" {
		s.opts.Home = h.home
	}
	if s.opts.Provider == nil {
		s.opts.Provider = func() contract.Provider { return larptest.NewMockProvider() }
	}
	var err error
	if h.sess, err = session.NewMemory(session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: h.dir}); err != nil {
		t.Fatal(err)
	}
	h.agent, err = agent.New(agent.Options{
		Provider: h.parent, CWD: h.dir, Session: h.sess, Approver: s.approver,
		Extensions: append([]contract.Extension{subagent.New(s.opts)}, s.extensions...),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.agent.Close)
	return h
}

// run prompts the parent and returns the text and error flag of its first tool result.
func (h *harness) run() (string, bool) {
	h.t.Helper()
	r, err := h.agent.PromptText(context.Background(), "go")
	if err != nil {
		h.t.Fatal(err)
	}
	r.Wait()
	return h.result(0)
}

func (h *harness) result(n int) (string, bool) {
	h.t.Helper()
	for _, m := range h.agent.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			if n == 0 {
				return tr.Content.Text(), tr.IsError
			}
			n--
		}
	}
	h.t.Fatal("no tool result")
	return "", false
}

func (h *harness) children() []subagent.Child {
	var out []subagent.Child
	for _, e := range h.sess.Entries() {
		if c, ok := subagent.EntryOf(e); ok {
			out = append(out, c)
		}
	}
	return out
}

func toolNames(o contract.TaskOptions) []string {
	var out []string
	for _, t := range o.Tools {
		out = append(out, t.Spec().Name)
	}
	return out
}

func TestSingleTaskReturnsTheReportAndUsage(t *testing.T) {
	r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult { return done("found it in a.go:12") }}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"find the parser"}`))
	text, isErr := h.run()
	if isErr || !strings.Contains(text, "found it in a.go:12") {
		t.Fatalf("result %q (error %v)", text, isErr)
	}
	// A one-line usage note: tool calls, tokens, cost, time.
	if !strings.Contains(text, "[scout: 2 tool calls, 120 tokens, $0.0012, 1.5s]") {
		t.Errorf("no usage note in %q", text)
	}
	o := r.options()
	if len(o) != 1 {
		t.Fatalf("%d runs", len(o))
	}
	// The default agent is the read-only scout; a child has no subagent tool, so there is one level.
	if got := toolNames(o[0]); !slices.Equal(got, []string{"read", "grep", "find", "ls"}) {
		t.Errorf("scout tools %v", got)
	}
	if !strings.Contains(o[0].SystemPrompt, "subagent working for another") || !strings.Contains(o[0].SystemPrompt, "You are a scout") {
		t.Errorf("system prompt %q", o[0].SystemPrompt)
	}
	if o[0].Prompt != "find the parser" || o[0].CWD != h.dir {
		t.Errorf("task options %+v", o[0])
	}
}

func TestChildRecordedInTheParentsSessionWithUsage(t *testing.T) {
	r := &runner{}
	var names []string
	var created []contract.Session
	store := session.NewMemory(session.Options{})
	s := setup{opts: subagent.Options{Run: r.run, NewSession: func(ctx context.Context, cwd, name string) (contract.Session, error) {
		names = append(names, name)
		sess, err := store.Create(ctx, contract.CreateOptions{CWD: cwd, ParentSession: "parent-ref"})
		created = append(created, sess)
		return sess, err
	}}}
	h := newHarness(t, s, call(`{"task":"look at the router\nand the tests"}`))
	h.run()

	// The child writes to a session of its own, named so that front ends leave it out of their lists.
	if len(names) != 1 || names[0] != "subagent: scout: look at the router and the tests" || !subagent.IsChildSession(names[0]) {
		t.Errorf("session names %q", names)
	}
	if got := r.options()[0].Session; got == nil || got.Header().ID != created[0].Header().ID {
		t.Error("the child was not given its session")
	}
	// The parent's session links to it and carries its usage.
	kids := h.children()
	if len(kids) != 1 {
		t.Fatalf("%d child entries", len(kids))
	}
	c := kids[0]
	if c.Agent != "scout" || c.Session != created[0].Header().ID || c.EndReason != "completed" || c.ToolCalls != 2 || c.Usage.TotalTokens != 120 {
		t.Errorf("entry %+v", c)
	}
	if subagent.IsChildSession("my session") {
		t.Error("an ordinary name is a child session")
	}
}

func TestSessionThatCannotBeCreatedRunsUnsaved(t *testing.T) {
	r := &runner{}
	s := setup{opts: subagent.Options{Run: r.run, NewSession: func(context.Context, string, string) (contract.Session, error) {
		return nil, errors.New("disk full")
	}}}
	h := newHarness(t, s, call(`{"task":"x"}`))
	text, isErr := h.run()
	if isErr || !strings.Contains(text, "report 0") {
		t.Fatalf("%q %v", text, isErr)
	}
	if r.options()[0].Session != nil {
		t.Error("a session was passed")
	}
	if c := h.children(); len(c) != 1 || c[0].Session != "" {
		t.Errorf("entries %+v", c)
	}
}

func TestUnknownAgentListsTheAvailableOnes(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"agent":"nosuch","task":"x"}`))
	agentFile(t, filepath.Join(h.home, "agents"), "reviewer", "name: reviewer\ndescription: Reviews code", "Review.")
	text, isErr := h.run()
	if !isErr || !strings.Contains(text, `unknown agent "nosuch"`) || !strings.Contains(text, "scout, reviewer") {
		t.Errorf("%q %v", text, isErr)
	}
	if len(r.options()) != 0 {
		t.Error("a child ran")
	}
}

func TestArgumentsAreChecked(t *testing.T) {
	cases := map[string]string{
		`{}`:                                   "exactly one of",
		`{"task":"a","tasks":[{"task":"b"}]}`:  "exactly one of",
		`{"agent":"scout"}`:                    "exactly one of",
		`{"task":"  "}`:                        "task 1 is empty",
		`{"tasks":[{"task":"a"},{"task":""}]}`: "task 2 is empty",
		`{"task":"a","cwd":"/tmp"}`:            "cwd is not supported",
		`{"tasks":[{"task":"a","cwd":"/x"}]}`:  "cwd is not supported",
		`{"task":"a","agentScope":"nowhere"}`:  "agentScope must be",
		`{"tasks":[` + strings.Repeat(`{"task":"a"},`, 8) + `{"task":"a"}]}`: "at most 8 tasks",
	}
	for args, want := range cases {
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(args))
		text, isErr := h.run()
		if !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %q (error %v), want %q", args, text, isErr, want)
		}
		if len(r.options()) != 0 {
			t.Errorf("%s: a child ran", args)
		}
	}
}

func TestChainPassesEachReportOnAndStopsAtAFailure(t *testing.T) {
	r := &runner{reply: func(i int, o contract.TaskOptions) contract.TaskResult {
		if i == 2 {
			return failed(contract.EndError, "provider down")
		}
		return done(fmt.Sprintf("step %d saw: %s", i+1, o.Prompt))
	}}
	args := `{"chain":[{"task":"scan"},{"agent":"scout","task":"plan from {previous}"},{"task":"never {previous}"},{"task":"unreached"}]}`
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(args))
	text, isErr := h.run()
	o := r.options()
	if len(o) != 3 {
		t.Fatalf("%d steps ran, want 3 (the third fails)", len(o))
	}
	if o[1].Prompt != "plan from step 1 saw: scan" {
		t.Errorf("step 2 prompt %q", o[1].Prompt)
	}
	if o[2].Prompt != "never step 2 saw: plan from step 1 saw: scan" {
		t.Errorf("step 3 prompt %q", o[2].Prompt)
	}
	if !isErr || !strings.Contains(text, "The chain stopped at step 3") || !strings.Contains(text, "provider down") {
		t.Errorf("result %q (error %v)", text, isErr)
	}
}

func TestChainThatSucceedsReportsEveryStep(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"chain":[{"task":"a"},{"task":"b {previous}"}]}`))
	text, isErr := h.run()
	if isErr || !strings.Contains(text, "### 1. scout: a") || !strings.Contains(text, "### 2. scout: b {previous}") || !strings.Contains(text, "report 1") {
		t.Errorf("%q %v", text, isErr)
	}
}

func TestParallelTasksRunFourAtATimeInOrder(t *testing.T) {
	r := &runner{hold: 40 * time.Millisecond, reply: func(i int, o contract.TaskOptions) contract.TaskResult {
		return done("answer to " + o.Prompt)
	}}
	var tasks []string
	for i := 1; i <= 8; i++ {
		tasks = append(tasks, fmt.Sprintf(`{"task":"q%d"}`, i))
	}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"tasks":[`+strings.Join(tasks, ",")+`]}`))
	text, isErr := h.run()
	if isErr {
		t.Fatalf("error: %s", text)
	}
	if r.peak != 4 {
		t.Errorf("%d children at once, want 4", r.peak)
	}
	// The reports come back in the order of the tasks, whatever order they finished in.
	last := -1
	for i := 1; i <= 8; i++ {
		at := strings.Index(text, fmt.Sprintf("### %d. scout: q%d", i, i))
		if at < 0 || at < last {
			t.Fatalf("task %d is missing or out of order in:\n%s", i, text)
		}
		last = at
	}
	if len(h.children()) != 8 {
		t.Errorf("%d child entries, want 8", len(h.children()))
	}
}

func TestAnAgentThatCanWriteRunsAlone(t *testing.T) {
	r := &runner{hold: 30 * time.Millisecond}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}},
		call(`{"tasks":[{"task":"read a"},{"agent":"worker","task":"change b"},{"task":"read c"}]}`))
	agentFile(t, filepath.Join(h.home, "agents"), "worker", "name: worker\ndescription: Does the work", "Work.")
	if text, isErr := h.run(); isErr {
		t.Fatalf("error: %s", text)
	}
	if r.peak != 1 {
		t.Errorf("%d children at once, want 1", r.peak)
	}
}

func TestSeparateCallsOfReadOnlyAgentsShareTheTurn(t *testing.T) {
	for _, tc := range []struct {
		agent string
		peak  int
	}{{"scout", 2}, {"worker", 1}} {
		r := &runner{hold: 60 * time.Millisecond}
		turn := larptest.Turn().
			ToolCall("subagent", `{"agent":"`+tc.agent+`","task":"a"}`).
			ToolCall("subagent", `{"agent":"`+tc.agent+`","task":"b"}`).Build()
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, turn)
		agentFile(t, filepath.Join(h.home, "agents"), "worker", "name: worker\ndescription: Does the work", "Work.")
		h.run()
		if r.peak != tc.peak {
			t.Errorf("%s: %d at once, want %d", tc.agent, r.peak, tc.peak)
		}
	}
}

func TestFailuresAreReportedPerChild(t *testing.T) {
	t.Run("one of several fails: the others still count", func(t *testing.T) {
		r := &runner{reply: func(i int, o contract.TaskOptions) contract.TaskResult {
			if o.Prompt == "bad" {
				return failed(contract.EndError, "boom")
			}
			return done("fine")
		}}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"tasks":[{"task":"good"},{"task":"bad"}]}`))
		text, isErr := h.run()
		if isErr || !strings.Contains(text, "fine") || !strings.Contains(text, `[failed] the subagent ended with "error": boom`) {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("all fail", func(t *testing.T) {
		r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult { return failed(contract.EndAborted, "") }}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"tasks":[{"task":"a"},{"task":"b"}]}`))
		if text, isErr := h.run(); !isErr || !strings.Contains(text, `ended with "aborted"`) {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("a timeout is a failure", func(t *testing.T) {
		r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult { return failed(contract.EndTimeout, "") }}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"a"}`))
		if text, isErr := h.run(); !isErr || !strings.Contains(text, `ended with "timeout"`) {
			t.Errorf("%q %v", text, isErr)
		}
		if c := h.children(); len(c) != 1 || c[0].Error == "" {
			t.Errorf("entries %+v: a failed child is still recorded", c)
		}
	})
	t.Run("running out of turns is not a failure", func(t *testing.T) {
		r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult {
			res := done("partial findings")
			res.EndReason = contract.EndMaxTurns
			return res
		}}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run, MaxTurns: 7}}, call(`{"task":"a"}`))
		text, isErr := h.run()
		if isErr || !strings.Contains(text, "partial findings") || !strings.Contains(text, "turn limit (7)") {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("the current turn limit wins", func(t *testing.T) {
		var got int
		r := &runner{reply: func(_ int, o contract.TaskOptions) contract.TaskResult {
			got = o.MaxTurns
			res := done("partial")
			res.EndReason = contract.EndMaxTurns
			return res
		}}
		opts := subagent.Options{Run: r.run, MaxTurns: 7, CurrentMaxTurns: func() int { return 12 }}
		h := newHarness(t, setup{opts: opts}, call(`{"task":"a"}`))
		if text, _ := h.run(); got != 12 || !strings.Contains(text, "turn limit (12)") {
			t.Errorf("child MaxTurns %d, report %q", got, text)
		}
	})
	t.Run("no report", func(t *testing.T) {
		r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult {
			return contract.TaskResult{EndReason: contract.EndCompleted}
		}}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"a"}`))
		if text, isErr := h.run(); isErr || !strings.Contains(text, "finished without a report") {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("a long report is cut", func(t *testing.T) {
		r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult { return done(strings.Repeat("é", 40000)) }}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"a"}`))
		text, _ := h.run()
		if !strings.Contains(text, "[report truncated]") || len(text) > 51*1024+200 {
			t.Errorf("%d bytes, truncated: %v", len(text), strings.Contains(text, "[report truncated]"))
		}
	})
}

func TestQuestionsReachTheParentsApproverMarkedWithTheChild(t *testing.T) {
	var mu sync.Mutex
	var asked []contract.ApprovalRequest
	parentApprover := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		mu.Lock()
		asked = append(asked, req)
		mu.Unlock()
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	var answer contract.ApprovalResponse
	r := &runner{reply: func(_ int, o contract.TaskOptions) contract.TaskResult {
		if o.Approver == nil {
			return failed(contract.EndError, "the child has no approver")
		}
		got, _ := o.Approver.Approve(context.Background(), contract.ApprovalRequest{Title: "Allow the write tool?", Tier: "medium", Rule: "write"})
		mu.Lock()
		answer = got
		mu.Unlock()
		return done("ok")
	}}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: parentApprover}, call(`{"tasks":[{"task":"a"},{"task":"b"}]}`))
	h.run()
	if len(asked) != 2 {
		t.Fatalf("%d questions", len(asked))
	}
	titles := []string{asked[0].Title, asked[1].Title}
	slices.Sort(titles)
	if titles[0] != "Subagent scout #1: Allow the write tool?" || titles[1] != "Subagent scout #2: Allow the write tool?" {
		t.Errorf("titles %q", titles)
	}
	if asked[0].Tier != "medium" || asked[0].Rule != "write" || answer.Choice != contract.AllowOnce {
		t.Errorf("the question or the answer was changed on the way: %+v %+v", asked[0], answer)
	}

	// Without an approver in the parent (print mode), the child has none either: its asks are
	// refused by the engine.
	r2 := &runner{}
	h = newHarness(t, setup{opts: subagent.Options{Run: r2.run}}, call(`{"task":"a"}`))
	h.run()
	if r2.options()[0].Approver != nil {
		t.Error("the child has an approver the parent does not")
	}
}

func TestChildrenInheritTheParentsExtensionsAndConversation(t *testing.T) {
	marker := larptestExtension{name: "marker"}
	var got subagent.Parent
	r := &runner{}
	s := setup{opts: subagent.Options{Run: r.run, Inherit: func(p subagent.Parent) []contract.Extension {
		got = p
		return []contract.Extension{marker}
	}}}
	h := newHarness(t, s, call(`{"task":"a"}`))
	h.run()
	o := r.options()[0]
	if len(o.Extensions) != 1 || o.Extensions[0].Name() != "marker" {
		t.Errorf("extensions %v", o.Extensions)
	}
	if got.CustomEntries == nil {
		t.Error("no way to read the parent's entries")
	}
	var userText string
	for _, m := range got.Messages {
		if u, ok := m.(*contract.UserMessage); ok {
			userText = u.Content.Text()
		}
	}
	if userText != "go" {
		t.Errorf("the parent's messages were %+v", got.Messages)
	}
}

type larptestExtension struct{ name string }

func (e larptestExtension) Name() string                    { return e.name }
func (larptestExtension) Setup(contract.ExtensionAPI) error { return nil }

func TestAgentDefinitionsChooseToolsPromptAndModel(t *testing.T) {
	cheap := larptest.NewMockProvider()
	var resolved []string
	r := &runner{}
	s := setup{opts: subagent.Options{Run: r.run, Resolve: func(ref string) (contract.Provider, error) {
		resolved = append(resolved, ref)
		if ref == "nowhere/none" {
			return nil, errors.New("no such model")
		}
		return cheap, nil
	}}}
	h := newHarness(t, s, call(`{"tasks":[{"agent":"cheap","task":"a"},{"agent":"editor","task":"b"},{"agent":"lost","task":"c"}]}`))
	dir := filepath.Join(h.home, "agents")
	agentFile(t, dir, "cheap", "name: cheap\ndescription: A cheap reader\ntools: read, grep\nmodel: tier:small", "Be brief.")
	agentFile(t, dir, "editor", "name: editor\ndescription: Edits files\ntools: [read, edit]", "Edit with care.")
	agentFile(t, dir, "lost", "name: lost\ndescription: Needs a missing model\nmodel: nowhere/none", "x")
	text, isErr := h.run()
	if isErr {
		t.Fatalf("error: %s", text)
	}
	byPrompt := map[string]contract.TaskOptions{}
	for _, o := range r.options() {
		byPrompt[o.Prompt] = o
	}
	a, b := byPrompt["a"], byPrompt["b"]
	if !slices.Equal(toolNames(a), []string{"read", "grep"}) || a.Provider != contract.Provider(cheap) || !strings.HasSuffix(a.SystemPrompt, "Be brief.") {
		t.Errorf("cheap: tools %v, system prompt %q", toolNames(a), a.SystemPrompt)
	}
	if !slices.Equal(toolNames(b), []string{"read", "edit"}) || b.Provider == contract.Provider(cheap) {
		t.Errorf("editor: tools %v", toolNames(b))
	}
	slices.Sort(resolved)
	if !slices.Equal(resolved, []string{"nowhere/none", "tier:small"}) {
		t.Errorf("resolved %q", resolved)
	}
	if _, ok := byPrompt["c"]; ok || !strings.Contains(text, "cannot start the subagent: no such model") {
		t.Errorf("a child with an unusable model ran, or the reason is missing:\n%s", text)
	}
}

func TestModelNamedWhereModelsCannotBeChosenFails(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"agent":"cheap","task":"a"}`))
	agentFile(t, filepath.Join(h.home, "agents"), "cheap", "name: cheap\ndescription: x\nmodel: tier:small", "x")
	if text, isErr := h.run(); !isErr || !strings.Contains(text, `names the model "tier:small"`) {
		t.Errorf("%q %v", text, isErr)
	}
}

func TestParentsModelIsOpenedWhenNoProviderIsGiven(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run, Provider: func() contract.Provider { return nil }}}, call(`{"task":"a"}`))
	// The mock model is not a registered provider, so it cannot be opened by name.
	if text, isErr := h.run(); !isErr || !strings.Contains(text, "cannot start the subagent") {
		t.Errorf("%q %v", text, isErr)
	}
}

func TestUserAgentsReplaceBuiltinsAndAreListedForTheModel(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"agent":"scout","task":"a"}`))
	dir := filepath.Join(h.home, "agents")
	agentFile(t, dir, "scout", "name: scout\ndescription: My own scout\ntools: read, bash", "Mine.")
	agentFile(t, dir, "reviewer", "name: reviewer\ndescription: Reviews code\ntools: read, grep", "Review.")
	writeFile(t, filepath.Join(dir, "broken.md"), "no front matter at all")
	h.run()
	if got := toolNames(r.options()[0]); !slices.Equal(got, []string{"read", "bash"}) {
		t.Errorf("the user's scout did not replace the built-in: %v", got)
	}
	// The system prompt names the agents, so the model can ask for one.
	var section string
	for _, m := range h.parent.Requests()[0].Messages {
		if sm, ok := m.(*contract.SystemMessage); ok {
			for _, s := range sm.Sections {
				if s.Name == "ext:subagent" {
					section = s.Text
				}
			}
		}
	}
	for _, want := range []string{"- scout: My own scout", "- reviewer: Reviews code (read-only)"} {
		if !strings.Contains(section, want) {
			t.Errorf("agent list %q lacks %q", section, want)
		}
	}
}

func TestProjectAgentsNeedTheUsersApprovalOncePerSession(t *testing.T) {
	setupProject := func(h *harness) {
		agentFile(t, filepath.Join(h.dir, ".larp", "agents"), "audit", "name: audit\ndescription: Audits the repo\ntools: read, grep", "Audit.")
	}
	args := `{"agent":"audit","task":"a","agentScope":"project"}`

	t.Run("allow always asks once", func(t *testing.T) {
		var asked []contract.ApprovalRequest
		ap := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			asked = append(asked, req)
			return contract.ApprovalResponse{Choice: contract.AllowAlways}, nil
		})
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: ap}, call(args), call(args))
		setupProject(h)
		h.run()
		if len(asked) != 1 || asked[0].ToolName != "subagent" || !strings.Contains(asked[0].Message, "audit.md") || len(r.options()) != 2 {
			t.Errorf("asked %d times, %d runs; request %+v", len(asked), len(r.options()), asked)
		}
		if got := asked[0].Offers(); !slices.Equal(got, []contract.ApprovalChoice{contract.AllowOnce, contract.AllowAlways, contract.Deny}) {
			t.Errorf("offers %v", got)
		}
	})
	t.Run("allow once asks every time", func(t *testing.T) {
		n := 0
		ap := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			n++
			return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
		})
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: ap}, call(args), call(args))
		setupProject(h)
		h.run()
		if n != 2 || len(r.options()) != 2 {
			t.Errorf("asked %d times, %d runs", n, len(r.options()))
		}
	})
	t.Run("denied", func(t *testing.T) {
		ap := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{Choice: contract.Deny}, nil
		})
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: ap}, call(args))
		setupProject(h)
		if text, isErr := h.run(); !isErr || !strings.Contains(text, "declined") || len(r.options()) != 0 {
			t.Errorf("%q %v, %d runs", text, isErr, len(r.options()))
		}
	})
	t.Run("the approver fails", func(t *testing.T) {
		ap := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{}, errors.New("window closed")
		})
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: ap}, call(args))
		setupProject(h)
		if text, isErr := h.run(); !isErr || !strings.Contains(text, "window closed") || len(r.options()) != 0 {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("no one to ask", func(t *testing.T) {
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(args))
		setupProject(h)
		if text, isErr := h.run(); !isErr || !strings.Contains(text, "no one can be asked") || len(r.options()) != 0 {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("user scope never reads the project's agents", func(t *testing.T) {
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"agent":"audit","task":"a"}`))
		setupProject(h)
		if text, isErr := h.run(); !isErr || !strings.Contains(text, `unknown agent "audit"`) {
			t.Errorf("%q %v", text, isErr)
		}
	})
	t.Run("both scopes: the project's agent replaces the user's of the same name", func(t *testing.T) {
		ap := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
		})
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}, approver: ap}, call(`{"agent":"audit","task":"a","agentScope":"both"}`))
		agentFile(t, filepath.Join(h.home, "agents"), "audit", "name: audit\ndescription: User audit\ntools: bash", "User.")
		setupProject(h)
		h.run()
		if got := toolNames(r.options()[0]); !slices.Equal(got, []string{"read", "grep"}) {
			t.Errorf("tools %v: the project's definition should win", got)
		}
	})
	t.Run("builtin agents never need approval", func(t *testing.T) {
		r := &runner{}
		h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"a","agentScope":"project"}`))
		if text, isErr := h.run(); isErr {
			t.Errorf("%q", text)
		}
	})
}

func TestNoRunnerMeansNoTool(t *testing.T) {
	h := newHarness(t, setup{opts: subagent.Options{}}, call(`{"task":"a"}`))
	text, isErr := h.run()
	if !isErr || !strings.Contains(strings.ToLower(text), "subagent") {
		t.Errorf("%q %v", text, isErr)
	}
}

func TestToolDetailsListEveryChild(t *testing.T) {
	r := &runner{}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"tasks":[{"task":"a"},{"task":"b"}]}`))
	h.run()
	var d subagent.Details
	found := false
	for _, m := range h.agent.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok && len(tr.Details) > 0 {
			if err := json.Unmarshal(tr.Details, &d); err != nil {
				t.Fatal(err)
			}
			found = true
		}
	}
	if !found || d.Mode != "parallel" || len(d.Children) != 2 || d.Children[0].Task != "a" || d.Children[1].Task != "b" {
		t.Errorf("details %+v (found %v)", d, found)
	}
}

func TestProgressReachesTheParent(t *testing.T) {
	r := &runner{reply: func(_ int, o contract.TaskOptions) contract.TaskResult {
		o.OnEvent(&contract.ToolExecutionStart{ToolName: "grep", Args: json.RawMessage(`{"pattern":"` + strings.Repeat("x", 300) + `"}`)})
		return done("ok")
	}}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"task":"find things"}`))
	var updates []string
	var statuses []subagent.Status
	h.agent.Subscribe(func(e contract.Event) {
		u, ok := e.(*contract.ToolExecutionUpdate)
		switch {
		case !ok:
		case u.Update.Kind == contract.UpdateProgress:
			updates = append(updates, u.Update.Message)
		case u.Update.Kind == contract.UpdateDetails:
			var su subagent.StatusUpdate
			if err := json.Unmarshal(u.Update.Details, &su); err != nil {
				t.Error(err)
			}
			statuses = append(statuses, su.Child)
		}
	})
	h.run()
	if len(updates) != 2 || updates[0] != "scout started: find things" || !strings.HasPrefix(updates[1], "scout: grep {") || !strings.HasSuffix(updates[1], "…") {
		t.Errorf("updates %q", updates)
	}
	// The structured status (TUI-023): running, its last tool, then done.
	if len(statuses) != 3 || statuses[0].State != "running" || statuses[0].Tag != "scout" || statuses[0].Task != "find things" ||
		statuses[1].LastTool != "grep" || statuses[2].State != "done" {
		t.Errorf("statuses %+v", statuses)
	}
}

func TestAbortedBeforeAChildStarts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 8)
	r := &runner{reply: func(int, contract.TaskOptions) contract.TaskResult {
		started <- struct{}{}
		<-ctx.Done()
		return failed(contract.EndAborted, "")
	}}
	var tasks []string
	for i := 0; i < 6; i++ {
		tasks = append(tasks, `{"task":"t"}`)
	}
	h := newHarness(t, setup{opts: subagent.Options{Run: r.run}}, call(`{"tasks":[`+strings.Join(tasks, ",")+`]}`))
	run, err := h.agent.PromptText(ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	cancel()
	run.Wait()
	// A run cut short is recorded in the session too, so its cost is not lost.
	if len(h.children()) == 0 {
		t.Error("no child was recorded")
	}
}
