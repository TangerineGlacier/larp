package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// EndTimeout is a TaskResult.EndReason only: TaskOptions.Timeout expired.
const EndTimeout EndReason = "timeout"

// TaskOptions configures headless.RunTask, the programmatic API used by benchmarks.
type TaskOptions struct {
	// Prompt is the task. Images are attached to the same user message.
	Prompt string
	Images []*ImageBlock
	// CWD is the working directory for tools.
	CWD      string
	Provider Provider
	// Tools are the available tools; nil means all built-in tools.
	Tools []Tool
	// MaxTurns caps the run; 0 means 50.
	MaxTurns int
	// Timeout cancels the run; 0 means no timeout.
	Timeout    time.Duration
	Extensions []Extension
	// SystemPrompt replaces the base instructions when set. Tool notes, the repository's
	// AGENTS.md files and the environment part are still added.
	SystemPrompt string
	// Env is the execution backend; nil means the local machine rooted at CWD.
	Env ExecEnv
	// Persist writes a JSONL session (under $LARP_HOME) when true; otherwise the session
	// is kept in memory.
	Persist bool
	// Session is the session the run writes to, for a caller that keeps it (a subagent's session
	// is linked from its parent's). It takes the place of Persist; nil means Persist decides.
	Session Session
	// Approver answers the questions the extensions' BeforeToolCall hooks ask (a permission
	// layer's Ask). nil means no one can be asked, and such calls are refused.
	Approver Approver
	// OnEvent is called for every event as it happens, in addition to collection.
	OnEvent func(Event)
	// Logger receives engine diagnostics; nil discards them.
	Logger *slog.Logger
}

// TaskRunner runs one task to completion, as headless.RunTask does. The subagent tool takes one, so
// that it need not import the engine's headless runner.
type TaskRunner func(ctx context.Context, opts TaskOptions) TaskResult

// TaskResult is the outcome of headless.RunTask.
type TaskResult struct {
	// FinalMessage is the last assistant message, if any.
	FinalMessage *AssistantMessage `json:"finalMessage,omitempty"`
	// Events is every event of the run, in order.
	Events []Event `json:"events"`
	// Usage is the run's cumulative token usage and cost.
	Usage         Usage     `json:"usage"`
	DurationMs    int64     `json:"durationMs"`
	ToolCallCount int       `json:"toolCallCount"`
	EndReason     EndReason `json:"endReason"`
	// Messages is the full conversation, including the prompt.
	Messages  Messages `json:"messages"`
	SessionID string   `json:"sessionId,omitempty"`
	// Error describes why the run failed when EndReason is EndError.
	Error string `json:"error,omitempty"`
}

// UnmarshalJSON decodes Events with UnmarshalEvent.
func (r *TaskResult) UnmarshalJSON(data []byte) error {
	type plain TaskResult
	var raw struct {
		plain
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*r = TaskResult(raw.plain)
	r.Events = make([]Event, 0, len(raw.Events))
	for i, re := range raw.Events {
		e, err := UnmarshalEvent(re)
		if err != nil {
			return fmt.Errorf("events[%d]: %w", i, err)
		}
		r.Events = append(r.Events, e)
	}
	return nil
}
