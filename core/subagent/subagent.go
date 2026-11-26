// Package subagent adds pi's "subagent" tool: the model hands work to a child agent that has its
// own context and returns only its final report. The tool follows pi's example extension, so
// sessions and agent definitions move between pi and larp: a call is one agent and task, a list of
// tasks run side by side, or a chain whose steps pass their output on as {previous}.
//
// A child is an ordinary agent run through the engine's headless runner, with its own session file
// that names its parent's. It runs under the parent's permission layer (Options.Inherit): the same
// mode, rules and classifier judge every call it makes, and the questions that layer asks reach
// the same person through the parent's approver, marked with the child's name. A child never gets
// the subagent tool, so there is one level.
package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// ToolName is the name of the tool, as in pi's example extension.
const ToolName = "subagent"

// SessionNamePrefix starts the name of every child's session, which front ends leave out of their
// session lists and of "continue the latest session".
const SessionNamePrefix = "subagent: "

const (
	// MaxTasks is the most tasks one call may run (pi's limit).
	MaxTasks = 8
	// maxParallel is how many of them run at once.
	maxParallel = 4
	// DefaultMaxTurns caps a child when Options.MaxTurns is 0.
	DefaultMaxTurns = 30
	defaultTimeout  = 10 * time.Minute
	maxReportBytes  = 50 * 1024
	maxProgressArgs = 100
)

const basePrompt = `You are a subagent working for another coding agent. Complete the task you are given using your tools, then reply with a concise final report: what you did, what you found, and anything the caller must know (file paths, command results, open problems). Your final message is the only thing the caller sees. Do not ask questions; make reasonable assumptions and state them. If a tool call is declined, do not retry or work around it: stop and report exactly what was declined and why you needed it.`

// Parent is what the extension knows of the agent that starts a child, for Options.Inherit.
type Parent struct {
	// CustomEntries reads the parent's session entries of one custom type (its permission grants).
	CustomEntries func(customType string) []json.RawMessage
	// Messages is the parent's conversation as of its latest request.
	Messages contract.Messages
}

// Options configures the extension.
type Options struct {
	// Run starts a child; headless.RunTask. Nil means the tool is not offered.
	Run contract.TaskRunner
	// Home is $LARP_HOME: user-level agents are read from Home/agents.
	Home string
	// Provider returns the parent's current model, which an agent that names none runs on. Nil
	// opens the model the tool call was made with.
	Provider func() contract.Provider
	// Resolve turns an agent's model reference ("provider/id", "tier:small") into a provider.
	// Nil means agents that name a model cannot run.
	Resolve func(ref string) (contract.Provider, error)
	// Inherit returns the extensions every child gets, beyond its tools: the parent's permission
	// layer (Layer.ForChild) first, so the child can do nothing the parent could not, then the
	// decision layer and prompt-cache breakpoints.
	Inherit func(p Parent) []contract.Extension
	// NewSession makes the session a child writes to, named name; nil means children are not
	// saved. A failure is logged and the child runs unsaved.
	NewSession func(ctx context.Context, cwd, name string) (contract.Session, error)
	// Builtin configures the built-in tools children get.
	Builtin builtin.Options
	// MaxTurns caps a child; 0 means 30.
	MaxTurns int
	// CurrentMaxTurns, when set, is asked as each child starts and wins over MaxTurns when it
	// returns more than 0, so a changed setting applies to the next child.
	CurrentMaxTurns func() int
	// Timeout caps a child; 0 means 10 minutes.
	Timeout time.Duration
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
}

// Extension registers the subagent tool on every agent it is set up on.
type Extension struct{ opts Options }

// New returns the extension.
func New(opts Options) *Extension {
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = DefaultMaxTurns
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	return &Extension{opts: opts}
}

// Name implements contract.Extension.
func (*Extension) Name() string { return "subagent" }

// parentState is what one parent agent's tool remembers between calls.
type parentState struct {
	mu       sync.Mutex
	messages contract.Messages
	trusted  bool // the person allowed this project's agents for the session
}

func (s *parentState) setMessages(m contract.Messages) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = slices.Clone(m)
}

func (s *parentState) snapshot() contract.Messages {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.messages
}

// Setup implements contract.Extension: each agent gets its own tool, so a child's links and the
// trust the person gave belong to that agent's session.
func (e *Extension) Setup(api contract.ExtensionAPI) error {
	if e.opts.Run == nil {
		return nil
	}
	st := &parentState{}
	api.PrepareRequest(func(_ context.Context, rs *contract.RequestState) error {
		st.setMessages(rs.Messages)
		return nil
	})
	api.SystemPrompt(func(context.Context, contract.PromptContext) ([]contract.Section, error) {
		return []contract.Section{{Name: "ext:subagent", Text: e.agentList()}}, nil
	})
	t := tool.New(spec, func(ctx context.Context, p params, tc *contract.ToolContext) (contract.ToolResult, error) {
		return e.run(ctx, api, st, p, tc), nil
	}).WithConcurrency(e.concurrency)
	return api.Tools().Add(t)
}

// agentList tells the model which agents there are to name.
func (e *Extension) agentList() string {
	var b strings.Builder
	b.WriteString("Agents for the subagent tool (a call that names none runs " + DefaultAgent + "):\n")
	for _, a := range e.userAgents() {
		fmt.Fprintf(&b, "- %s: %s", a.Name, a.Description)
		if a.ReadOnly() {
			b.WriteString(" (read-only)")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// userAgents are the built-in agents and those in Home/agents, a user's replacing a built-in of
// the same name.
func (e *Extension) userAgents() []Agent {
	out := builtinAgents()
	if e.opts.Home != "" {
		out = overlay(out, loadAgents(filepath.Join(e.opts.Home, "agents"), SourceUser, e.warn))
	}
	return out
}

func overlay(base, over []Agent) []Agent {
	for _, a := range over {
		i := slices.IndexFunc(base, func(b Agent) bool { return b.Name == a.Name })
		if i >= 0 {
			base[i] = a
		} else {
			base = append(base, a)
		}
	}
	return base
}

func (e *Extension) warn(msg string) { e.opts.Logger.Warn(msg) }

// catalog returns the agents a call can name: with scope "" or "user" the built-in and user
// agents; "project" the built-in and the project's (<cwd>/.larp/agents); "both" all three.
func (e *Extension) catalog(cwd, scope string) ([]Agent, error) {
	var out []Agent
	switch scope {
	case "", "user":
		return e.userAgents(), nil
	case "project":
		out = builtinAgents()
	case "both":
		out = e.userAgents()
	default:
		return nil, fmt.Errorf(`agentScope must be "user", "project" or "both", not %q`, scope)
	}
	return overlay(out, loadAgents(filepath.Join(cwd, ".larp", "agents"), SourceProject, e.warn)), nil
}

// params is the tool's arguments, pi's: one agent and task, tasks, or a chain.
type params struct {
	Agent string     `json:"agent,omitempty"`
	Task  string     `json:"task,omitempty"`
	Tasks []taskItem `json:"tasks,omitempty"`
	Chain []taskItem `json:"chain,omitempty"`
	// AgentScope is "user" (the default), "project" or "both".
	AgentScope string `json:"agentScope,omitempty"`
	// ConfirmProjectAgents is accepted for pi's sake and ignored: project agents are always
	// confirmed, once per session.
	ConfirmProjectAgents *bool  `json:"confirmProjectAgents,omitempty"`
	Cwd                  string `json:"cwd,omitempty"`
}

type taskItem struct {
	Agent string `json:"agent,omitempty"`
	Task  string `json:"task"`
	Cwd   string `json:"cwd,omitempty"`
}

const (
	modeSingle   = "single"
	modeParallel = "parallel"
	modeChain    = "chain"
)

// plan checks the arguments and returns the mode and the work, with the default agent filled in.
func (p params) plan() (mode string, items []taskItem, err error) {
	n := 0
	for _, set := range []bool{p.Task != "", len(p.Tasks) > 0, len(p.Chain) > 0} {
		if set {
			n++
		}
	}
	if n != 1 {
		return "", nil, fmt.Errorf("give exactly one of task (with an optional agent), tasks or chain")
	}
	switch {
	case p.Task != "":
		mode, items = modeSingle, []taskItem{{Agent: p.Agent, Task: p.Task}}
	case len(p.Tasks) > 0:
		mode, items = modeParallel, slices.Clone(p.Tasks)
	default:
		mode, items = modeChain, slices.Clone(p.Chain)
	}
	if len(items) > MaxTasks {
		return "", nil, fmt.Errorf("at most %d tasks per call, not %d", MaxTasks, len(items))
	}
	if p.Cwd != "" {
		return "", nil, fmt.Errorf("cwd is not supported: subagents run in the session's working directory")
	}
	for i := range items {
		switch {
		case strings.TrimSpace(items[i].Task) == "":
			return "", nil, fmt.Errorf("task %d is empty", i+1)
		case items[i].Cwd != "":
			return "", nil, fmt.Errorf("cwd is not supported: subagents run in the session's working directory")
		case items[i].Agent == "":
			items[i].Agent = DefaultAgent
		}
	}
	return mode, items, nil
}

// pick finds each item's agent in the catalog.
func pick(cat []Agent, items []taskItem) ([]Agent, error) {
	out := make([]Agent, len(items))
	for i, it := range items {
		j := slices.IndexFunc(cat, func(a Agent) bool { return a.Name == it.Agent })
		if j < 0 {
			names := make([]string, len(cat))
			for k, a := range cat {
				names[k] = a.Name
			}
			return nil, fmt.Errorf("unknown agent %q; available agents: %s", it.Agent, strings.Join(names, ", "))
		}
		out[i] = cat[j]
	}
	return out, nil
}

// concurrency lets calls that only read run side by side; a call that can write runs alone, so
// the questions its children ask arrive one at a time.
func (e *Extension) concurrency(p params, tc *contract.ToolContext) contract.Concurrency {
	_, items, err := p.plan()
	if err != nil {
		return tool.Exclusive()
	}
	cat, err := e.catalog(tc.CWD, p.AgentScope)
	if err != nil {
		return tool.Exclusive()
	}
	agents, err := pick(cat, items)
	if err != nil || slices.ContainsFunc(agents, func(a Agent) bool { return !a.ReadOnly() }) {
		return tool.Exclusive()
	}
	return tool.Shared()
}

const schema = `{
  "type": "object",
  "properties": {
    "agent": {"type": "string", "description": "Name of the agent to run (single mode). Default: scout, a read-only code searcher."},
    "task": {"type": "string", "description": "The complete task for the agent (single mode). It starts with no context: include file paths, constraints and what the report must contain."},
    "tasks": {"type": "array", "description": "Up to 8 tasks to run side by side, each {agent, task}. Agents that can write run one at a time.",
      "items": {"type": "object", "properties": {"agent": {"type": "string"}, "task": {"type": "string"}, "cwd": {"type": "string"}}, "required": ["task"]}},
    "chain": {"type": "array", "description": "Up to 8 tasks run one after another, each {agent, task}; {previous} in a task is replaced by the previous step's report.",
      "items": {"type": "object", "properties": {"agent": {"type": "string"}, "task": {"type": "string"}, "cwd": {"type": "string"}}, "required": ["task"]}},
    "agentScope": {"type": "string", "description": "Which agent definitions to use: user (default), project (.larp/agents, which the user must approve) or both."},
    "confirmProjectAgents": {"type": "boolean"},
    "cwd": {"type": "string"}
  }
}`

const description = `Delegate work to subagents: separate agents with their own context that return only a final report. Use one for self-contained work that would fill your context with detail (searching a large codebase, investigating a bug, reading many files). Give exactly one of: task (one agent), tasks (several side by side) or chain (in order, {previous} carries the last report on). A subagent knows nothing of this conversation, so the task must be complete. Do not use it for work of one or two tool calls.`

var spec = contract.ToolSpec{Name: ToolName, Description: description, InputSchema: json.RawMessage(schema)}

// run executes one call.
func (e *Extension) run(ctx context.Context, api contract.ExtensionAPI, st *parentState, p params, tc *contract.ToolContext) contract.ToolResult {
	mode, items, err := p.plan()
	if err != nil {
		return tool.Fail(err.Error())
	}
	cat, err := e.catalog(tc.CWD, p.AgentScope)
	if err != nil {
		return tool.Fail(err.Error())
	}
	agents, err := pick(cat, items)
	if err != nil {
		return tool.Fail(err.Error())
	}
	if err := e.confirmProject(ctx, st, tc, agents); err != nil {
		return tool.Fail(err.Error())
	}

	children, reports := make([]Child, len(items)), make([]string, len(items))
	prompts := make([]string, len(items))
	for i := range items {
		prompts[i] = items[i].Task
	}
	failed := 0
	run := func(i int) {
		c, report := e.child(ctx, api, st, tc, agents[i], prompts[i], items[i].Task, len(items) > 1, i)
		children[i], reports[i] = c, report
	}
	switch mode {
	case modeChain:
		prev := ""
		for i := range items {
			prompts[i] = strings.ReplaceAll(items[i].Task, "{previous}", prev)
			run(i)
			if children[i].Error != "" {
				failed = 1
				children, reports = children[:i+1], reports[:i+1]
				break
			}
			prev = reports[i]
		}
	default:
		width := min(len(items), maxParallel)
		if slices.ContainsFunc(agents, func(a Agent) bool { return !a.ReadOnly() }) {
			width = 1 // an agent that can write runs alone
		}
		sem := make(chan struct{}, width)
		var wg sync.WaitGroup
		for i := range items {
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					children[i] = Child{Agent: agents[i].Name, Task: label(items[i].Task), EndReason: "aborted", Error: "aborted before the subagent started"}
					return
				}
				run(i)
			}()
		}
		wg.Wait()
		for _, c := range children {
			if c.Error != "" {
				failed++
			}
		}
	}
	return result(mode, children, reports, failed)
}

// result assembles what the model sees: the reports, each with a one-line usage note.
func result(mode string, children []Child, reports []string, failed int) contract.ToolResult {
	var b strings.Builder
	for i, c := range children {
		body := reports[i]
		if c.Error != "" {
			body = "[failed] " + c.Error
			if reports[i] != "" {
				body += "\nLast message:\n" + reports[i]
			}
		}
		if len(children) > 1 {
			fmt.Fprintf(&b, "### %d. %s: %s\n", i+1, c.Agent, c.Task)
		}
		b.WriteString(strings.TrimSpace(body))
		fmt.Fprintf(&b, "\n\n%s\n", c.note())
		if i < len(children)-1 {
			b.WriteString("\n")
		}
	}
	text := strings.TrimSpace(b.String())
	var out contract.ToolResult
	switch {
	case mode == modeChain && failed > 0:
		out = tool.Fail(fmt.Sprintf("The chain stopped at step %d.\n\n%s", len(children), text))
	case failed > 0 && failed == len(children):
		out = tool.Fail(text)
	default:
		out = tool.Text(text) // some tasks failed, and say so: the others' reports are still useful
	}
	return tool.WithDetails(out, Details{Mode: mode, Children: children})
}

// child runs one agent on one task (prompt, which shown is the task as the model wrote it) and returns what
// happened and its report.
func (e *Extension) child(ctx context.Context, api contract.ExtensionAPI, st *parentState, tc *contract.ToolContext, a Agent, prompt, shown string, many bool, idx int) (Child, string) {
	c := Child{Agent: a.Name, Task: label(shown)}
	tag := a.Name
	if many {
		tag = fmt.Sprintf("%s #%d", a.Name, idx+1)
	}
	prov, err := e.provider(tc, a)
	if err != nil {
		c.EndReason, c.Error = "error", "cannot start the subagent: "+err.Error()
		return c, ""
	}
	c.Model = prov.Info().Provider + "/" + prov.Info().ID

	var sess contract.Session
	if e.opts.NewSession != nil {
		if sess, err = e.opts.NewSession(ctx, tc.CWD, SessionNamePrefix+a.Name+": "+c.Task); err != nil {
			e.opts.Logger.Warn("the subagent's session could not be created; it runs unsaved", "err", err)
			sess = nil
		} else {
			c.Session = sess.Header().ID
		}
	}
	var approver contract.Approver
	if tc.Approver != nil {
		approver = labelled{next: tc.Approver, label: "Subagent " + tag}
	}
	var exts []contract.Extension
	if e.opts.Inherit != nil {
		exts = e.opts.Inherit(Parent{CustomEntries: api.CustomEntries, Messages: st.snapshot()})
	}
	tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: fmt.Sprintf("%s started: %s", tag, c.Task)})
	status := Status{Index: idx, Tag: tag, Task: c.Task, State: "running"}
	var statusMu sync.Mutex // OnEvent may be called from the child's goroutines
	sendStatus := func(change func(*Status)) {
		statusMu.Lock()
		change(&status)
		data, err := json.Marshal(StatusUpdate{Child: status})
		statusMu.Unlock()
		if err == nil {
			tc.Update(contract.ToolUpdate{Kind: contract.UpdateDetails, Details: data})
		}
	}
	sendStatus(func(*Status) {})

	maxTurns := e.opts.MaxTurns
	if e.opts.CurrentMaxTurns != nil {
		if n := e.opts.CurrentMaxTurns(); n > 0 {
			maxTurns = n
		}
	}
	res := e.opts.Run(ctx, contract.TaskOptions{
		Prompt:       prompt,
		CWD:          tc.CWD,
		Env:          tc.Env,
		Provider:     prov,
		Tools:        e.tools(a),
		MaxTurns:     maxTurns,
		Timeout:      e.opts.Timeout,
		Extensions:   exts,
		SystemPrompt: strings.TrimSpace(basePrompt + "\n\n" + a.Prompt),
		Session:      sess,
		Approver:     approver,
		Logger:       e.opts.Logger,
		OnEvent: func(ev contract.Event) {
			switch ev := ev.(type) {
			case *contract.ToolExecutionStart:
				tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: fmt.Sprintf("%s: %s %s", tag, ev.ToolName, shorten(string(ev.Args), maxProgressArgs))})
				sendStatus(func(s *Status) { s.LastTool = ev.ToolName })
			case *contract.TurnStart:
				sendStatus(func(s *Status) { s.Turns = ev.Turn })
			case *contract.UsageReport:
				sendStatus(func(s *Status) { s.Tokens = ev.Cumulative.InputTokens + ev.Cumulative.OutputTokens })
			}
		},
	})
	if res.SessionID != "" {
		c.Session = res.SessionID
	}
	c.EndReason, c.ToolCalls, c.DurationMs, c.Usage = string(res.EndReason), res.ToolCallCount, res.DurationMs, res.Usage
	defer sendStatus(func(s *Status) {
		s.State = "done"
		if c.Error != "" {
			s.State = "failed"
		}
		s.Tokens = c.Usage.InputTokens + c.Usage.OutputTokens
	})
	report := finalText(res.FinalMessage)
	switch res.EndReason {
	case contract.EndCompleted, "hook":
		if report == "" {
			report = "(the subagent finished without a report)"
		}
	case contract.EndMaxTurns:
		report = strings.TrimSpace(report + fmt.Sprintf("\n\n[The subagent stopped after reaching its turn limit (%d); the work may be incomplete.]", maxTurns))
	default:
		c.Error = fmt.Sprintf("the subagent ended with %q", res.EndReason)
		if res.Error != "" {
			c.Error += ": " + res.Error
		}
	}
	// The link and the usage go in the parent's session, so the child's session can be found and its
	// cost is part of the parent's totals, also when the run was aborted.
	if data, err := json.Marshal(c); err == nil {
		if err := api.AppendEntry(context.WithoutCancel(ctx), EntryType, data); err != nil {
			e.opts.Logger.Warn("could not record the subagent in the session", "err", err)
		}
	}
	return c, report
}

// provider is the model a child runs on: the agent's own, else the parent's.
func (e *Extension) provider(tc *contract.ToolContext, a Agent) (contract.Provider, error) {
	if a.Model != "" {
		if e.opts.Resolve == nil {
			return nil, fmt.Errorf("agent %s names the model %q, and models cannot be chosen here", a.Name, a.Model)
		}
		return e.opts.Resolve(a.Model)
	}
	if e.opts.Provider != nil {
		if p := e.opts.Provider(); p != nil {
			return p, nil
		}
	}
	return contract.OpenProvider(tc.Model.Provider, tc.Model.ID)
}

// tools is the built-in tools an agent gets.
func (e *Extension) tools(a Agent) []contract.Tool {
	all := builtin.All(e.opts.Builtin)
	if a.Tools == nil {
		return all
	}
	var out []contract.Tool
	for _, t := range all {
		if slices.Contains(a.Tools, t.Spec().Name) {
			out = append(out, t)
		}
	}
	return out
}

// confirmProject asks the person, once per session, before agents the project defines run: they
// are prompts the repository controls, which can tell the model to read files and run commands.
func (e *Extension) confirmProject(ctx context.Context, st *parentState, tc *contract.ToolContext, agents []Agent) error {
	var files []string
	for _, a := range agents {
		if a.Source == SourceProject && !slices.Contains(files, a.Path) {
			files = append(files, a.Path)
		}
	}
	st.mu.Lock()
	trusted := st.trusted
	st.mu.Unlock()
	if len(files) == 0 || trusted {
		return nil
	}
	if tc.Approver == nil {
		return fmt.Errorf("this call uses subagents the project defines (%s), which need the user's approval, and no one can be asked here", strings.Join(files, ", "))
	}
	resp, err := tc.Approver.Approve(ctx, contract.ApprovalRequest{
		ToolCallID: tc.ToolCallID, ToolName: ToolName,
		Title:   "Run subagents this project defines?",
		Message: "Their definitions are prompts the repository controls:\n" + strings.Join(files, "\n"),
		Tier:    "high",
		Options: []contract.ApprovalChoice{contract.AllowOnce, contract.AllowAlways, contract.Deny},
		Rule:    "subagents defined by this project",
	})
	if err != nil {
		return fmt.Errorf("the subagent definitions could not be approved: %w", err)
	}
	switch resp.Choice {
	case contract.AllowOnce:
	case contract.AllowAlways:
		st.mu.Lock()
		st.trusted = true
		st.mu.Unlock()
	default:
		return fmt.Errorf("the user declined to run the project's subagents; do not try again, use a built-in or user agent")
	}
	return nil
}

func finalText(m *contract.AssistantMessage) string {
	if m == nil {
		return ""
	}
	var sb strings.Builder
	for _, b := range m.Content {
		if t, ok := b.(*contract.TextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	return truncate(strings.TrimSpace(sb.String()), maxReportBytes)
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n[report truncated]"
}

// label is a task as one short line.
func label(task string) string { return shorten(task, 60) }

func shorten(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
