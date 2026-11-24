package contract

import (
	"context"
	"encoding/json"
)

// ApprovalChoice is how an approval request is answered.
type ApprovalChoice string

// Approval choices.
const (
	// AllowOnce lets this tool call run.
	AllowOnce ApprovalChoice = "allow_once"
	// AllowAlways lets this tool call run and asks the hook that raised the request to
	// remember the rule in ApprovalResponse.Rule, so equal calls are not asked about again.
	AllowAlways ApprovalChoice = "allow_always"
	// Deny stops the tool call. The model receives the response's Message, if any.
	Deny ApprovalChoice = "deny"
)

// Valid reports whether c is one of the three choices.
func (c ApprovalChoice) Valid() bool { return c == AllowOnce || c == AllowAlways || c == Deny }

// ApprovalBy says who or what resolved an approval request.
type ApprovalBy string

// Approval resolvers.
const (
	// ByUser means the Approver answered.
	ByUser ApprovalBy = "user"
	// ByRule means a rule answered without asking. The engine never sets it: a hook that
	// resolves a request from a stored rule reports it this way, for consumers that show where
	// a decision came from.
	ByRule ApprovalBy = "rule"
	// ByTimeout means the Approver did not answer within the approval timeout, which counts
	// as a denial.
	ByTimeout ApprovalBy = "timeout"
	// ByNoUI means no Approver was set, so the request could not be put to anyone.
	ByNoUI ApprovalBy = "no_ui"
	// ByAbort means the run was aborted while the request was waiting.
	ByAbort ApprovalBy = "abort"
	// ByError means the Approver failed (it returned an error or an invalid answer).
	ByError ApprovalBy = "error"
)

// ApprovalRequest asks the user to approve one tool call. A BeforeToolCall hook sets Title,
// Message, Tier, Options, Rule and Resolved in BeforeDecision.Ask; the engine fills the rest
// before it hands the request to the Approver.
type ApprovalRequest struct {
	// ToolCallID, ToolName and Args identify the call. The engine sets them; Args are the
	// arguments the call would run with, after every hook's changes.
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args,omitempty"`
	// Title is a short heading ("Run a shell command?").
	Title string `json:"title,omitempty"`
	// Message says why the user is asked.
	Message string `json:"message,omitempty"`
	// Tier is the risk tier a UI may show or colour: "low", "medium" or "high" by convention.
	// Other values are shown as they are.
	Tier string `json:"tier,omitempty"`
	// Options are the choices to offer. Empty means allow_once and deny, and allow_always when
	// Rule is set.
	Options []ApprovalChoice `json:"options,omitempty"`
	// Rule is the permission rule that "allow always" would add, in the syntax of the hook
	// that raised the request. Without it allow_always is not offered.
	Rule string `json:"rule,omitempty"`
	// TimeoutMs is how long the user has to answer, set by the engine from its approval
	// timeout; zero means no limit. A UI may show a countdown. The engine enforces it.
	TimeoutMs int64 `json:"timeoutMs,omitempty"`
	// Resolved, when set, is called once after the request is answered, with the answer (a
	// denial, for every way of not answering) and who gave it. It is how the hook that asked
	// learns the outcome, to store a rule or to log it. It is not called when another hook
	// blocks the call, since the request was never put to anyone. It must not block.
	Resolved func(ApprovalResponse, ApprovalBy) `json:"-"`
}

// Offers returns the choices a UI should offer: Options, or the default set for a request
// without them. AllowAlways is dropped when the request has no Rule, and Deny is always
// offered.
func (r ApprovalRequest) Offers() []ApprovalChoice {
	opts := r.Options
	if len(opts) == 0 {
		opts = []ApprovalChoice{AllowOnce, AllowAlways, Deny}
	}
	out := make([]ApprovalChoice, 0, 3)
	for _, c := range []ApprovalChoice{AllowOnce, AllowAlways, Deny} {
		listed := false
		for _, o := range opts {
			listed = listed || o == c
		}
		if c == Deny {
			listed = true
		}
		if c == AllowAlways && r.Rule == "" {
			listed = false
		}
		if listed {
			out = append(out, c)
		}
	}
	return out
}

// ApprovalResponse is the answer to an ApprovalRequest.
type ApprovalResponse struct {
	// Choice is the answer.
	Choice ApprovalChoice `json:"choice"`
	// Rule is, for allow_always, the rule to add. It is the request's Rule unless the user
	// edited it.
	Rule string `json:"rule,omitempty"`
	// Message is, for deny, an optional note to the model ("use the staging database").
	Message string `json:"message,omitempty"`
}

// Approver answers approval requests: it is the host's side of an "ask". The terminal UI
// shows a dialog, the RPC server relays the question to its client, and a headless run has
// none.
//
// Contract:
//   - Approve returns when the user has answered or ctx is done. The engine cancels ctx when
//     the run is aborted and when the approval timeout passes, and does not wait for an
//     Approve that ignores it.
//   - A non-nil error, or a response whose Choice is not valid, counts as a denial.
//   - The engine presents requests one at a time, in the order of the tool calls, but may
//     call Approve from a goroutine other than the one that set the Approver.
type Approver interface {
	Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)
}

// ApproverFunc adapts a function to Approver.
type ApproverFunc func(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)

// Approve implements Approver.
func (f ApproverFunc) Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error) {
	return f(ctx, req)
}
