package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/extension"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// runState is the per-run bookkeeping of runLoop.
type runState struct {
	run   *Run
	turns int
	usage contract.Usage
	final *contract.AssistantMessage
	err   error
	// compacted is set when this run compacted the context; overflowed while a
	// context_overflow is being retried after compaction.
	compacted, overflowed bool
	// thresholdFailedAt is the context estimate at which a threshold compaction last
	// changed nothing (0 if none). It is retried only once the context has grown.
	thresholdFailedAt int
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
		r.emits.Wait() // in-flight QueueUpdate emits land before agent_end
		a.emit(r, &contract.AgentEnd{Reason: reason, Turns: st.turns, Usage: st.usage, FinalMessage: st.final})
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
		next, end := a.turn(ctx, st, provider, pending)
		if end != "" {
			reason = end
			return
		}
		pending = a.drainQueue(r, !next)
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

	req, err := a.buildRequest(ctx, r, st.turns, provider)
	if err != nil {
		st.err = err
		a.emit(r, &contract.ErrorEvent{Message: err.Error(), Source: contract.SourceEngine, Fatal: true})
		return false, contract.EndError
	}
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}

	msgID := a.newID("msg")
	ts := a.clock().UnixMilli()
	info := provider.Info()
	a.emit(r, &contract.MessageStart{Message: &contract.AssistantMessage{
		ID: msgID, Timestamp: ts, Provider: info.Provider, Model: info.ID, Content: contract.Blocks{},
	}})
	ch, panicMsg := safeStream(ctx, provider, req)
	var res assembled
	if panicMsg != "" {
		res = assembled{msg: &contract.AssistantMessage{
			ID: msgID, Timestamp: ts, Provider: info.Provider, Model: info.ID,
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
		a.emit(r, &contract.UsageReport{Turn: st.turns, Usage: *msg.Usage, Cumulative: st.usage.Add(contract.Usage{})})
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
	if len(calls) == 0 {
		return false, ""
	}
	results = a.executeTools(ctx, r, st.turns, calls)
	if ctx.Err() != nil {
		return false, contract.EndAborted
	}
	return true, ""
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
		r.persistErr = err
		a.emit(r, &contract.ErrorEvent{
			Message: fmt.Sprintf("Writing the session failed (%v); the session file is missing this message and any later ones. The run was stopped.", err),
			Source:  contract.SourceSession, Code: "session_write", Fatal: true,
		})
		r.cancel(errSessionWrite)
	}
}

// errSessionWrite is the cancellation cause after a failed session write.
var errSessionWrite = errors.New("session write failed")

// buildRequest assembles the provider request and applies TransformContext.
func (a *Agent) buildRequest(ctx context.Context, r *Run, turn int, provider contract.Provider) (*contract.Request, error) {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	meta, _ := json.Marshal(map[string]string{"runId": r.ID}) // cannot fail
	system := a.buildSystem(ctx, r, provider)
	req := &contract.Request{
		System:          append([]contract.SystemPart(nil), system...),
		Messages:        providerView(msgs),
		Tools:           a.opts.Tools.Specs(),
		MaxOutputTokens: a.opts.MaxOutputTokens,
		Thinking:        a.opts.Thinking,
		Metadata:        meta,
	}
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

// buildSystem returns the system prompt for the next request: System or the
// SystemBuilder's output, followed by extension contributions.
func (a *Agent) buildSystem(ctx context.Context, r *Run, provider contract.Provider) []contract.SystemPart {
	pc := contract.PromptContext{CWD: a.opts.CWD, Tools: a.opts.Tools.Specs(), Model: provider.Info(), Env: a.opts.Env}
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
		system = append(append([]contract.SystemPart(nil), base...), extra...)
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

func callBuilder(ctx context.Context, fn contract.PromptContributor, pc contract.PromptContext) (parts []contract.SystemPart, err error) {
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
