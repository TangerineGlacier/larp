package agent

import (
	"context"
	"fmt"

	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
)

// settings returns the compaction settings in effect.
func (a *Agent) settings() compaction.Settings {
	if a.opts.Compaction == nil {
		return compaction.DefaultSettings
	}
	return *a.opts.Compaction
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
func (a *Agent) Compact(ctx context.Context) (*Run, error) {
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
	go a.runLoop(runCtx, r, nil, false)
	return r, nil
}

// contextRequest is the request a turn would send now (without TransformContext), used
// for estimates.
func (a *Agent) contextRequest() *contract.Request {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	system := a.system
	a.mu.Unlock()
	return &contract.Request{System: system, Messages: providerView(msgs), Tools: a.opts.Tools.Specs()}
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
	msgs := append(contract.Messages(nil), a.messages...)
	provider := a.provider
	a.mu.Unlock()
	before := compaction.Estimate(a.contextRequest())
	a.emit(r, &contract.CompactionStart{Reason: string(reason), TokensBefore: before})
	skip := func(msg, code string) bool {
		if msg != "" {
			a.emit(r, &contract.ErrorEvent{Message: msg, Source: contract.SourceEngine, Code: code})
		}
		a.emit(r, &contract.CompactionEnd{TokensAfter: before, Aborted: ctx.Err() != nil})
		return false
	}

	c := a.compactor()
	res, err := safeCompact(ctx, c, contract.CompactionInput{
		Messages: msgs, Model: r.model, Provider: provider, EstimatedTokens: before,
		TargetTokens: a.settings().Limit(r.model), Reason: reason,
	})
	switch {
	case ctx.Err() != nil:
		return skip("", "")
	case err != nil:
		return skip(fmt.Sprintf("Compaction with %s failed: %v", c.Name(), err), "compaction_failed")
	case res == nil:
		return skip(fmt.Sprintf("Compaction skipped: %s found nothing old enough to summarize; the context is unchanged.", c.Name()), "compaction_skipped")
	}
	keep := 0
	if res.KeepFromIndex > 0 && res.KeepFromIndex < len(msgs) {
		keep = compaction.SafeCut(msgs, res.KeepFromIndex)
	}
	if keep <= 0 || res.Summary == nil {
		return skip(fmt.Sprintf("Compactor %s returned an unusable result (keep index %d); context left unchanged.", c.Name(), res.KeepFromIndex), "compaction_invalid")
	}
	summary := *res.Summary
	if summary.ID == "" {
		summary.ID = a.newID("msg")
	}
	if summary.Timestamp == 0 {
		summary.Timestamp = a.clock().UnixMilli()
	}
	summary.Origin = contract.OriginCompactionSummary
	if err := checkPrompt(summary.Content); err != nil {
		return skip(fmt.Sprintf("Compactor %s returned an invalid summary: %v", c.Name(), err), "compaction_invalid")
	}

	if res.Warning != "" {
		a.emit(r, &contract.ErrorEvent{Message: res.Warning, Source: contract.SourceEngine, Code: "compaction_fallback"})
	}
	newMsgs := append(contract.Messages{&summary}, msgs[keep:]...)
	a.mu.Lock()
	system := a.system
	a.mu.Unlock()
	after := compaction.MessagesTokens(providerView(newMsgs)) + compaction.Estimate(&contract.Request{System: system, Tools: a.opts.Tools.Specs()})
	if s := a.opts.Session; s != nil && r.persistErr == nil {
		firstKept, ok := entryFor(s, msgs[keep].MessageID())
		if !ok {
			return skip("Compaction skipped: the first kept message is not in the session.", "compaction_invalid")
		}
		entry := &contract.CompactionEntry{
			Summary: &summary, FirstKeptEntryID: firstKept, TokensBefore: before,
			TokensAfter: after, Compactor: c.Name(), Details: res.Details,
		}
		if _, err := s.Append(context.Background(), entry); err != nil {
			r.persistErr = err
			a.emit(r, &contract.ErrorEvent{
				Message: fmt.Sprintf("Writing the compaction to the session failed: %v", err),
				Source:  contract.SourceSession, Code: "session_write", Fatal: true,
			})
			r.cancel(errSessionWrite)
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
		a.emit(r, &contract.UsageReport{Turn: st.turns, Usage: *res.Usage, Cumulative: st.usage.Add(contract.Usage{}), Purpose: "compaction"})
	}
	a.emit(r, &contract.CompactionEnd{TokensAfter: after, SummaryMessageID: summary.ID})
	st.compacted = true
	return true
}

// entryFor finds the session entry holding the message with the given ID on the leaf path.
func entryFor(s contract.Session, messageID string) (string, bool) {
	path, err := s.PathTo("")
	if err != nil {
		return "", false
	}
	for i := len(path) - 1; i >= 0; i-- {
		if me, ok := path[i].(*contract.MessageEntry); ok && me.Message.MessageID() == messageID {
			return me.Base().ID, true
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

// providerView drops messages that must not be sent to a provider: failed assistant
// messages (they never carry tool calls) and aborted ones without content.
func providerView(msgs contract.Messages) contract.Messages {
	out := make(contract.Messages, 0, len(msgs))
	for _, m := range msgs {
		if am, ok := m.(*contract.AssistantMessage); ok {
			if am.StopReason == contract.StopError || (am.StopReason == contract.StopAborted && len(am.Content) == 0) {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}
