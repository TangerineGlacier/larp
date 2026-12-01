package compaction

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// CutPoint returns the index of the first message to keep so that about keepTokens of
// recent conversation stay verbatim. The cut never separates a tool call from its result:
// the kept part never starts with a tool result. It returns 0 when there is nothing worth
// compacting.
func CutPoint(msgs contract.Messages, keepTokens int) int {
	tail := 0
	cut := len(msgs)
	for cut > 0 && tail < keepTokens {
		cut--
		tail += MessageTokens(msgs[cut])
	}
	return SafeCut(msgs, cut)
}

// SafeCut moves a proposed cut back to the nearest index whose kept part does not start
// with a tool result (so every kept result has its call). It returns 0 if there is none.
func SafeCut(msgs contract.Messages, cut int) int {
	if cut <= 0 {
		return 0
	}
	if cut > len(msgs) {
		cut = len(msgs)
	}
	for cut > 0 && cut < len(msgs) {
		if _, isResult := msgs[cut].(*contract.ToolResultMessage); !isResult {
			return cut
		}
		cut--
	}
	return cut
}

// Digest is the default Compactor: a deterministic summary of the compacted messages
// (requests, files touched, commands run, the last reply), with no model call. It cannot
// fail because of the provider.
type Digest struct {
	// KeepRecentTokens is how much recent conversation stays verbatim (0 = 20k).
	KeepRecentTokens int
	// Clock stamps the summary message; nil means time.Now.
	Clock func() time.Time
}

var _ contract.Compactor = (*Digest)(nil)

// Name implements contract.Compactor.
func (d *Digest) Name() string { return "digest" }

// Compact implements contract.Compactor.
func (d *Digest) Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keep := d.KeepRecentTokens
	if keep <= 0 {
		keep = Settings{}.KeepRecent()
	}
	if in.TargetTokens > 0 {
		keep = min(keep, in.TargetTokens/2)
	}
	cut := CutPoint(in.Messages, keep)
	if cut == 0 {
		return nil, nil // nothing old enough to compact
	}
	budget := in.TargetTokens / 4
	if budget <= 0 {
		budget = 4000
	}
	text := DigestText(in.Messages[:cut], budget)
	clock := d.Clock
	if clock == nil {
		clock = time.Now
	}
	summary := &contract.CompactionSummaryMessage{
		Timestamp: clock().UnixMilli(), Summary: text, TokensBefore: in.EstimatedTokens,
	}
	details, _ := json.Marshal(map[string]int{"compactedMessages": cut})
	res := contract.PrefixPlan(len(in.Messages), cut, summary)
	if res == nil {
		return nil, nil
	}
	res.Details = details
	return res, nil
}

func firstLine(s string, maxRunes int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return truncateText(line, maxRunes)
}

// truncateText cuts s to at most n runes, marking the cut.
func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
