package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// runState is the per-run bookkeeping of runLoop.
type runState struct {
	run   *Run
	turns int
	usage contract.Usage
	final *contract.AssistantMessage
	err   error
}

func (a *Agent) emit(r *Run, e contract.Event) { a.bus.Emit(r.ID, e) }

// runLoop drives one run to completion. It always emits agent_start first and agent_end
// last, and leaves every tool call answered.
func (a *Agent) runLoop(ctx context.Context, r *Run, input []*contract.UserMessage) {
	st := &runState{run: r}
	reason := contract.EndCompleted
	defer func() {
		r.result = RunResult{Reason: reason, Turns: st.turns, Usage: st.usage, FinalMessage: st.final, Err: st.err}
		a.emit(r, &contract.AgentEnd{Reason: reason, Turns: st.turns, Usage: st.usage, FinalMessage: st.final})
		a.mu.Lock()
		a.run = nil
		a.mu.Unlock()
		close(r.done)
	}()

	a.mu.Lock()
	provider := a.provider
	a.mu.Unlock()
	a.emit(r, &contract.AgentStart{ContractVersion: contract.ContractVersion, Model: provider.Info()})

	pending := input
	for {
		if st.turns >= a.opts.MaxTurns {
			reason = contract.EndMaxTurns
			return
		}
		st.turns++
		next, end := a.turn(ctx, st, provider, pending)
		pending = nil
		if end != "" {
			reason = end
			return
		}
		if !next {
			return
		}
	}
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
		st.err = res.err
		a.emit(r, &contract.ErrorEvent{Message: res.err.Error(), Source: contract.SourceProvider, Code: string(res.err.Code), Fatal: true})
		return false, contract.EndError
	case contract.StopAborted:
		results = a.answerAll(r, msg.ToolCalls(), "Aborted by user before this tool call ran.")
		return false, contract.EndAborted
	}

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
	a.mu.Lock()
	a.messages = append(a.messages, m)
	a.mu.Unlock()
	if _, isAssistant := m.(*contract.AssistantMessage); !isAssistant {
		a.emit(r, &contract.MessageStart{Message: m})
	}
	a.emit(r, &contract.MessageEnd{Message: m})
}

// buildRequest assembles the provider request and applies TransformContext.
func (a *Agent) buildRequest(ctx context.Context, r *Run, turn int, provider contract.Provider) (*contract.Request, error) {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	meta, _ := json.Marshal(map[string]string{"runId": r.ID}) // cannot fail
	req := &contract.Request{
		System:          append([]contract.SystemPart(nil), a.opts.System...),
		Messages:        msgs,
		Tools:           a.opts.Tools.Specs(),
		MaxOutputTokens: a.opts.MaxOutputTokens,
		Thinking:        a.opts.Thinking,
		Metadata:        meta,
	}
	if a.opts.TransformContext == nil {
		return req, nil
	}
	clone, err := req.Clone()
	if err != nil {
		return nil, fmt.Errorf("cannot copy the request for TransformContext: %w", err)
	}
	out, err := callTransform(ctx, a.opts.TransformContext, clone, contract.TurnInfo{Turn: turn, RunID: r.ID, Model: provider.Info()})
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

// executeTools runs the turn's tool calls and appends their results in call order.
func (a *Agent) executeTools(ctx context.Context, r *Run, turn int, calls []*contract.ToolCallBlock) []*contract.ToolResultMessage {
	results := make([]contract.ToolResult, len(calls))
	for i, c := range calls {
		results[i] = a.executeCall(ctx, r, turn, c)
	}
	out := make([]*contract.ToolResultMessage, len(calls))
	for i, c := range calls {
		out[i] = a.resultMessage(c, results[i])
		a.appendMessage(r, out[i])
	}
	return out
}

// executeCall runs one call through its full lifecycle and returns its result. It never
// panics: every failure becomes an IsError result.
func (a *Agent) executeCall(ctx context.Context, r *Run, turn int, c *contract.ToolCallBlock) contract.ToolResult {
	a.emit(r, &contract.ToolExecutionStart{ToolCallID: c.ID, ToolName: c.Name, Args: c.Args})
	started := time.Now()
	res, ran := a.runCall(ctx, r, turn, c)
	var dur int64
	if ran {
		dur = time.Since(started).Milliseconds()
	}
	a.emit(r, &contract.ToolExecutionEnd{ToolCallID: c.ID, ToolName: c.Name, Result: res, DurationMs: dur})
	return res
}

func (a *Agent) runCall(ctx context.Context, r *Run, _ int, c *contract.ToolCallBlock) (res contract.ToolResult, ran bool) {
	if ctx.Err() != nil {
		return tool.Fail("Aborted by user before this tool call ran."), false
	}
	if c.ArgsError != "" {
		return tool.Fail(fmt.Sprintf("Tool call %q was not executed: %s", c.Name, c.ArgsError)), false
	}
	t, ok := a.opts.Tools.Get(c.Name)
	if !ok {
		return tool.Fail(fmt.Sprintf("Unknown tool %q. Available tools: %s.", c.Name, a.toolNames())), false
	}
	spec := t.Spec()
	if err := tool.ValidateArgs(spec, c.Args); err != nil {
		return tool.Fail(err.Error()), false
	}

	var live atomic.Bool
	live.Store(true)
	tc := &contract.ToolContext{
		CWD: a.opts.CWD, Env: a.opts.Env, Files: a.opts.Files, Model: r.model, ToolCallID: c.ID,
		Update: func(u contract.ToolUpdate) {
			if live.Load() {
				a.emit(r, &contract.ToolExecutionUpdate{ToolCallID: c.ID, ToolName: c.Name, Update: u})
			}
		},
	}
	a.setPending(c.ID, true)
	defer a.setPending(c.ID, false)
	defer live.Store(false)
	return safeExecute(ctx, t, c, tc), true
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

// safeExecute runs a tool, converting a returned error or a panic into an IsError result.
func safeExecute(ctx context.Context, t contract.Tool, c *contract.ToolCallBlock, tc *contract.ToolContext) (res contract.ToolResult) {
	defer func() {
		if v := recover(); v != nil {
			res = tool.WithDetails(tool.Fail(fmt.Sprintf("Tool %q crashed: %v", c.Name, v)),
				map[string]string{"panic": fmt.Sprint(v), "stack": string(debug.Stack())})
		}
	}()
	out, err := t.Execute(ctx, c.Args, tc)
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
