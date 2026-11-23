package contract

import (
	"context"
	"encoding/json"
)

// ToolCallInfo identifies a tool call for hooks.
type ToolCallInfo struct {
	ToolCallID string
	ToolName   string
	// Args are the validated arguments (after earlier hooks' modifications).
	Args  json.RawMessage
	Turn  int
	RunID string
}

// BeforeDecision is a BeforeToolCallHook's verdict. The zero value lets the call proceed.
type BeforeDecision struct {
	// Block prevents execution; the model receives an IsError result with Reason.
	Block  bool
	Reason string
	// ModifyArgs, when non-nil, replaces the arguments. They are validated again.
	ModifyArgs json.RawMessage
	// Ask, when non-nil, asks the user before the call runs (see ApprovalRequest). A Block
	// from any hook wins over an Ask. When several hooks ask about one call, their requests
	// are merged into one. With no Approver the call is blocked, with a reason that tells the
	// model the action needs the user's approval.
	Ask *ApprovalRequest
}

// ResultOverride changes a tool result in an AfterToolCallHook. Nil fields keep the
// current value; there is no deep merge.
type ResultOverride struct {
	// Content, when non-nil, replaces the content.
	Content Blocks
	// Details, when non-nil, replaces the details.
	Details json.RawMessage
	// IsError, when non-nil, replaces the error flag.
	IsError *bool
}

// TurnInfo describes the provider request a TransformContextHook is preparing.
type TurnInfo struct {
	Turn  int
	RunID string
	Model ModelInfo
}

// PromptContext is the input to system-prompt builders and contributors.
type PromptContext struct {
	CWD   string
	Tools []ToolSpec
	Model ModelInfo
	Env   ExecEnv
	// GlobalDir is the L.A.R.P. home directory ($LARP_HOME, default ~/.larp).
	GlobalDir string
}

// RequestState is what a PrepareRequestHook may change about the next provider request. The
// changes apply to that request only, except that a different ActiveTools set is recorded in the
// transcript as a toolsAdded/toolsRemoved patch, which moves the cached prompt prefix; keep the
// set stable (add rather than swap) to keep the cache.
type RequestState struct {
	// Turn, RunID and Model describe the request; they are read-only.
	Turn  int
	RunID string
	// Model is the model the request goes to unless Route is set.
	Model ModelInfo
	// Route sends this request to another model, opened with OpenProvider. A model that cannot
	// be opened is reported as a hook failure and the request goes to Model. The route applies to
	// this request only, but it is recorded in the session as a model_change entry (and the return
	// to Model on the next unrouted request as another), so a session resumes on the model of its
	// last request.
	Route *ModelRef
	// Thinking is the level for this request; it is clamped to what the model supports. It starts
	// at the agent's level.
	Thinking ThinkingLevel
	// ActiveTools are the names of the tools declared to the model. It starts as the tools
	// already declared plus every registered tool whose exposure is active, except active tools a
	// PrepareRequest hook of this agent left out earlier: those stay out until a hook adds them
	// back. Names must be registered; adding a deferred tool activates it. Unknown names are a hook
	// failure.
	ActiveTools []string
	// Messages is the conversation as the provider would see it, system messages included, a
	// deep copy the hook may edit or replace. TransformContext then runs on the result.
	Messages Messages
	// ContextEdits replace the content of earlier tool results for good (CORE-110, a larp extra).
	// Unlike an edit to Messages, which applies to this request only, the agent writes each edit to
	// the session as a context_edit entry and applies it to its own conversation, so every later
	// request, a resumed session and pi see the same shorter view. It also applies them to this
	// request, so a hook leaves Messages alone for them. An edit that names no message, a message
	// that is not a tool result or is pinned, or content that is not text or images is reported as
	// a hook failure and skipped.
	//
	// An edit changes the cached prompt prefix from that message on, so the cache has to be
	// written again: a hook should make its edits rarely and not in the middle of a run.
	ContextEdits []ContextEdit
}

// ContextEdit replaces the content of one tool result (RequestState.ContextEdits).
type ContextEdit struct {
	// MessageID is the ID of the tool result message, as in Messages (Message.MessageID).
	MessageID string `json:"messageId"`
	// Content is what the model sees in its place: text and image blocks.
	Content Blocks `json:"content"`
}

// Clone returns a deep copy of s.
func (s *RequestState) Clone() (*RequestState, error) {
	data, err := json.Marshal(s.Messages)
	if err != nil {
		return nil, err
	}
	out := *s
	out.ActiveTools = append([]string(nil), s.ActiveTools...)
	out.ContextEdits = append([]ContextEdit(nil), s.ContextEdits...)
	if s.Route != nil {
		route := *s.Route
		out.Route = &route
	}
	out.Messages = nil
	if err := json.Unmarshal(data, &out.Messages); err != nil {
		return nil, err
	}
	return &out, nil
}

// PrepareRequestHook adjusts the next provider request. It runs before TransformContext, in
// registration order; each hook sees the previous one's result. A hook that fails (error or
// panic) is skipped and its changes dropped.
type PrepareRequestHook func(ctx context.Context, state *RequestState) error

// TurnOutcome describes a finished turn to a FinishTurnHook.
type TurnOutcome struct {
	TurnInfo
	// Message is the turn's assistant message, and ToolResults the results of its tool calls.
	Message     *AssistantMessage
	ToolResults []*ToolResultMessage
	// WouldEnd is true when the run would end after this turn: the model made no tool calls
	// and nothing is queued.
	WouldEnd bool
	// Messages is the conversation so far (user, assistant and tool-result messages, not the
	// system messages), a deep copy.
	Messages Messages
}

// TurnDecision is a FinishTurnHook's verdict. The zero value changes nothing.
type TurnDecision struct {
	// End stops the run after this turn, with the end reason "hook" and Reason as the message.
	End    bool
	Reason string
	// Continue runs another turn even though the run would end. Inject is added to the
	// conversation first (as a user message from the extension), because the model would
	// otherwise answer the same request again.
	Continue bool
	Inject   Blocks
	// SwitchModel changes the model for every later request (it is recorded in the
	// session like set_model). The switch is sticky, which protects the prompt cache: nothing
	// switches back unless a hook asks. A model that cannot be opened is a hook failure.
	SwitchModel *ModelRef
}

// FinishTurnHook runs after each turn that ended normally (not after an error or an abort),
// once its tool calls have finished. The first hook that sets End wins; Continue, Inject and
// SwitchModel of the others combine (Inject texts are joined in order, the last SwitchModel wins).
// A hook that fails is skipped.
type FinishTurnHook func(ctx context.Context, outcome *TurnOutcome) (TurnDecision, error)

// CompactionPrep is what a BeforeCompactHook may change about a compaction that is about to run.
type CompactionPrep struct {
	// Reason says why compaction runs, and Messages is the conversation the compactor will see (a
	// deep copy; changing it has no effect, a plan comes from the Compactor).
	Reason   CompactionReason
	Messages Messages
	// Instructions and TargetTokens are the compactor's guidance and size goal; a hook may change them.
	Instructions string
	TargetTokens int
	// Skip cancels this compaction. The context is left as it is; an overflow that cannot be
	// compacted then ends the run with the provider's error.
	Skip       bool
	SkipReason string
	// Compactor makes the plan of this compaction. It starts as the agent's compactor (the
	// digest unless Options.Compactor says otherwise); a hook may replace it for this compaction,
	// or wrap it, as the compact decision hook does (CORE-111, a larp extra). Setting it to nil
	// leaves the agent's compactor in place. A plan that cannot be applied is replaced by the
	// digest's, whoever made it.
	Compactor Compactor
}

// BeforeCompactHook adjusts a compaction before the compactor runs. A hook that fails is skipped.
type BeforeCompactHook func(ctx context.Context, prep *CompactionPrep) error

// SessionEndInfo describes the session that is closing, for a SessionEndHook.
type SessionEndInfo struct {
	SessionID string
	CWD       string
	// Messages is the whole in-context conversation (not the system messages), a deep copy, and
	// Usage what the agent spent.
	Messages Messages
	Usage    Usage
}

// SessionEndHook runs once when an agent is closed (including when RPC switches sessions), after
// its last run has ended. It may take time (for example to consolidate memories) but is cancelled
// after the agent's SessionEndTimeout. A failure is logged and does not stop the close; it is not
// an event, because events belong to runs.
type SessionEndHook func(ctx context.Context, info *SessionEndInfo) error

// BeforeToolCallHook can block a call or change its arguments.
type BeforeToolCallHook func(ctx context.Context, call ToolCallInfo) (BeforeDecision, error)

// AfterToolCallHook can change a call's result.
type AfterToolCallHook func(ctx context.Context, call ToolCallInfo, result ToolResult) (*ResultOverride, error)

// TransformContextHook rewrites a provider request before it is sent. It receives a deep
// copy and may modify and return it, or return a new request. The caching workstream uses
// it to set CacheHint values. Changes do not affect agent state or the session file.
type TransformContextHook func(ctx context.Context, req *Request, info TurnInfo) (*Request, error)

// PromptContributor adds system-prompt sections. Section names should start with "ext:".
type PromptContributor func(ctx context.Context, pc PromptContext) ([]Section, error)

// ExtensionAPI is what an extension can use and hook into.
//
// Hooks run in registration order. A BeforeToolCall Block stops the chain; ModifyArgs
// results chain; an Ask does not stop the chain, and is dropped if a later hook blocks.
// AfterToolCall overrides apply in order. TransformContext hooks chain.
// A hook that returns an error or panics fails safe — BeforeToolCall blocks the call,
// AfterToolCall keeps the original result, TransformContext sends the untransformed
// request, PrepareRequest, FinishTurn and BeforeCompact are skipped — and an ErrorEvent with
// source "hook" is emitted (SessionEnd only logs).
type ExtensionAPI interface {
	// Tools is the agent's tool registry; extensions may add, replace, or remove tools.
	Tools() ToolRegistry
	CWD() string
	Env() ExecEnv
	// OnEvent subscribes to every event; it returns an unsubscribe function.
	OnEvent(fn func(Event)) (unsubscribe func())
	// AppendEntry appends a custom entry (pi's appendEntry) to the agent's session. It takes no
	// part in the model's context, and pi ignores it. It does nothing when the agent has no
	// session. Decision hooks write their records with it.
	AppendEntry(ctx context.Context, customType string, data json.RawMessage) error
	// CustomEntries returns the data of the session's custom entries of the given type, in file
	// order: what an extension wrote with AppendEntry, read back when a session is resumed. It
	// returns nothing when the agent has no session.
	CustomEntries(customType string) []json.RawMessage
	// EmitDecision reports a decision as a decision event of the run that is active. It does
	// nothing when no run is active.
	EmitDecision(d *DecisionMade)
	BeforeToolCall(hook BeforeToolCallHook)
	AfterToolCall(hook AfterToolCallHook)
	TransformContext(hook TransformContextHook)
	SystemPrompt(contributor PromptContributor)
	// PrepareRequest adjusts the model, thinking level, active tools and messages of the next
	// request; it runs before TransformContext.
	PrepareRequest(hook PrepareRequestHook)
	// FinishTurn decides after each turn whether the run continues or ends, and may switch the model.
	FinishTurn(hook FinishTurnHook)
	// BeforeCompact adjusts a compaction before it runs, or cancels it.
	BeforeCompact(hook BeforeCompactHook)
	// SessionEnd runs once when the agent closes.
	SessionEnd(hook SessionEndHook)
}

// Extension is a compiled-in plug-in, passed to the agent at construction.
type Extension interface {
	// Name identifies the extension in errors and prompt-part IDs.
	Name() string
	// Setup registers tools and hooks. An error fails agent construction.
	Setup(api ExtensionAPI) error
}
