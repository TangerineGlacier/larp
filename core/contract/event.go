package contract

import (
	"encoding/json"
	"fmt"
)

// EventType discriminates events in JSON (the "type" field).
type EventType string

// Event types. docs/events.md documents when each fires and the ordering guarantees.
const (
	EventAgentStart          EventType = "agent_start"
	EventTurnStart           EventType = "turn_start"
	EventMessageStart        EventType = "message_start"
	EventTextDelta           EventType = "text_delta"
	EventThinkingDelta       EventType = "thinking_delta"
	EventToolCallStart       EventType = "tool_call_start"
	EventToolCallArgsDelta   EventType = "tool_call_args_delta"
	EventToolCallEnd         EventType = "tool_call_end"
	EventMessageEnd          EventType = "message_end"
	EventDecision            EventType = "decision"
	EventApprovalRequest     EventType = "approval_request"
	EventApprovalResolved    EventType = "approval_resolved"
	EventToolExecutionStart  EventType = "tool_execution_start"
	EventToolExecutionUpdate EventType = "tool_execution_update"
	EventToolExecutionEnd    EventType = "tool_execution_end"
	EventUsage               EventType = "usage"
	EventTurnEnd             EventType = "turn_end"
	EventProviderRetry       EventType = "provider_retry"
	EventQueueUpdate         EventType = "queue_update"
	EventCompactionStart     EventType = "compaction_start"
	EventCompactionEnd       EventType = "compaction_end"
	EventError               EventType = "error"
	EventAgentEnd            EventType = "agent_end"
)

// EventMeta is carried by every event. The engine's event bus sets it when the event is
// emitted.
type EventMeta struct {
	// Seq increases by one for every event an Agent emits, across runs.
	Seq int64 `json:"seq"`
	// TS is the emission time as Unix milliseconds.
	TS int64 `json:"ts"`
	// RunID identifies the Prompt or Continue call that produced the event.
	RunID string `json:"runId"`
}

// Meta returns the event metadata.
func (m EventMeta) Meta() EventMeta { return m }

// SetMeta replaces the event metadata. The event bus calls it when stamping events.
func (m *EventMeta) SetMeta(meta EventMeta) { *m = meta }

// Event is one item of the engine's event stream. Every event is JSON-safe: it survives
// json.Marshal followed by UnmarshalEvent unchanged.
//
// The set is closed: only this package can add variants, so a type switch is exhaustive.
type Event interface {
	// Type returns the JSON discriminator.
	Type() EventType
	// Meta returns the sequence number, timestamp, and run ID.
	Meta() EventMeta
	// SetMeta replaces the metadata.
	SetMeta(EventMeta)
	isEvent()
}

// EndReason says why a run ended.
type EndReason string

// Run end reasons.
const (
	EndCompleted EndReason = "completed"
	EndMaxTurns  EndReason = "max_turns"
	// EndHook means a FinishTurn hook ended the run.
	EndHook    EndReason = "hook"
	EndAborted EndReason = "aborted"
	EndError   EndReason = "error"
)

// ErrorSource says which part of the system an ErrorEvent came from.
type ErrorSource string

// Error sources.
const (
	SourceProvider ErrorSource = "provider"
	SourceTool     ErrorSource = "tool"
	SourceHook     ErrorSource = "hook"
	SourceEngine   ErrorSource = "engine"
	SourceSession  ErrorSource = "session"
)

// AgentStart is the first event of every run.
type AgentStart struct {
	EventMeta
	ContractVersion string    `json:"contractVersion"`
	Model           ModelInfo `json:"model"`
	// SessionID is set when the agent persists to a session.
	SessionID string `json:"sessionId,omitempty"`
}

// TurnStart begins a turn: one provider call plus the tool calls it requests.
type TurnStart struct {
	EventMeta
	// Turn counts from 1 within the run.
	Turn int `json:"turn"`
}

// MessageStart announces a message. Assistant messages start with empty content and are
// filled by delta events; user and tool-result messages are complete.
type MessageStart struct {
	EventMeta
	Message Message `json:"message"`
}

// TextDelta appends text to the text block at Index of the streaming assistant message.
type TextDelta struct {
	EventMeta
	MessageID string `json:"messageId"`
	Index     int    `json:"index"`
	Delta     string `json:"delta"`
}

// ThinkingDelta appends reasoning to the thinking block at Index.
type ThinkingDelta struct {
	EventMeta
	MessageID string `json:"messageId"`
	Index     int    `json:"index"`
	Delta     string `json:"delta"`
}

// ToolCallStart announces a tool call being streamed at Index.
type ToolCallStart struct {
	EventMeta
	MessageID  string `json:"messageId"`
	Index      int    `json:"index"`
	ToolCallID string `json:"toolCallId"`
	ToolName   string `json:"toolName"`
}

// ToolCallArgsDelta appends a raw JSON fragment to a streaming tool call's arguments.
type ToolCallArgsDelta struct {
	EventMeta
	MessageID  string `json:"messageId"`
	ToolCallID string `json:"toolCallId"`
	Delta      string `json:"delta"`
}

// ToolCallEnd closes a streamed tool call with its parsed arguments.
type ToolCallEnd struct {
	EventMeta
	MessageID  string          `json:"messageId"`
	ToolCallID string          `json:"toolCallId"`
	Args       json.RawMessage `json:"args"`
	// ArgsError is set when the arguments were not a valid JSON object.
	ArgsError string `json:"argsError,omitempty"`
}

// MessageEnd carries the final, complete message.
type MessageEnd struct {
	EventMeta
	Message Message `json:"message"`
}

// DecisionMade reports what a decision hook (the decision layer, PLAN D0-D3) decided, so UIs
// can show it: "routed to frontier: test failure ignored, p=0.82". A hook in shadow mode
// decides and reports too, with Acted false; it did not act. The full record, with the
// classifier's answers, is a larp.decision entry in the session (ID names it).
//
// It can arrive anywhere inside a run where a hook runs.
type DecisionMade struct {
	EventMeta
	// ID is the decision record's ID in the session; it may be empty.
	ID string `json:"id,omitempty"`
	// Hook names the decision hook: "permission", "route", "escalate", "evict", "compact",
	// "tools", "skills" or "errors".
	Hook string `json:"hook"`
	// Action is what the hook decided or, in shadow mode, would have done ("allow", "ask",
	// "block", "escalate", "route:mid", ...).
	Action string `json:"action"`
	// Acted is true when the hook acted on the decision, and false in shadow mode.
	Acted bool `json:"acted"`
	// Reason is a one-line explanation for people.
	Reason string `json:"reason,omitempty"`
	// Probability is the top probability among the classifier's answers, in [0, 1]. Zero when
	// no classifier ran.
	Probability float64 `json:"probability,omitempty"`
	// Error is set when the classifier failed and the hook fell back to its no-decision
	// behaviour.
	Error string `json:"error,omitempty"`
}

// ApprovalRequested reports that a tool call is waiting for the user's approval: a
// BeforeToolCall hook asked and an Approver is set. It comes after the assistant message
// that made the call and before the call's tool_execution_start, and is always followed by an
// ApprovalResolved for the same call. UIs that answer through the Approver need not use it;
// it is for observers, logs and UIs that mirror another client's dialog.
type ApprovalRequested struct {
	EventMeta
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args,omitempty"`
	Title      string          `json:"title,omitempty"`
	Message    string          `json:"message,omitempty"`
	Tier       string          `json:"tier,omitempty"`
	// Options are the choices offered (ApprovalRequest.Offers).
	Options []ApprovalChoice `json:"options"`
	Rule    string           `json:"rule,omitempty"`
	// TimeoutMs is the approval timeout; zero means none.
	TimeoutMs int64 `json:"timeoutMs,omitempty"`
}

// ApprovalResolved reports how an approval request ended. It is also sent, with no
// approval_request before it, when the call could not be put to anyone (By "no_ui").
type ApprovalResolved struct {
	EventMeta
	ToolCallID string         `json:"toolCallId"`
	ToolName   string         `json:"toolName"`
	Choice     ApprovalChoice `json:"choice"`
	By         ApprovalBy     `json:"by"`
	// Rule is the rule to add, for allow_always.
	Rule string `json:"rule,omitempty"`
	// Message is the note to the model that came with a denial.
	Message string `json:"message,omitempty"`
}

// ToolExecutionStart announces that a tool call is about to execute.
type ToolExecutionStart struct {
	EventMeta
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args"`
}

// ToolExecutionUpdate carries a partial update from a running tool (e.g. bash output).
type ToolExecutionUpdate struct {
	EventMeta
	ToolCallID string     `json:"toolCallId"`
	ToolName   string     `json:"toolName"`
	Update     ToolUpdate `json:"update"`
}

// ToolExecutionEnd carries a tool's final result. With parallel tools these arrive in
// completion order; tool-result messages follow in call order.
type ToolExecutionEnd struct {
	EventMeta
	ToolCallID string     `json:"toolCallId"`
	ToolName   string     `json:"toolName"`
	Result     ToolResult `json:"result"`
	// DurationMs is how long the tool ran; 0 if it never started.
	DurationMs int64 `json:"durationMs"`
}

// UsageReport reports the token usage of one provider call (JSON type "usage").
type UsageReport struct {
	EventMeta
	Turn       int   `json:"turn"`
	Usage      Usage `json:"usage"`
	Cumulative Usage `json:"cumulative"`
	// Cache is the cache statistics of Usage, and CumulativeCache those of Cumulative: how much
	// of the prompt came from the provider's prompt cache. A larp extra (CORE-114), absent when
	// the usage has no prompt tokens.
	Cache           *CacheStats `json:"cache,omitempty"`
	CumulativeCache *CacheStats `json:"cumulativeCache,omitempty"`
	// CacheMiss is set when this call re-billed more than 1024 tokens that the previous call's
	// prompt had cached, with the cost and the likely cause (CORE-114, pi's cache-stats.ts).
	CacheMiss *CacheMiss `json:"cacheMiss,omitempty"`
	// Purpose is empty for conversation turns and "compaction" for summary calls.
	Purpose string `json:"purpose,omitempty"`
}

// TurnEnd closes a turn with its assistant message and tool results (in call order).
type TurnEnd struct {
	EventMeta
	Turn        int                  `json:"turn"`
	Message     *AssistantMessage    `json:"message"`
	ToolResults []*ToolResultMessage `json:"toolResults"`
}

// ProviderRetry reports that the provider is retrying a failed request.
type ProviderRetry struct {
	EventMeta
	Attempt int           `json:"attempt"`
	DelayMs int64         `json:"delayMs"`
	Error   ProviderError `json:"error"`
}

// QueueUpdate reports the number of queued steering and follow-up messages.
type QueueUpdate struct {
	EventMeta
	Steering int `json:"steering"`
	FollowUp int `json:"followUp"`
}

// CompactionStart announces that older context is being summarized.
type CompactionStart struct {
	EventMeta
	// Reason is "threshold", "overflow", or "manual".
	Reason       string `json:"reason"`
	TokensBefore int    `json:"tokensBefore"`
}

// CompactionEnd closes a compaction. Aborted compactions change nothing.
type CompactionEnd struct {
	EventMeta
	TokensAfter      int    `json:"tokensAfter"`
	SummaryMessageID string `json:"summaryMessageId,omitempty"`
	Aborted          bool   `json:"aborted,omitempty"`
}

// ErrorEvent reports a problem (JSON type "error"). Fatal errors end the run.
type ErrorEvent struct {
	EventMeta
	Message string      `json:"message"`
	Source  ErrorSource `json:"source"`
	Code    string      `json:"code,omitempty"`
	Fatal   bool        `json:"fatal"`
}

// AgentEnd is the last event of every run, including aborted and failed runs.
type AgentEnd struct {
	EventMeta
	Reason EndReason `json:"reason"`
	Turns  int       `json:"turns"`
	// Usage is the run's cumulative usage.
	Usage Usage `json:"usage"`
	// Cache is the cache statistics of Usage; a larp extra (CORE-114), absent when the run sent
	// no prompt tokens.
	Cache *CacheStats `json:"cache,omitempty"`
	// CacheWaste totals the run's cache misses; absent when the run had none.
	CacheWaste   *CacheWaste       `json:"cacheWaste,omitempty"`
	FinalMessage *AssistantMessage `json:"finalMessage,omitempty"`
}

// UnmarshalEvent decodes an event using its "type" field.
func UnmarshalEvent(data []byte) (Event, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("event: %w", err)
	}
	newEvent, ok := eventFactories[EventType(kind)]
	if !ok {
		return nil, fmt.Errorf("event: unknown type %q", kind)
	}
	e := newEvent()
	if err := json.Unmarshal(data, e); err != nil {
		return nil, fmt.Errorf("event %q: %w", kind, err)
	}
	return e, nil
}

// UnmarshalJSON decodes the message with UnmarshalMessage.
func (e *MessageStart) UnmarshalJSON(data []byte) error {
	meta, msg, err := decodeMessageEvent(data)
	if err != nil {
		return err
	}
	e.EventMeta, e.Message = meta, msg
	return nil
}

// UnmarshalJSON decodes the message with UnmarshalMessage.
func (e *MessageEnd) UnmarshalJSON(data []byte) error {
	meta, msg, err := decodeMessageEvent(data)
	if err != nil {
		return err
	}
	e.EventMeta, e.Message = meta, msg
	return nil
}

func decodeMessageEvent(data []byte) (EventMeta, Message, error) {
	var raw struct {
		EventMeta
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return EventMeta{}, nil, err
	}
	msg, err := UnmarshalMessage(raw.Message)
	if err != nil {
		return EventMeta{}, nil, err
	}
	return raw.EventMeta, msg, nil
}
