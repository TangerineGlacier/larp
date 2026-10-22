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
}

// CompactionResult replaces Messages[:KeepFromIndex] with Summary in the in-context view.
type CompactionResult struct {
	// Summary is the user message (Origin OriginCompactionSummary) that replaces the
	// dropped messages.
	Summary *UserMessage
	// KeepFromIndex is the first message kept verbatim, in 1..len(Messages)-1. The engine
	// moves it back if it would separate a tool call from its result.
	KeepFromIndex int
	// Details is compactor-specific data recorded in the session.
	Details json.RawMessage
	// Usage is the token usage of any model call the compactor made.
	Usage *Usage
	// Warning, when set, is reported as a non-fatal error event (for example, the
	// compactor fell back to a simpler summary).
	Warning string
}

// Compactor summarizes older context. Returning (nil, nil) skips compaction.
type Compactor interface {
	Name() string
	Compact(ctx context.Context, in CompactionInput) (*CompactionResult, error)
}
