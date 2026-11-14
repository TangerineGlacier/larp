package compaction

import (
	"errors"
	"fmt"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Run is one maximal run of Summarize in a resolved plan: Messages[Start:End] become Summary.
type Run struct {
	Start, End int
	Summary    *contract.CompactionSummaryMessage
}

// Resolved is a compaction plan after validation and repair.
type Resolved struct {
	// Plan has one disposition for each message.
	Plan []contract.Disposition
	// Runs are the summarized runs of Plan, in order, each with the text that replaces it.
	Runs []Run
	// Repaired is true when the plan was changed. Repairs only ever keep more than the plan asked.
	Repaired bool
}

// First returns the index of the first kept message: the end of the leading cut that a pi
// compaction entry represents. It is 0 when the first message is kept, so there is no leading cut.
func (r *Resolved) First() int {
	for i, d := range r.Plan {
		if d == contract.Keep {
			return i
		}
	}
	return len(r.Plan)
}

// Resolve validates the plan in res against msgs, the conversation the compactor saw, and repairs
// it so it can be applied (see contract.CompactionResult). It fails when the plan is structurally
// wrong: a different number of dispositions than messages, an unknown disposition, a different
// number of summaries than summarized runs, an empty summary, or nothing left to compact. The
// caller then falls back to another compactor.
func Resolve(msgs contract.Messages, res *contract.CompactionResult) (*Resolved, error) {
	switch {
	case res == nil:
		return nil, errors.New("no plan")
	case len(msgs) == 0:
		return nil, errors.New("no messages to compact")
	case len(res.Plan) != len(msgs):
		return nil, fmt.Errorf("the plan has %d dispositions for %d messages", len(res.Plan), len(msgs))
	}
	for i, d := range res.Plan {
		if !d.Valid() {
			return nil, fmt.Errorf("message %d has the unknown disposition %q", i, d)
		}
	}
	origRun := make([]int, len(msgs)) // the run each Summarize message belongs to in the submitted plan
	runs := 0
	for i, d := range res.Plan {
		origRun[i] = -1
		if d == contract.Summarize {
			if i == 0 || res.Plan[i-1] != contract.Summarize {
				runs++
			}
			origRun[i] = runs - 1
		}
	}
	if len(res.Summaries) != runs {
		return nil, fmt.Errorf("the plan has %d summarized runs but %d summaries", runs, len(res.Summaries))
	}
	for k, s := range res.Summaries {
		if s == nil || strings.TrimSpace(s.Summary) == "" {
			return nil, fmt.Errorf("summary %d is empty", k)
		}
	}

	plan := append([]contract.Disposition(nil), res.Plan...)
	rank := func(d contract.Disposition) int {
		switch d {
		case contract.Keep:
			return 2
		case contract.Summarize:
			return 1
		}
		return 0
	}
	// Pinned messages, and the last message the provider is sent (with the tool call it answers, or
	// the results of its own calls) and everything after it, are kept: whatever else is compacted,
	// the model still sees where the work stands. The last message itself is not enough: after a
	// context overflow it is the failed assistant message, which is never sent, and the request it
	// failed on comes before it.
	for i, m := range msgs {
		if contract.IsPinned(m) {
			plan[i] = contract.Keep
		}
	}
	groups := toolGroups(msgs)
	tail := len(msgs) - 1
	for tail > 0 && !Sendable(msgs[tail]) {
		tail--
	}
	for _, g := range groups {
		if g[0] <= tail && g[len(g)-1] >= tail {
			tail = g[0]
		}
	}
	for i := tail; i < len(msgs); i++ {
		plan[i] = contract.Keep
	}
	// A tool call and its results share one disposition: the least destructive of them.
	for _, g := range groups {
		best := plan[g[0]]
		for _, i := range g[1:] {
			if rank(plan[i]) > rank(best) {
				best = plan[i]
			}
		}
		for _, i := range g {
			plan[i] = best
		}
	}
	// A compaction summary left by an earlier compaction is part of no entry a context edit can
	// reach, so it can only go with a leading cut that holds a summary.
	if _, old := msgs[0].(*contract.CompactionSummaryMessage); old && plan[0] == contract.Drop {
		hasSummary := false
		for _, d := range plan {
			if d == contract.Keep {
				break
			}
			hasSummary = hasSummary || d == contract.Summarize
		}
		if !hasSummary {
			plan[0] = contract.Keep
		}
	}

	// The runs of the repaired plan. Each takes the text of the submitted runs it covers that no
	// earlier run took; a run that covers none (the rest of a split run) is kept instead.
	taken := make([]bool, runs)
	var out []Run
	for i := 0; i < len(plan); {
		if plan[i] != contract.Summarize {
			i++
			continue
		}
		j := i
		for j < len(plan) && plan[j] == contract.Summarize {
			j++
		}
		var texts []string
		var first *contract.CompactionSummaryMessage
		for k := i; k < j; k++ {
			if r := origRun[k]; r >= 0 && !taken[r] {
				taken[r] = true
				texts = append(texts, strings.TrimSpace(res.Summaries[r].Summary))
				if first == nil {
					first = res.Summaries[r]
				}
			}
		}
		if first == nil {
			for k := i; k < j; k++ {
				plan[k] = contract.Keep
			}
		} else {
			s := *first
			s.Summary = strings.Join(texts, "\n\n")
			out = append(out, Run{Start: i, End: j, Summary: &s})
		}
		i = j
	}
	changed := false
	repaired := false
	for i, d := range plan {
		changed = changed || d != contract.Keep
		repaired = repaired || d != res.Plan[i]
	}
	if !changed {
		return nil, errors.New("the plan leaves every message as it is")
	}
	return &Resolved{Plan: plan, Runs: out, Repaired: repaired}, nil
}

// Sendable reports whether m goes to the provider: it is not a message LLMMessage leaves out (such
// as a bash execution excluded from the context), a failed assistant message (those never carry
// tool calls), or an aborted assistant message without content.
func Sendable(m contract.Message) bool {
	if m = contract.LLMMessage(m); m == nil {
		return false
	}
	if am, ok := m.(*contract.AssistantMessage); ok {
		return am.StopReason != contract.StopError && (am.StopReason != contract.StopAborted || len(am.Content) > 0)
	}
	return true
}

// toolGroups returns, for every assistant message with tool calls, the indices of that message and
// of the tool results answering it.
func toolGroups(msgs contract.Messages) [][]int {
	var groups [][]int
	for i, m := range msgs {
		am, ok := m.(*contract.AssistantMessage)
		if !ok {
			continue
		}
		calls := am.ToolCalls()
		if len(calls) == 0 {
			continue
		}
		ids := make(map[string]bool, len(calls))
		for _, c := range calls {
			ids[c.ID] = true
		}
		g := []int{i}
		for j := i + 1; j < len(msgs); j++ {
			if _, next := msgs[j].(*contract.AssistantMessage); next {
				break
			}
			if tr, ok := msgs[j].(*contract.ToolResultMessage); ok && ids[tr.ToolCallID] {
				g = append(g, j)
			}
		}
		if len(g) > 1 {
			groups = append(groups, g)
		}
	}
	return groups
}
