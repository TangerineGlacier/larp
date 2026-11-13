package contract

import (
	"context"
	"encoding/json"
)

// CompactionReason says why compaction ran.
type CompactionReason string

// Compaction reasons.
const (
	// CompactThreshold means the estimated context neared the model's window.
	CompactThreshold CompactionReason = "threshold"
	// CompactOverflow means the provider rejected the request as too long.
	CompactOverflow CompactionReason = "overflow"
	// CompactManual means compaction was requested explicitly.
	CompactManual CompactionReason = "manual"
)

// CompactionInput is the context a Compactor may summarize.
type CompactionInput struct {
	// Messages is the in-context conversation (the full history stays on disk).
	Messages Messages
	Model    ModelInfo
	// Provider may be used to ask the model for a summary.
	Provider Provider
	// EstimatedTokens is the current context estimate; TargetTokens is the size to get
	// under, leaving room for the response.
	EstimatedTokens int
	TargetTokens    int
	Reason          CompactionReason
	// Instructions are extra guidance for the summary, given with a manual compaction
	// (RPC compact's customInstructions). Compactors that do not summarize ignore them.
	Instructions string
}

// Disposition says what compaction does with one message of the context.
type Disposition string

// Dispositions.
const (
	// Keep leaves the message in the context as it is.
	Keep Disposition = "keep"
	// Summarize replaces the message, together with the contiguous messages marked Summarize
	// around it, by one summary at the place of the first of them.
	Summarize Disposition = "summarize"
	// Drop removes the message from the context.
	Drop Disposition = "drop"
)

// Valid reports whether d is one of the three dispositions.
func (d Disposition) Valid() bool { return d == Keep || d == Summarize || d == Drop }

// CompactionResult is a compaction plan: what to do with each message of CompactionInput.Messages.
// Each maximal run of Summarize becomes one summary message at the run's place; Keep messages stay
// where they are; Drop messages disappear. The history in the session is not touched.
//
// The engine repairs a plan before applying it, and only ever by keeping more: a tool call and
// its results share one disposition (the least destructive of them: keep, then summarize, then
// drop); the last message sent to the provider (not a failed one), with its tool call or results
// and everything after it, is kept; messages marked pinned are kept; a
// compaction summary left by an earlier compaction cannot be dropped unless a summary replaces it.
// A plan that is structurally wrong (see Resolve in the compaction package) is replaced by the
// digest compactor's.
type CompactionResult struct {
	// Plan has one disposition for each message of the input, in order.
	Plan []Disposition
	// Summaries has one summary message for each run of Summarize in Plan, in order. The engine
	// fills in ID, Timestamp and TokensBefore.
	Summaries []*CompactionSummaryMessage
	// Details is compactor-specific data recorded in the session.
	Details json.RawMessage
	// Usage is the token usage of any model call the compactor made.
	Usage *Usage
	// Warning, when set, is reported as a non-fatal error event (for example, the
	// compactor fell back to a simpler summary).
	Warning string
}

// PrefixPlan is the plan of a compactor that summarizes the first keepFrom messages of n and keeps
// the rest (everything compaction did before plans). It is nil unless 0 < keepFrom < n.
func PrefixPlan(n, keepFrom int, summary *CompactionSummaryMessage) *CompactionResult {
	if keepFrom <= 0 || keepFrom >= n || summary == nil {
		return nil
	}
	plan := make([]Disposition, n)
	for i := range plan {
		plan[i] = Keep
		if i < keepFrom {
			plan[i] = Summarize
		}
	}
	return &CompactionResult{Plan: plan, Summaries: []*CompactionSummaryMessage{summary}}
}

// Compactor summarizes older context. Returning (nil, nil) skips compaction.
type Compactor interface {
	Name() string
	Compact(ctx context.Context, in CompactionInput) (*CompactionResult, error)
}
