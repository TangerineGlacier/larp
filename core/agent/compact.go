package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
)

// settings returns the compaction settings in effect.
func (a *Agent) settings() compaction.Settings {
	s := compaction.DefaultSettings
	if a.opts.Compaction != nil {
		s = *a.opts.Compaction
	}
	switch a.autoCompaction.Load() {
	case 1:
		s.Enabled = true
	case 2:
		s.Enabled = false
	}
	return s
}

func (a *Agent) compactor() contract.Compactor {
	if a.opts.Compactor != nil {
		return a.opts.Compactor
	}
	return &compaction.Digest{KeepRecentTokens: a.settings().KeepRecent(), Clock: a.clock}
}

// Compact summarizes older context now. It fails with ErrBusy during a run. It returns
// the run that performs the compaction: the run has no turns, only compaction events,
// and leaves queued input queued. RunResult.Compacted reports whether anything changed.
func (a *Agent) Compact(ctx context.Context) (*Run, error) { return a.CompactWith(ctx, "") }

// CompactWith is Compact with extra instructions for the summary (see
// contract.CompactionInput.Instructions).
func (a *Agent) CompactWith(ctx context.Context, instructions string) (*Run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, ErrClosed
	}
	if a.run != nil {
		return nil, ErrBusy
	}
	r, runCtx := a.newRunLocked(ctx)
	r.compactOnly = true
	r.instructions = instructions
	go a.runLoop(runCtx, r, nil, false)
	return r, nil
}

// contextRequest is the request a turn would send now (without TransformContext), used
// for estimates.
func (a *Agent) contextRequest() *contract.Request {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	return &contract.Request{Messages: providerView(msgs)}
}

// maybeCompact compacts when the context has reached the limit.
func (a *Agent) maybeCompact(ctx context.Context, st *runState) {
	s := a.settings()
	if !s.Enabled {
		return
	}
	est := compaction.Estimate(a.contextRequest())
	if !compaction.ShouldCompact(est, st.run.model, s) {
		return
	}
	// After a compaction that changed nothing, wait until the context has grown by a
	// quarter of the kept tail, so a context that cannot shrink yet is not retried (and
	// reported) on every turn.
	if st.thresholdFailedAt > 0 && est < st.thresholdFailedAt+s.KeepRecent()/4 {
		return
	}
	if a.compact(ctx, st, contract.CompactThreshold) {
		st.thresholdFailedAt = 0
	} else {
		st.thresholdFailedAt = est
	}
}

// compact replaces older messages with a summary in the in-context view (the session
// keeps everything) and reports whether it did.
func (a *Agent) compact(ctx context.Context, st *runState, reason contract.CompactionReason) bool {
	r := st.run
	a.mu.Lock()
	transcript := append(contract.Messages(nil), a.messages...)
	provider := a.provider
	a.mu.Unlock()
	// Compactors see the conversation only. The system messages are replayed into one at
	// the cut and kept (below), so compaction never loses the prompt or the tools.
	msgs, at := conversationWithPositions(transcript)
	before := compaction.Estimate(a.contextRequest())
	a.emit(r, &contract.CompactionStart{Reason: string(reason), TokensBefore: before})
	skip := func(msg, code string) bool {
		if msg != "" {
			a.emit(r, &contract.ErrorEvent{Message: msg, Source: contract.SourceEngine, Code: code})
		}
		a.emit(r, &contract.CompactionEnd{TokensAfter: before, Aborted: ctx.Err() != nil})
		return false
	}

	in := contract.CompactionInput{
		Messages: msgs, Model: r.model, Provider: provider, EstimatedTokens: before,
		TargetTokens: a.settings().Limit(r.model), Reason: reason, Instructions: r.instructions,
	}
	c := a.compactor()
	if a.ext.HasBeforeCompact() {
		prep := &contract.CompactionPrep{
			Reason: reason, Messages: cloneMessages(msgs), Instructions: in.Instructions, TargetTokens: in.TargetTokens,
			Compactor: c,
		}
		a.reportHooks(ctx, r, a.ext.BeforeCompact(ctx, prep), "before_compact")
		if prep.Skip {
			why := prep.SkipReason
			if why == "" {
				why = "a BeforeCompact hook cancelled it"
			}
			return skip("Compaction skipped: "+why+".", "compaction_skipped")
		}
		in.Instructions, in.TargetTokens = prep.Instructions, prep.TargetTokens
		if prep.Compactor != nil {
			c = prep.Compactor
		}
	}
	res, err := safeCompact(ctx, c, in)
	switch {
	case ctx.Err() != nil:
		return skip("", "")
	case err != nil:
		return skip(fmt.Sprintf("Compaction with %s failed: %v", c.Name(), err), "compaction_failed")
	case res == nil:
		return skip(fmt.Sprintf("Compaction skipped: %s found nothing old enough to summarize; the context is unchanged.", c.Name()), "compaction_skipped")
	}
	resolved, rerr := compaction.Resolve(msgs, res)
	if rerr != nil {
		// A compactor that returns a plan that cannot be applied is replaced by the digest, which cannot fail like that.
		fallback := &compaction.Digest{KeepRecentTokens: a.settings().KeepRecent(), Clock: a.clock}
		fres, ferr := safeCompact(ctx, fallback, in)
		var fresolved *compaction.Resolved
		if ferr == nil && fres != nil {
			fresolved, _ = compaction.Resolve(msgs, fres) // an unusable digest plan is the same as none
		}
		if ctx.Err() != nil {
			return skip("", "")
		}
		if fresolved == nil {
			return skip(fmt.Sprintf("Compactor %s returned a plan that cannot be applied (%v) and the digest found nothing to compact; context left unchanged.", c.Name(), rerr), "compaction_invalid")
		}
		fres.Warning = fmt.Sprintf("Compactor %s returned a plan that cannot be applied (%v); the digest was used.", c.Name(), rerr)
		fres.Usage = res.Usage // the failed compactor's model call was still paid for
		res, resolved, c = fres, fresolved, fallback
	}
	if res.Warning != "" {
		a.emit(r, &contract.ErrorEvent{Message: res.Warning, Source: contract.SourceEngine, Code: "compaction_fallback"})
	}
	if resolved.Repaired {
		a.log.Debug("compaction plan repaired", "compactor", c.Name())
	}

	// The summaries: made here as messages, whose IDs and times come from the session entries below.
	for _, run := range resolved.Runs {
		if run.Summary.ID == "" {
			run.Summary.ID = a.newID("msg")
		}
		if run.Summary.Timestamp == 0 {
			run.Summary.Timestamp = a.clock().UnixMilli()
		}
		run.Summary.TokensBefore = before
	}
	cut := resolved.First() // the leading cut, a pi compaction entry, when its messages hold a summary
	var lead []compaction.Run
	for _, run := range resolved.Runs {
		if run.End <= cut {
			lead = append(lead, run)
		}
	}
	var leadSummary *contract.CompactionSummaryMessage
	var head *contract.SystemMessage
	if len(lead) > 0 {
		texts := make([]string, len(lead))
		for k, run := range lead {
			texts[k] = run.Summary.Summary
		}
		leadSummary = &contract.CompactionSummaryMessage{
			ID: a.newID("msg"), Summary: strings.Join(texts, "\n\n"), Timestamp: a.clock().UnixMilli(), TokensBefore: before,
		}
		head = contract.CurrentSystemMessage(transcript)
	}

	// The new context. With a leading cut it starts with the system snapshot and the summary and
	// the system messages in the rest are folded into the snapshot; without one the system messages
	// stay where they are, as the session's view has them.
	runAt := map[int]*contract.CompactionSummaryMessage{}
	for _, run := range resolved.Runs {
		if run.End > cut || leadSummary == nil {
			runAt[run.Start] = run.Summary
		}
	}
	newMsgs := contract.Messages{}
	if leadSummary != nil {
		if head != nil {
			newMsgs = append(newMsgs, head)
		}
		newMsgs = append(newMsgs, leadSummary)
	}
	convIndex := map[int]int{} // transcript index -> conversation index
	for ci, ti := range at {
		convIndex[ti] = ci
	}
	for ti, m := range transcript {
		ci, isConv := convIndex[ti]
		if !isConv {
			if leadSummary == nil {
				newMsgs = append(newMsgs, m) // a system message stays in place
			}
			continue
		}
		if leadSummary != nil && ci < cut {
			continue
		}
		switch resolved.Plan[ci] {
		case contract.Keep:
			newMsgs = append(newMsgs, m)
		case contract.Summarize:
			if sm, start := runAt[ci]; start {
				newMsgs = append(newMsgs, sm)
			}
		}
	}
	after := compaction.MessagesTokens(providerView(newMsgs))

	if s := a.opts.Session; s != nil && r.persistErr == nil {
		if ok := a.persistPlan(r, s, msgs, resolved, cut, leadSummary, head, after, c.Name(), res, runAt); !ok {
			return skip("", "")
		}
	}
	a.mu.Lock()
	a.messages = newMsgs
	a.mu.Unlock()
	if res.Usage != nil {
		st.usage = st.usage.Add(*res.Usage)
		a.mu.Lock()
		a.usage = a.usage.Add(*res.Usage)
		a.mu.Unlock()
		cum := st.usage.Add(contract.Usage{})
		a.emit(r, &contract.UsageReport{Turn: st.turns, Usage: *res.Usage, Cumulative: cum, Cache: res.Usage.CacheStats(), CumulativeCache: cum.CacheStats(), Purpose: "compaction"})
	}
	end := &contract.CompactionEnd{TokensAfter: after}
	switch {
	case leadSummary != nil:
		end.SummaryMessageID = leadSummary.ID
	case len(resolved.Runs) > 0:
		end.SummaryMessageID = resolved.Runs[0].Summary.ID
	}
	a.emit(r, end)
	st.compacted = true
	a.cacheDet.Reset() // the prompt changed on purpose: the next call is new content, not a miss
	return true
}

// persistPlan writes a resolved plan to the session as pi does: one compaction entry for the leading
// cut, then a context edit for every other message the plan summarizes or drops (the first message
// of a summarized run is replaced by the summary, the rest of the run is left out). The summaries'
// IDs and times become those of the entries, which is what a resume rebuilds them from. It reports
// false after it reported the failure; nothing is written when a message cannot be found in the
// session.
func (a *Agent) persistPlan(r *Run, s contract.Session, msgs contract.Messages, res *compaction.Resolved, cut int,
	lead *contract.CompactionSummaryMessage, head *contract.SystemMessage, tokensAfter int, compactor string,
	cr *contract.CompactionResult, runAt map[int]*contract.CompactionSummaryMessage,
) bool {
	problem := func(format string, args ...any) bool {
		a.emit(r, &contract.ErrorEvent{Message: "Compaction skipped: " + fmt.Sprintf(format, args...), Source: contract.SourceEngine, Code: "compaction_invalid"})
		return false
	}
	// Resolve every entry first, so a failure writes nothing.
	target := map[int]string{}
	needs := func(i int) bool {
		id, ok := entryFor(s, msgs[i].MessageID())
		if !ok {
			return false
		}
		target[i] = id
		return true
	}
	var firstKept string
	if lead != nil {
		if !needs(cut) {
			return problem("the first kept message is not in the session.")
		}
		firstKept = target[cut]
	}
	for i, d := range res.Plan {
		if lead != nil && i < cut {
			continue
		}
		if d != contract.Keep && !needs(i) {
			return problem("message %d to be compacted is not in the session.", i)
		}
	}
	fail := func(err error) bool {
		r.persistErr = err
		a.emit(r, &contract.ErrorEvent{
			Message: fmt.Sprintf("Writing the compaction to the session failed: %v", err),
			Source:  contract.SourceSession, Code: "session_write", Fatal: true,
		})
		r.cancel(errSessionWrite)
		return false
	}
	ctx := context.Background()
	if lead != nil {
		stored, err := s.Append(ctx, &contract.CompactionEntry{
			Summary: lead.Summary, FirstKeptEntryID: firstKept, TokensBefore: lead.TokensBefore, TokensAfter: tokensAfter,
			Compactor: compactor, Details: cr.Details, Usage: cr.Usage, SystemMessage: head,
		})
		if err != nil {
			return fail(err)
		}
		lead.ID, lead.Timestamp = stored.Base().ID, stored.Base().Timestamp.Millis()
	}
	for i, d := range res.Plan {
		if (lead != nil && i < cut) || d == contract.Keep {
			continue
		}
		edit := &contract.ContextEditEntry{TargetID: target[i]}
		if sm := runAt[i]; sm != nil { // the first message of a summarized run
			framed := contract.LLMMessage(sm)
			edit.Replacement = &contract.ContextEditReplacement{
				Content: framed.(*contract.UserMessage).Content, Summary: sm.Summary, TokensBefore: sm.TokensBefore,
			}
		}
		stored, err := s.Append(ctx, edit)
		if err != nil {
			return fail(err)
		}
		if sm := runAt[i]; sm != nil {
			sm.ID, sm.Timestamp = target[i], stored.Base().Timestamp.Millis()
		}
	}
	return true
}

// conversationWithPositions returns the transcript without its system messages, and for each
// remaining message its index in the transcript.
func conversationWithPositions(transcript contract.Messages) (conv contract.Messages, at []int) {
	for i, m := range transcript {
		if _, isSystem := m.(*contract.SystemMessage); !isSystem {
			conv = append(conv, m)
			at = append(at, i)
		}
	}
	return conv, at
}

// entryFor finds the session entry holding the message with the given ID on the leaf path. A message
// written by pi has no ID of its own; the session gives it its entry's.
func entryFor(s contract.Session, messageID string) (string, bool) {
	path, err := s.PathTo("")
	if err != nil {
		return "", false
	}
	for i := len(path) - 1; i >= 0; i-- {
		switch e := path[i].(type) {
		case *contract.MessageEntry:
			if e.Message.MessageID() == messageID || e.Base().ID == messageID {
				return e.Base().ID, true
			}
		case *contract.CustomMessageEntry, *contract.BranchSummaryEntry: // projected with the entry's ID
			if e.Base().ID == messageID {
				return e.Base().ID, true
			}
		}
	}
	return "", false
}

func safeCompact(ctx context.Context, c contract.Compactor, in contract.CompactionInput) (res *contract.CompactionResult, err error) {
	defer func() {
		if v := recover(); v != nil {
			res, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return c.Compact(ctx, in)
}

// providerView is what a provider is sent: pi's coding-agent roles converted to user messages
// (contract.LLMMessage), without the messages that must not be sent: failed assistant
// messages (they never carry tool calls) and aborted ones without content.
func providerView(msgs contract.Messages) contract.Messages {
	out := make(contract.Messages, 0, len(msgs))
	for _, m := range msgs {
		if compaction.Sendable(m) {
			out = append(out, contract.LLMMessage(m))
		}
	}
	return out
}
