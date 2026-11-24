package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/extension"
	"github.com/TangerineGlacier/larp/core/tool"
)

// runState is the per-run bookkeeping of runLoop.
type runState struct {
	run   *Run
	turns int
	usage contract.Usage
	// waste totals the run's cache misses.
	waste contract.CacheWaste
	final *contract.AssistantMessage
	err   error
	// compacted is set when this run compacted the context; overflowed while a
	// context_overflow is being retried after compaction.
	compacted, overflowed bool
	// thresholdFailedAt is the context estimate at which a threshold compaction last
	// changed nothing (0 if none). It is retried only once the context has grown.
	thresholdFailedAt int
	// inject holds messages a FinishTurn hook added for the next turn.
	inject []*contract.UserMessage
}

func (a *Agent) emit(r *Run, e contract.Event) { a.bus.Emit(r.ID, e) }

// runLoop drives one run to completion. It always emits agent_start first and agent_end
// last, and leaves every tool call answered.
func (a *Agent) runLoop(ctx context.Context, r *Run, input []*contract.UserMessage, drained bool) {
	st := &runState{run: r}
	reason := contract.EndCompleted
	defer func() {
		if r.persistErr != nil {
			reason, st.err = contract.EndError, fmt.Errorf("session write failed: %w", r.persistErr)
		}
		if reason == contract.EndAborted && st.err == nil {
			st.err = context.Cause(ctx) // ErrAborted, ErrClosed, or the caller's cause
		}
		r.result = RunResult{Reason: reason, Turns: st.turns, Usage: st.usage, FinalMessage: st.final, Err: st.err, Compacted: st.compacted}
		a.mu.Lock()
		r.finishing = true // queued input from now on waits for the next run
		a.mu.Unlock()
		a.flushBash(r) // user bash commands run during the run join the conversation after it
		r.emits.Wait() // in-flight QueueUpdate emits land before agent_end
		a.emit(r, &contract.AgentEnd{Reason: reason, Turns: st.turns, Usage: st.usage, Cache: st.usage.CacheStats(), CacheWaste: wasteOf(st.waste), FinalMessage: st.final})
		a.mu.Lock()
		a.run = nil
		a.mu.Unlock()
		close(r.done)
	}()

	a.mu.Lock()
	provider := a.provider
	a.mu.Unlock()
	start := &contract.AgentStart{ContractVersion: contract.ContractVersion, Model: provider.Info()}
	if a.opts.Session != nil {
		start.SessionID = a.opts.Session.Header().ID
	}
	a.emit(r, start)
	if drained {
		a.emitQueue(r)
	}

	if r.compactOnly {
		a.compact(ctx, st, contract.CompactManual)
		if ctx.Err() != nil {
			reason = contract.EndAborted
		}
		return
	}

	pending := input
	for {
		if st.turns > 0 && ctx.Err() != nil {
			reason = contract.EndAborted // do not start a new turn after an abort
			a.requeue(pending)
			return
		}
		if st.turns >= a.opts.MaxTurns {
			reason = contract.EndMaxTurns
			a.requeue(pending)
			return
		}
		st.turns++
		a.mu.Lock()
		provider = a.provider // a FinishTurn hook may have switched the model
		a.mu.Unlock()
		next, end := a.turn(ctx, st, provider, pending)
		if end != "" {
			reason = end
			return
		}
		pending = a.drainQueue(r, !next)
		if len(st.inject) > 0 {
			pending = append(st.inject, pending...)
			st.inject = nil
		}
		if len(pending) > 0 {
			a.emitQueue(r)
		} else if !next {
			return
		}
	}
}

// requeue puts drained messages that will not be delivered in this run back at the front
// of their queues, so the next run picks them up.
func (a *Agent) requeue(msgs []*contract.UserMessage) {
	if len(msgs) == 0 {
		return
	}
	var steer, follow []*contract.UserMessage
	for _, m := range msgs {
		if m.Origin == contract.OriginFollowUp {
			follow = append(follow, m)
		} else {
			steer = append(steer, m)
		}
	}
	a.mu.Lock()
	a.steering = append(steer, a.steering...)
	a.followUp = append(follow, a.followUp...)
	a.mu.Unlock()
}

// emitQueue reports the current queue lengths.
func (a *Agent) emitQueue(r *Run) {
	a.mu.Lock()
	st, fu := len(a.steering), len(a.followUp)
	a.mu.Unlock()
	a.emit(r, &contract.QueueUpdate{Steering: st, FollowUp: fu})
}

// turn runs one turn. next reports whether another turn should follow; end, when set,
// ends the run with that reason.
func (a *Agent) turn(ctx context.Context, st *runState, provider contract.Provider, input []*contract.UserMessage) (next bool, end contract.EndReason) {
	r := st.run
	a.emit(r, &contract.TurnStart{Turn: st.turns})
	var turnMsg *contract.AssistantMessage
	var results []*contract.ToolResultMessage
	defer func() {
		a.emit(r, &contract.TurnEnd{Turn: st.turns, Message: turnMsg, ToolResults: emptyIfNil(results)})
	}()

	a.syncSystem(ctx, r, provider) // before the turn's input, so the patch precedes it
	for _, m := range input {
		a.appendMessage(r, m)
	}
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}
	a.maybeCompact(ctx, st)
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}

	req, provider, err := a.buildRequest(ctx, r, st.turns, provider)
	if err != nil {
		st.err = err
		a.emit(r, &contract.ErrorEvent{Message: err.Error(), Source: contract.SourceEngine, Fatal: true})
		return false, contract.EndError
	}
	if a.opts.Session != nil && r.persistErr == nil {
		// The request's model, routed or not, becomes the session's model (D-065).
		if err := a.recordModelInfo(context.Background(), provider.Info()); err != nil {
			a.failSessionWrite(r, err)
		}
	}
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}

	msgID := a.newID("msg")
	ts := a.clock().UnixMilli()
	info := provider.Info()
	a.emit(r, &contract.MessageStart{Message: &contract.AssistantMessage{
		ID: msgID, Timestamp: ts, API: info.API, Provider: info.Provider, Model: info.ID, Content: contract.Blocks{},
	}})
	ch, panicMsg := safeStream(ctx, provider, req)
	var res assembled
	if panicMsg != "" {
		res = assembled{msg: &contract.AssistantMessage{
			ID: msgID, Timestamp: ts, API: info.API, Provider: info.Provider, Model: info.ID,
			Content: contract.Blocks{}, StopReason: contract.StopError,
		}}
		res.err = &contract.ProviderError{Message: "provider protocol violation: Stream panicked: " + panicMsg, Code: contract.ErrUnknown}
		res.msg.ErrorMessage = res.err.Error()
	} else {
		res = assemble(ctx, ch, msgID, info, ts, func(e contract.Event) { a.emit(r, e) })
	}
	msg := res.msg
	turnMsg = msg
	st.final = msg
	a.appendMessage(r, msg)
	if msg.Usage != nil {
		st.usage = st.usage.Add(*msg.Usage)
		a.mu.Lock()
		a.usage = a.usage.Add(*msg.Usage)
		a.mu.Unlock()
		cum := st.usage.Add(contract.Usage{})
		miss := a.cacheDet.Observe(msg, cache.ReadPrice(a.modelInfo))
		st.waste.Add(miss)
		a.emit(r, &contract.UsageReport{Turn: st.turns, Usage: *msg.Usage, Cumulative: cum, Cache: msg.Usage.CacheStats(), CumulativeCache: cum.CacheStats(), CacheMiss: miss})
	}
	if res.lateNotice != "" {
		a.emit(r, &contract.ErrorEvent{Message: res.lateNotice, Source: contract.SourceProvider, Code: "late_close"})
	}

	switch msg.StopReason {
	case contract.StopError:
		if res.err.Code == contract.ErrContextOverflow && !st.overflowed {
			// Compact and retry once, as a new turn. The failed message stays in the
			// history but is not sent again (providerView).
			st.overflowed = true
			a.emit(r, &contract.ErrorEvent{
				Message: res.err.Error() + " Compacting the context and retrying.",
				Source:  contract.SourceProvider, Code: string(res.err.Code),
			})
			if a.compact(ctx, st, contract.CompactOverflow) {
				return true, ""
			}
			if ctx.Err() != nil {
				return false, contract.EndAborted
			}
		}
		st.err = res.err
		a.emit(r, &contract.ErrorEvent{Message: res.err.Error(), Source: contract.SourceProvider, Code: string(res.err.Code), Fatal: true})
		return false, contract.EndError
	case contract.StopAborted:
		results = a.answerAll(r, msg.ToolCalls(), "Aborted by user before this tool call ran.")
		return false, contract.EndAborted
	}

	st.overflowed = false
	calls := msg.ToolCalls()
	next = len(calls) > 0
	if next {
		results = a.executeTools(ctx, r, st.turns, calls)
		if ctx.Err() != nil {
			return false, contract.EndAborted
		}
	}
	if a.ext.HasFinishTurn() {
		return a.finishTurn(ctx, st, provider, msg, results, next)
	}
	return next, ""
}

// finishTurn runs the FinishTurn hooks after a turn that ended normally and applies their
// decision: end the run, run another turn (with injected messages) or switch the model.
func (a *Agent) finishTurn(ctx context.Context, st *runState, provider contract.Provider, msg *contract.AssistantMessage, results []*contract.ToolResultMessage, next bool) (bool, contract.EndReason) {
	r := st.run
	a.mu.Lock()
	queued := len(a.steering)+len(a.followUp) > 0
	msgs := cloneMessages(contract.ConversationMessages(a.messages))
	a.mu.Unlock()
	out := &contract.TurnOutcome{
		TurnInfo: contract.TurnInfo{Turn: st.turns, RunID: r.ID, Model: provider.Info()},
		Message:  msg, ToolResults: results, WouldEnd: !next && !queued, Messages: msgs,
	}
	dec, failures := a.ext.FinishTurn(ctx, out)
	a.reportHooks(ctx, r, failures, "finish_turn")
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}
	if dec.SwitchModel != nil {
		if p, err := contract.OpenProvider(dec.SwitchModel.Provider, dec.SwitchModel.Model); err != nil {
			a.emit(r, &contract.ErrorEvent{
				Message: fmt.Sprintf("FinishTurn: cannot switch to %s/%s (%v); the model is unchanged", dec.SwitchModel.Provider, dec.SwitchModel.Model, err),
				Source:  contract.SourceHook, Code: "finish_turn",
			})
		} else if err := a.switchProvider(r, p); err != nil {
			a.emit(r, &contract.ErrorEvent{Message: "FinishTurn: " + err.Error(), Source: contract.SourceHook, Code: "finish_turn"})
		}
	}
	if dec.End {
		if dec.Reason != "" {
			a.emit(r, &contract.ErrorEvent{Message: "A FinishTurn hook ended the run: " + dec.Reason, Source: contract.SourceHook, Code: "finish_turn"})
		}
		return false, contract.EndHook
	}
	if dec.Continue {
		next = true
	}
	if next && len(dec.Inject) > 0 {
		st.inject = append(st.inject, a.userMessage(dec.Inject, contract.OriginExtension))
	}
	return next, ""
}

// switchProvider changes the model in the middle of a run (a sticky switch by a FinishTurn
// hook) and records it in the session.
func (a *Agent) switchProvider(r *Run, p contract.Provider) error {
	a.mu.Lock()
	prev := a.provider
	a.provider = p
	err := a.recordModel(context.Background())
	if err != nil {
		a.provider = prev
	} else {
		r.model = p.Info()
	}
	a.mu.Unlock()
	return err
}

func emptyIfNil(rs []*contract.ToolResultMessage) []*contract.ToolResultMessage {
	if rs == nil {
		return []*contract.ToolResultMessage{}
	}
	return rs
}

// safeStream calls provider.Stream, converting a synchronous panic into a message.
func safeStream(ctx context.Context, p contract.Provider, req *contract.Request) (ch <-chan contract.ProviderEvent, panicMsg string) {
	defer func() {
		if v := recover(); v != nil {
			panicMsg = fmt.Sprint(v)
		}
	}()
	return p.Stream(ctx, req), ""
}

// appendMessage adds m to the conversation and emits its start and end events. Assistant
// messages were already started by the turn; only their end is emitted here.
func (a *Agent) appendMessage(r *Run, m contract.Message) {
	a.persist(r, m)
	a.mu.Lock()
	a.messages = append(a.messages, m)
	a.mu.Unlock()
	if _, isAssistant := m.(*contract.AssistantMessage); !isAssistant {
		a.emit(r, &contract.MessageStart{Message: m})
	}
	a.emit(r, &contract.MessageEnd{Message: m})
}

// persist writes m to the session before it is announced. A failure stops the run with
// a fatal error; the in-memory conversation and the event stream stay complete and
// consistent, but the file is missing m and everything after it.
func (a *Agent) persist(r *Run, m contract.Message) {
	if a.opts.Session == nil || r.persistErr != nil {
		return
	}
	// Background context: an aborted run must still record its final messages.
	if _, err := a.opts.Session.Append(context.Background(), &contract.MessageEntry{Message: m}); err != nil {
		a.failSessionWrite(r, err)
	}
}

// failSessionWrite stops the run after a failed session write.
func (a *Agent) failSessionWrite(r *Run, err error) {
	r.persistErr = err
	a.emit(r, &contract.ErrorEvent{
		Message: fmt.Sprintf("Writing the session failed (%v); the session file is missing this message and any later ones. The run was stopped.", err),
		Source:  contract.SourceSession, Code: "session_write", Fatal: true,
	})
	r.cancel(errSessionWrite)
}

// errSessionWrite is the cancellation cause after a failed session write.
var errSessionWrite = errors.New("session write failed")

// buildRequest assembles the provider request, applies PrepareRequest and then
// TransformContext. It returns the provider the request is for, which a PrepareRequest hook
// may have routed elsewhere.
func (a *Agent) buildRequest(ctx context.Context, r *Run, turn int, provider contract.Provider) (*contract.Request, contract.Provider, error) {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	meta, _ := json.Marshal(map[string]string{"runId": r.ID}) // cannot fail
	a.mu.Lock()
	thinking := a.opts.Thinking // "" when never set; left out of the request then
	a.mu.Unlock()
	view := providerView(msgs)
	if a.ext.HasPrepareRequest() {
		provider, view, thinking = a.prepareRequest(ctx, r, turn, provider, view, thinking)
	}
	req := &contract.Request{
		Messages:        view,
		MaxOutputTokens: a.opts.MaxOutputTokens,
		Thinking:        thinking,
		Metadata:        meta,
	}
	req, err := a.transformRequest(ctx, r, turn, provider, req)
	return req, provider, err
}

// transformRequest runs the TransformContext hooks.
func (a *Agent) transformRequest(ctx context.Context, r *Run, turn int, provider contract.Provider, req *contract.Request) (*contract.Request, error) {
	info := contract.TurnInfo{Turn: turn, RunID: r.ID, Model: provider.Info()}
	req, failures := a.ext.TransformContext(ctx, req, info)
	a.reportHooks(ctx, r, failures, "transform_context")
	if a.opts.TransformContext == nil {
		return req, nil
	}
	clone, err := req.Clone()
	if err != nil {
		return nil, fmt.Errorf("cannot copy the request for TransformContext: %w", err)
	}
	out, err := callTransform(ctx, a.opts.TransformContext, clone, info)
	if err != nil || out == nil {
		if err == nil {
			err = errors.New("returned a nil request")
		}
		a.emit(r, &contract.ErrorEvent{
			Message: "TransformContext failed; sending the untransformed request: " + err.Error(),
			Source:  contract.SourceHook, Code: "transform_context",
		})
		return req, nil
	}
	return out, nil
}

// syncSystem declares the system prompt and the tools to the model. It compares the
// sections and tools the transcript's system messages replay to (what the model has) with
// the ones now wanted (what the engine can run) and, if they differ, appends one system
// message with the patch: changed or new sections, removed sections, added and removed
// tools. The first call appends the leading message with everything. Nothing is appended
// when nothing changed, so the start of every request stays byte-identical and the cached
// prefix survives.
//
// The patch is written to the session but is not a message event: it is not conversation.
func (a *Agent) syncSystem(ctx context.Context, r *Run, provider contract.Provider) {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	desired := contract.DedupeSections(a.buildSystem(ctx, r, provider, msgs))
	tools := a.declaredTools(msgs)
	var have []contract.Section
	if cur := contract.CurrentSystemMessage(msgs); cur != nil {
		have = cur.Sections
	}
	patch := contract.SectionPatch(have, desired)
	added, removed := contract.ToolChanges(contract.CurrentTools(msgs), tools)
	if len(patch) == 0 && len(added) == 0 && len(removed) == 0 {
		return
	}
	sm := &contract.SystemMessage{
		Timestamp: a.clock().UnixMilli(), Sections: patch, ToolsAdded: added, ToolsRemoved: removed,
	}
	a.persist(r, sm)
	a.mu.Lock()
	if !hasSystem(a.messages) {
		a.messages = append(contract.Messages{sm}, a.messages...) // the first one leads
	} else {
		a.messages = append(a.messages, sm)
	}
	a.mu.Unlock()
}

func hasSystem(msgs contract.Messages) bool {
	for _, m := range msgs {
		if _, ok := m.(*contract.SystemMessage); ok {
			return true
		}
	}
	return false
}

// declaredTools are the tools the model is told about by default: those registered with active
// exposure, plus any deferred tool the transcript already declares (once activated it stays
// declared until a PrepareRequest hook drops it). An active tool a PrepareRequest hook dropped stays
// out until a hook adds it back; otherwise every turn would declare it again and the hook would drop
// it again, two system patches per turn.
func (a *Agent) declaredTools(msgs contract.Messages) []contract.ToolSpec {
	have := map[string]bool{}
	for _, t := range contract.CurrentTools(msgs) {
		have[t.Name] = true
	}
	a.mu.Lock()
	hidden := maps.Clone(a.hiddenTools)
	a.mu.Unlock()
	var out []contract.ToolSpec
	for _, spec := range a.opts.Tools.Specs() {
		if !have[spec.Name] && (spec.Exposure == contract.ExposureDeferred || hidden[spec.Name]) {
			continue
		}
		spec.Exposure = ""
		out = append(out, spec)
	}
	return out
}

// buildSystem returns the system prompt sections wanted for the next request: System or
// the SystemBuilder's output, followed by extension contributions.
func (a *Agent) buildSystem(ctx context.Context, r *Run, provider contract.Provider, msgs contract.Messages) []contract.Section {
	pc := contract.PromptContext{CWD: a.opts.CWD, Tools: a.declaredTools(msgs), Model: provider.Info(), Env: a.opts.Env}
	a.mu.Lock()
	base := a.baseSystem
	a.mu.Unlock()
	if a.opts.SystemBuilder != nil {
		parts, err := callBuilder(ctx, a.opts.SystemBuilder, pc)
		if err == nil && len(parts) == 0 {
			err = errors.New("built an empty system prompt")
		}
		if err != nil {
			if ctx.Err() == nil {
				a.emit(r, &contract.ErrorEvent{
					Message: "Building the system prompt failed; using the previous one: " + err.Error(),
					Source:  contract.SourceEngine, Code: "system_prompt",
				})
			}
		} else {
			base = parts
		}
	}
	system := base
	if extra, failures := a.ext.SystemPrompt(ctx, pc); len(extra) > 0 || len(failures) > 0 {
		a.reportHooks(ctx, r, failures, "system_prompt")
		system = append(append([]contract.Section(nil), base...), extra...)
	}
	a.mu.Lock()
	a.baseSystem, a.system = base, system
	a.mu.Unlock()
	return system
}

// reportHooks emits an error event for each failed extension hook (not when the run was
// aborted, which makes hooks fail).
func (a *Agent) reportHooks(ctx context.Context, r *Run, failures []extension.Failure, code string) {
	if ctx.Err() != nil {
		return
	}
	for _, f := range failures {
		a.log.Warn("extension hook failed", "extension", f.Extension, "hook", f.Hook, "err", f.Err)
		a.emit(r, &contract.ErrorEvent{Message: f.Message(), Source: contract.SourceHook, Code: code})
	}
}

func callBuilder(ctx context.Context, fn contract.PromptContributor, pc contract.PromptContext) (parts []contract.Section, err error) {
	defer func() {
		if v := recover(); v != nil {
			parts, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, pc)
}

func callTransform(ctx context.Context, hook contract.TransformContextHook, req *contract.Request, info contract.TurnInfo) (out *contract.Request, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return hook(ctx, req, info)
}

// answerAll gives every call a synthetic error result (for aborted turns), emitting the
// full execution lifecycle so every call is answered.
func (a *Agent) answerAll(r *Run, calls []*contract.ToolCallBlock, text string) []*contract.ToolResultMessage {
	out := make([]*contract.ToolResultMessage, 0, len(calls))
	for _, c := range calls {
		a.emit(r, &contract.ToolExecutionStart{ToolCallID: c.ID, ToolName: c.Name, Args: c.Args})
		res := tool.Fail(text)
		a.emit(r, &contract.ToolExecutionEnd{ToolCallID: c.ID, ToolName: c.Name, Result: res})
		out = append(out, a.resultMessage(c, res))
	}
	for _, m := range out {
		a.appendMessage(r, m)
	}
	return out
}

func (a *Agent) resultMessage(c *contract.ToolCallBlock, res contract.ToolResult) *contract.ToolResultMessage {
	content := res.Content
	if content == nil {
		content = contract.Blocks{}
	}
	return &contract.ToolResultMessage{
		ID: a.newID("msg"), Timestamp: a.clock().UnixMilli(), ToolCallID: c.ID, ToolName: c.Name,
		Content: content, IsError: res.IsError, Details: res.Details,
	}
}

func (a *Agent) setPending(id string, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on {
		a.pending[id] = true
	} else {
		delete(a.pending, id)
	}
}

func (a *Agent) toolNames() string {
	specs := a.opts.Tools.Specs()
	if len(specs) == 0 {
		return "(none)"
	}
	names := make([]string, len(specs))
	for i, s := range specs {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}

// safeExecute runs a tool with args, converting a returned error or a panic into an
// IsError result.
func safeExecute(ctx context.Context, t contract.Tool, c *contract.ToolCallBlock, args json.RawMessage, tc *contract.ToolContext) (res contract.ToolResult) {
	defer func() {
		if v := recover(); v != nil {
			res = tool.WithDetails(tool.Fail(fmt.Sprintf("Tool %q crashed: %v", c.Name, v)),
				map[string]string{"panic": fmt.Sprint(v), "stack": string(debug.Stack())})
		}
	}()
	out, err := t.Execute(ctx, args, tc)
	if err != nil {
		r := tool.Fail("Error: " + err.Error())
		r.Details = out.Details
		return r
	}
	for i, b := range out.Content {
		switch b.(type) {
		case *contract.TextBlock, *contract.ImageBlock:
		default:
			return tool.Fail(fmt.Sprintf("Tool %q returned unsupported content (block %d is %s; only text and image are allowed).", c.Name, i, b.BlockType()))
		}
	}
	if out.Details != nil && !json.Valid(out.Details) {
		out.Details = nil // invalid details would break every JSON consumer
	}
	return out
}

// prepareRequest runs the PrepareRequest hooks on the request about to be sent and applies what
// they decided: the model (for this request), the thinking level, the declared tools (recorded as a
// system patch when they change) and the messages.
func (a *Agent) prepareRequest(ctx context.Context, r *Run, turn int, provider contract.Provider, view contract.Messages, thinking contract.ThinkingLevel) (contract.Provider, contract.Messages, contract.ThinkingLevel) {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	declared := a.declaredTools(msgs)
	names := make([]string, len(declared))
	for i, t := range declared {
		names[i] = t.Name
	}
	startLevel := thinking
	if startLevel == "" {
		startLevel = contract.ThinkingOff
	}
	state := &contract.RequestState{
		Turn: turn, RunID: r.ID, Model: provider.Info(), Thinking: startLevel, ActiveTools: names,
		Messages: cloneMessages(view),
	}
	out, failures := a.ext.PrepareRequest(ctx, state)
	a.reportHooks(ctx, r, failures, "prepare_request")
	if out == state { // every hook failed (or none ran): nothing to apply
		return provider, view, thinking
	}
	fail := func(format string, args ...any) {
		if ctx.Err() == nil {
			a.emit(r, &contract.ErrorEvent{Message: "PrepareRequest: " + fmt.Sprintf(format, args...), Source: contract.SourceHook, Code: "prepare_request"})
		}
	}

	if out.Route != nil && (out.Route.Provider != provider.Info().Provider || out.Route.Model != provider.Info().ID) {
		if p, err := contract.OpenProvider(out.Route.Provider, out.Route.Model); err != nil {
			fail("cannot route to %s/%s (%v); the request goes to %s", out.Route.Provider, out.Route.Model, err, provider.Info().ID)
		} else {
			provider = p
		}
	}
	if out.Thinking != startLevel {
		if !contract.ValidThinkingLevel(out.Thinking) {
			fail("unknown thinking level %q ignored", out.Thinking)
		} else {
			thinking = out.Thinking
		}
	}
	if thinking != "" {
		thinking = contract.ClampThinkingLevel(provider.Info(), thinking)
	}

	// The messages: keep the originals (and so a byte-identical request) unless a hook changed them.
	before, _ := json.Marshal(state.Messages)
	after, _ := json.Marshal(out.Messages)
	if !bytes.Equal(before, after) {
		view = out.Messages
	}

	// Edits the hooks asked to keep: written to the session and applied here and to the conversation.
	if len(out.ContextEdits) > 0 {
		view = a.applyContextEdits(r, out.ContextEdits, view, fail)
	}

	// The tools: a different set is declared with a patch, which also goes into this request.
	if !slices.Equal(out.ActiveTools, names) {
		if specs, err := a.toolSet(out.ActiveTools); err != nil {
			fail("%v; the tool set is unchanged", err)
		} else {
			a.rememberHidden(out.ActiveTools)
			if patch := a.declareTools(r, msgs, specs); patch != nil {
				view = append(append(contract.Messages(nil), view...), patch)
			}
		}
	}
	return provider, view, thinking
}

// rememberHidden records which tools with active exposure a PrepareRequest hook left out of active
// (they stay out of later declarations) and which it put back.
func (a *Agent) rememberHidden(active []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, spec := range a.opts.Tools.Specs() {
		if spec.Exposure == contract.ExposureDeferred {
			continue
		}
		if slices.Contains(active, spec.Name) {
			delete(a.hiddenTools, spec.Name)
		} else {
			a.hiddenTools[spec.Name] = true
		}
	}
}

// toolSet resolves tool names to the registered declarations, in registry order.
func (a *Agent) toolSet(names []string) ([]contract.ToolSpec, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		if _, ok := a.opts.Tools.Get(n); !ok {
			return nil, fmt.Errorf("unknown tool %q", n)
		}
		want[n] = true
	}
	var out []contract.ToolSpec
	for _, spec := range a.opts.Tools.Specs() {
		if want[spec.Name] {
			spec.Exposure = ""
			out = append(out, spec)
		}
	}
	return out, nil
}

// declareTools appends a system message that makes specs the declared tools, when they differ
// from what the transcript declares, and returns it (nil when nothing changed).
func (a *Agent) declareTools(r *Run, msgs contract.Messages, specs []contract.ToolSpec) *contract.SystemMessage {
	added, removed := contract.ToolChanges(contract.CurrentTools(msgs), specs)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	sm := &contract.SystemMessage{Timestamp: a.clock().UnixMilli(), ToolsAdded: added, ToolsRemoved: removed}
	a.persist(r, sm)
	a.mu.Lock()
	a.messages = append(a.messages, sm)
	a.mu.Unlock()
	return sm
}

// wasteOf returns w, or nil when there were no misses.
func wasteOf(w contract.CacheWaste) *contract.CacheWaste {
	if w.MissCount == 0 {
		return nil
	}
	return &w
}

// modelInfo finds a model's information for pricing a cache miss: the agent's current model's,
// else the catalog's (a request the route hook sent to another model).
func (a *Agent) modelInfo(provider, id string) (contract.ModelInfo, bool) {
	if info := a.Provider().Info(); info.Provider == provider && info.ID == id {
		return info, true
	}
	return catalog.Lookup(provider, id)
}
