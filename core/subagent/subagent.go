// Package subagent adds a "task" tool that runs a self-contained child agent and returns its
// final report. The child gets the parent's execution environment and the built-in tools; any
// extensions in Options.Extensions (typically the approval gate) are applied to it, so it cannot
// do anything the parent could not do without asking.
package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/tool"	
)

// ToolName is the name of the tool the extension registers.
const ToolName = "task"

const (
	defaultMaxTurns      = 30
	defaultTimeout       = 10 * time.Minute
	defaultMaxConcurrent = 4
	maxResultBytes       = 32 * 1024
	maxProgressArgs      = 100
)

const defaultSystemPrompt = `You are a subagent working for another coding agent. Complete the task you are given using your tools, then reply with a concise final report: what you did, what you found, and anything the caller must know (file paths, command results, open problems). Your final message is the only thing the caller sees. Do not ask questions; make reasonable assumptions and state them. If a tool call is declined, do not retry or work around it: stop and report exactly what was declined and why you needed it.`

// Options configures the extension. The zero value is usable.
// Options configures the extension. The zero value is usable.
type Options struct {
	// Provider is the model the child uses. Nil means the parent's current model, opened with
	// contract.OpenProvider (which fails for providers that are not registered, such as mocks).
	Provider contract.Provider
	// Extensions are applied to every child. Do not put an approval gate here; use Gate.
	Extensions []contract.Extension
	// Gate is the parent's approval gate. Without Supervise, children share it, so the person is
	// asked about their changes. A gate that cannot ask anyone (print mode) is shared either way.
	Gate *approval.Gate
	// Supervise gives each child its own gate that sends ordinary write and edit calls to
	// Supervisor and everything else to the person. The parent gate's mode, and the tools it
	// already allows, still apply.
	Supervise bool
	// Supervisor decides the calls above. Nil means ModelSupervisor on the child's model.
	Supervisor Supervisor
	// SuperviseBash lets the supervisor also decide ordinary bash calls (RiskChange). Off by
	// default: the classifier reads only the command text.
	SuperviseBash bool
	// MaxTurns caps a child; 0 means 30. A call may ask for fewer, never more.
	MaxTurns int
	// Timeout caps a child; 0 means 10 minutes.
	Timeout time.Duration
	// Parallel lets several task calls of one turn run at the same time. Off by default:
	// children can write files, and approval questions would arrive concurrently.
	Parallel bool
	// MaxConcurrent bounds running children when Parallel is set; 0 means 4.
	MaxConcurrent int
	// SystemPrompt replaces the child's base instructions.
	SystemPrompt string
	// Logger receives the child's engine diagnostics; nil discards them.
	Logger *slog.Logger
}

// Extension registers the task tool.
type Extension struct {
	opts Options
	sem  chan struct{}
}

// New returns the extension.
func New(opts Options) *Extension {
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = defaultMaxTurns
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.SystemPrompt == "" {
		opts.SystemPrompt = defaultSystemPrompt
	}
	e := &Extension{opts: opts}
	if opts.Parallel {
		n := opts.MaxConcurrent
		if n <= 0 {
			n = defaultMaxConcurrent
		}
		e.sem = make(chan struct{}, n)
	}
	return e
}

// Name implements contract.Extension.
func (*Extension) Name() string { return "subagent" }

// Setup implements contract.Extension.
func (e *Extension) Setup(api contract.ExtensionAPI) error {
	return api.Tools().Add(e.Tool())
}

type params struct {
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	MaxTurns    int    `json:"maxTurns,omitempty"`
}

// Details is the structured data attached to a task result, for UIs.
type Details struct {
	Description string         `json:"description"`
	EndReason   string         `json:"endReason"`
	ToolCalls   int            `json:"toolCalls"`
	DurationMs  int64          `json:"durationMs"`
	Usage       contract.Usage `json:"usage"`
}

const schema = `{
  "type": "object",
  "properties": {
    "description": {"type": "string", "description": "A short (3-8 words) label for the task, shown to the user."},
    "prompt": {"type": "string", "description": "The complete task for the subagent. It starts with no context: include file paths, constraints and what the final report must contain."},
    "maxTurns": {"type": "integer", "minimum": 1, "description": "Optional lower limit on the subagent's turns."}
  },
  "required": ["description", "prompt"],
  "additionalProperties": false
}`

const description = `Run a subagent: a separate agent with its own context and the same tools as you. Use it for self-contained work that would fill your context with detail (searching a large codebase, investigating a bug, a multi-file refactor of one area). The subagent knows nothing about this conversation, so the prompt must be complete. It returns only its final report. Do not use it for work that takes one or two tool calls.`

// Tool returns the task tool.
func (e *Extension) Tool() contract.Tool {
	spec := contract.ToolSpec{
		Name:        ToolName,
		Description: description,
		InputSchema: json.RawMessage(schema),
	}
	t := tool.New(spec, e.run)
	if e.opts.Parallel {
		t = t.WithConcurrency(func(params, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
	}
	return t
}

func (e *Extension) provider(tc *contract.ToolContext) (contract.Provider, error) {
	if e.opts.Provider != nil {
		return e.opts.Provider, nil
	}
	return contract.OpenProvider(tc.Model.Provider, tc.Model.ID)
}

func (e *Extension) run(ctx context.Context, p params, tc *contract.ToolContext) (contract.ToolResult, error) {
	if strings.TrimSpace(p.Prompt) == "" {
		return tool.Fail("prompt must not be empty"), nil
	}
	prov, err := e.provider(tc)
	if err != nil {
		return tool.Fail("cannot start a subagent: " + err.Error()), nil
	}
	if e.sem != nil {
		select {
		case e.sem <- struct{}{}:
			defer func() { <-e.sem }()
		case <-ctx.Done():
			return tool.Fail("aborted before the subagent started"), nil
		}
	}

	maxTurns := e.opts.MaxTurns
	if p.MaxTurns > 0 && p.MaxTurns < maxTurns {
		maxTurns = p.MaxTurns
	}
	label := strings.TrimSpace(p.Description)
	tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: "subagent started: " + label})

	res := headless.RunTask(ctx, contract.TaskOptions{
		Prompt:       p.Prompt,
		CWD:          tc.CWD,
		Env:          tc.Env,
		Provider:     prov,
		MaxTurns:     maxTurns,
		Timeout:      e.opts.Timeout,
		Extensions:   e.childExtensions(prov, p),
		SystemPrompt: e.opts.SystemPrompt,
		Logger:       e.opts.Logger,
		OnEvent: func(ev contract.Event) {
			if s, ok := ev.(*contract.ToolExecutionStart); ok {
				tc.Update(contract.ToolUpdate{
					Kind:    contract.UpdateProgress,
					Message: fmt.Sprintf("subagent: %s %s", s.ToolName, shorten(string(s.Args), maxProgressArgs)),
				})
			}
		},
	})

	reason := string(res.EndReason)
	text := finalText(res.FinalMessage)
	var out contract.ToolResult
	switch {
	case reason == "completed" || reason == "hook":
		if text == "" {
			text = "(the subagent finished without a report)"
		}
		out = tool.Text(text)
	case reason == "max_turns":
		out = tool.Text(strings.TrimSpace(text + fmt.Sprintf("\n\n[The subagent stopped after reaching its turn limit (%d); the work may be incomplete.]", maxTurns)))
	default:
		msg := fmt.Sprintf("The subagent ended with %q.", reason)
		if res.Error != "" {
			msg += " " + res.Error
		}
		if text != "" {
			msg += "\nLast message:\n" + text
		}
		out = tool.Fail(msg)
	}
	return tool.WithDetails(out, Details{
		Description: label,
		EndReason:   reason,
		ToolCalls:   res.ToolCallCount,
		DurationMs:  res.DurationMs,
		Usage:       res.Usage,
	}), nil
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
	return truncate(strings.TrimSpace(sb.String()), maxResultBytes)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n[report truncated]"
}

func shorten(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}