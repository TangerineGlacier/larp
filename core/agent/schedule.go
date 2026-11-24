package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// prepared is a tool call that passed preparation and is ready to be scheduled.
type prepared struct {
	idx  int
	turn int
	call *contract.ToolCallBlock
	tool contract.Tool
	args json.RawMessage
	tc   *contract.ToolContext
	live *atomic.Bool
	conc contract.Concurrency
	deps []chan struct{} // closed when each conflicting earlier call finishes
	done chan struct{}
	// ask is the approval the call waits for before it runs (nil: none). askPrev is closed when
	// the previous ask of the turn has been answered, so asks are presented one at a time in
	// call order; askDone is closed when this one has been.
	ask              *contract.ApprovalRequest
	askPrev, askDone chan struct{}
}

// executeTools runs a turn's tool calls and appends their results in call order.
//
// Calls are prepared one by one in source order (validation, hooks, concurrency). Each
// prepared call then runs in its own goroutine once every earlier call it conflicts with
// has finished: an exclusive call conflicts with everything, keyed calls conflict when
// their keys overlap, shared calls conflict only with exclusive ones. Because the order
// is transitive, an exclusive call is a full barrier.
func (a *Agent) executeTools(ctx context.Context, r *Run, turn int, calls []*contract.ToolCallBlock) []*contract.ToolResultMessage {
	results := make([]contract.ToolResult, len(calls))
	var runnable []*prepared
	var lastAsk chan struct{}
	for i, c := range calls {
		p, res, ok := a.prepare(ctx, r, turn, i, c)
		if !ok {
			a.emit(r, &contract.ToolExecutionStart{ToolCallID: c.ID, ToolName: c.Name, Args: c.Args})
			a.emit(r, &contract.ToolExecutionEnd{ToolCallID: c.ID, ToolName: c.Name, Result: res})
			results[i] = res
			continue
		}
		for _, earlier := range runnable {
			if conflicts(earlier.conc, p.conc) {
				p.deps = append(p.deps, earlier.done)
			}
		}
		if p.ask != nil {
			p.askPrev, p.askDone = lastAsk, make(chan struct{})
			lastAsk = p.askDone
		}
		runnable = append(runnable, p)
	}

	var wg sync.WaitGroup
	for _, p := range runnable {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(p.done)
			results[p.idx] = a.runPrepared(ctx, r, p)
		}()
	}
	wg.Wait()

	out := make([]*contract.ToolResultMessage, len(calls))
	for i, c := range calls {
		out[i] = a.resultMessage(c, results[i])
		a.appendMessage(r, out[i])
	}
	return out
}

// conflicts reports whether two calls must not overlap.
func conflicts(a, b contract.Concurrency) bool {
	if a.Mode == contract.ConcurrencyExclusive || b.Mode == contract.ConcurrencyExclusive {
		return true
	}
	if a.Mode == contract.ConcurrencyKeyed && b.Mode == contract.ConcurrencyKeyed {
		for _, k := range a.Keys {
			if slices.Contains(b.Keys, k) {
				return true
			}
		}
	}
	return false
}

// prepare validates a call and builds its context. It returns ok=false with an error
// result for calls that must not run.
func (a *Agent) prepare(ctx context.Context, r *Run, turn int, i int, c *contract.ToolCallBlock) (*prepared, contract.ToolResult, bool) {
	if ctx.Err() != nil {
		return nil, tool.Fail("Aborted by user before this tool call ran."), false
	}
	if c.ArgsError != "" {
		return nil, tool.Fail(fmt.Sprintf("Tool call %q was not executed: %s", c.Name, c.ArgsError)), false
	}
	t, ok := a.opts.Tools.Get(c.Name)
	if !ok {
		return nil, tool.Fail(fmt.Sprintf("Unknown tool %q. Available tools: %s.", c.Name, a.toolNames())), false
	}
	if err := tool.ValidateArgs(t.Spec(), c.Args); err != nil {
		return nil, tool.Fail(err.Error()), false
	}
	dec, failures := a.ext.BeforeToolCall(ctx, contract.ToolCallInfo{ToolCallID: c.ID, ToolName: c.Name, Args: c.Args, Turn: turn, RunID: r.ID},
		func(args json.RawMessage) error { return tool.ValidateArgs(t.Spec(), args) })
	a.reportHooks(ctx, r, failures, "before_tool_call")
	if ctx.Err() != nil {
		return nil, tool.Fail("Aborted by user before this tool call ran."), false
	}
	if dec.Blocked {
		return nil, tool.Fail(dec.Reason), false
	}
	live := &atomic.Bool{}
	live.Store(true)
	tc := &contract.ToolContext{
		CWD: a.opts.CWD, Env: a.opts.Env, Files: a.opts.Files, Model: r.model, ToolCallID: c.ID, Approver: a.currentApprover(),
		Update: func(u contract.ToolUpdate) {
			if live.Load() {
				a.emit(r, &contract.ToolExecutionUpdate{ToolCallID: c.ID, ToolName: c.Name, Update: u})
			}
		},
	}
	p := &prepared{idx: i, turn: turn, call: c, tool: t, args: dec.Args, tc: tc, live: live, done: make(chan struct{}), ask: dec.Ask}
	p.conc = safeConcurrency(t, p.args, tc)
	return p, contract.ToolResult{}, true
}

// safeConcurrency asks the tool how it may be scheduled. Unknown modes and panics are
// treated as exclusive.
func safeConcurrency(t contract.Tool, args json.RawMessage, tc *contract.ToolContext) (c contract.Concurrency) {
	defer func() {
		if recover() != nil {
			c = tool.Exclusive()
		}
	}()
	c = t.Concurrency(args, tc)
	switch c.Mode {
	case contract.ConcurrencyShared, contract.ConcurrencyExclusive:
		return c
	case contract.ConcurrencyKeyed:
		if len(c.Keys) > 0 {
			return c
		}
	}
	return tool.Exclusive()
}

// runPrepared waits for the call's dependencies, then executes it through its lifecycle.
func (a *Agent) runPrepared(ctx context.Context, r *Run, p *prepared) contract.ToolResult {
	if p.ask != nil {
		if res, ok := a.awaitApproval(ctx, r, p); !ok {
			a.emit(r, &contract.ToolExecutionStart{ToolCallID: p.call.ID, ToolName: p.call.Name, Args: p.args})
			a.emit(r, &contract.ToolExecutionEnd{ToolCallID: p.call.ID, ToolName: p.call.Name, Result: res})
			return res
		}
	}
	for _, d := range p.deps {
		select {
		case <-d:
		case <-ctx.Done():
		}
	}
	c := p.call
	a.emit(r, &contract.ToolExecutionStart{ToolCallID: c.ID, ToolName: c.Name, Args: p.args})
	if ctx.Err() != nil {
		res := tool.Fail("Aborted by user before this tool call ran.")
		a.emit(r, &contract.ToolExecutionEnd{ToolCallID: c.ID, ToolName: c.Name, Result: res})
		return res
	}
	a.setPending(c.ID, true)
	started := time.Now()
	res := safeExecute(ctx, p.tool, c, p.args, p.tc)
	p.live.Store(false)
	res, failures := a.ext.AfterToolCall(ctx, contract.ToolCallInfo{ToolCallID: c.ID, ToolName: c.Name, Args: p.args, Turn: p.turn, RunID: r.ID}, res)
	a.reportHooks(ctx, r, failures, "after_tool_call")
	dur := time.Since(started).Milliseconds()
	a.setPending(c.ID, false)
	a.emit(r, &contract.ToolExecutionEnd{ToolCallID: c.ID, ToolName: c.Name, Result: res, DurationMs: dur})
	return res
}
