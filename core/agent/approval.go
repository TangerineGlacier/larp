package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// approverBox lets an atomic.Pointer hold an interface value.
type approverBox struct{ a contract.Approver }

// SetApprover sets the Approver that answers the questions BeforeToolCall hooks ask the user
// (BeforeDecision.Ask), replacing Options.Approver or an earlier call. nil removes it, so
// asks block their calls. The interactive terminal UI is built after the agent, so it
// registers itself here. A request already waiting stays with the Approver it was given to.
func (a *Agent) SetApprover(ap contract.Approver) {
	if ap == nil {
		a.approver.Store(nil)
		return
	}
	a.approver.Store(&approverBox{ap})
}

// Approver returns the current Approver (Options.Approver or the last SetApprover), or nil when
// there is none. Extensions that ask the user outside a tool call look it up when they ask.
func (a *Agent) Approver() contract.Approver { return a.currentApprover() }

// currentApprover returns the Approver, or nil when there is none.
func (a *Agent) currentApprover() contract.Approver {
	if b := a.approver.Load(); b != nil {
		return b.a
	}
	return nil
}

// noUIReason is what the model is told when an ask cannot be put to anyone.
const noUIReason = "This action needs the user's approval, but no one can be asked here (no approval UI is attached to this run). " +
	"Do not retry it unchanged. Choose a different approach, or tell the user which action needs their approval."

// awaitApproval puts p's ask to the Approver and reports whether the call may run. Asks are
// presented one at a time, in call order: it first waits for the previous ask of the turn to
// finish. When it returns false, the result is the answer to give the model.
func (a *Agent) awaitApproval(ctx context.Context, r *Run, p *prepared) (contract.ToolResult, bool) {
	defer close(p.askDone)
	c := p.call

	req := *p.ask
	req.ToolCallID, req.ToolName, req.Args = c.ID, c.Name, p.args
	req.TimeoutMs = a.opts.ApprovalTimeout.Milliseconds()

	resolve := func(resp contract.ApprovalResponse, by contract.ApprovalBy) {
		a.emit(r, &contract.ApprovalResolved{
			ToolCallID: c.ID, ToolName: c.Name, Choice: resp.Choice, By: by, Rule: resp.Rule, Message: resp.Message,
		})
		if req.Resolved != nil {
			callResolved(req.Resolved, resp, by)
		}
	}

	ap := a.currentApprover()
	if ap == nil {
		resolve(contract.ApprovalResponse{Choice: contract.Deny, Message: noUIReason}, contract.ByNoUI)
		return tool.Fail(noUIReason), false
	}

	if p.askPrev != nil {
		select {
		case <-p.askPrev:
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		return tool.Fail(abortedBeforeRun), false
	}

	a.emit(r, &contract.ApprovalRequested{
		ToolCallID: c.ID, ToolName: c.Name, Args: req.Args, Title: req.Title, Message: req.Message,
		Tier: req.Tier, Options: req.Offers(), Rule: req.Rule, TimeoutMs: req.TimeoutMs,
	})
	resp, by := a.ask(ctx, ap, req)
	if by == contract.ByUser && !a.allowed(req, resp) {
		by, resp = contract.ByError, contract.ApprovalResponse{
			Choice: contract.Deny, Message: fmt.Sprintf("the approval UI answered %q, which was not offered", resp.Choice),
		}
	}
	resolve(resp, by)

	switch {
	case resp.Choice != contract.Deny:
		return contract.ToolResult{}, true
	case by == contract.ByAbort:
		return tool.Fail(abortedBeforeRun), false
	case by == contract.ByTimeout:
		return tool.Fail(fmt.Sprintf("Not approved: the user did not answer within %s, so the call was denied.", a.opts.ApprovalTimeout)), false
	case by == contract.ByError:
		return tool.Fail(fmt.Sprintf("Not approved: the approval request failed (%s).", resp.Message)), false
	}
	return tool.Fail(deniedMessage(c.Name, resp.Message)), false
}

// deniedMessage is what the model is told about a call the user denied. With no note from the
// user it is told to stop and ask (TUI-004: "the model is told to wait"); a model told only
// "denied" may retry the call, or another way of doing the same, again and again. A note is the
// user's own direction and is passed on instead.
func deniedMessage(tool, note string) string {
	msg := fmt.Sprintf("The user denied this %s call.", tool)
	if note != "" {
		return msg + " The user says: " + note
	}
	return msg + " Do not retry it or do the same another way: stop and ask the user how to go on."
}

// abortedBeforeRun is the result of a call that an abort stopped before it ran.
const abortedBeforeRun = "Aborted by user before this tool call ran."

// allowed reports whether resp is a choice the request offered. A UI that answers with a choice
// it was not offered (allow_always for a request with no rule) is treated as failing.
func (a *Agent) allowed(req contract.ApprovalRequest, resp contract.ApprovalResponse) bool {
	if !resp.Choice.Valid() {
		return false
	}
	for _, c := range req.Offers() {
		if c == resp.Choice {
			return true
		}
	}
	return false
}

// ask calls the Approver and returns its answer, and who gave it. The wait ends when the run is
// aborted (ByAbort) or the approval timeout passes (ByTimeout), even when the Approver does
// not return; any other failure of the Approver is ByError. Every way of not getting an answer
// is a denial.
func (a *Agent) ask(ctx context.Context, ap contract.Approver, req contract.ApprovalRequest) (contract.ApprovalResponse, contract.ApprovalBy) {
	actx, cancel := ctx, context.CancelFunc(func() {})
	if a.opts.ApprovalTimeout > 0 {
		actx, cancel = context.WithTimeout(ctx, a.opts.ApprovalTimeout)
	}
	defer cancel()

	type answer struct {
		resp contract.ApprovalResponse
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		var out answer
		defer func() {
			if v := recover(); v != nil {
				out = answer{err: fmt.Errorf("panic: %v", v)}
			}
			ch <- out
		}()
		out.resp, out.err = ap.Approve(actx, req)
	}()

	deny := func(by contract.ApprovalBy, msg string) (contract.ApprovalResponse, contract.ApprovalBy) {
		return contract.ApprovalResponse{Choice: contract.Deny, Message: msg}, by
	}
	var got answer
	select {
	case got = <-ch:
	case <-actx.Done():
		if ctx.Err() != nil {
			return deny(contract.ByAbort, "")
		}
		// The approval timeout passed. An answer that arrived at the same moment still counts.
		select {
		case got = <-ch:
		default:
			return deny(contract.ByTimeout, fmt.Sprintf("no answer within %s", a.opts.ApprovalTimeout))
		}
	}
	if ctx.Err() != nil {
		return deny(contract.ByAbort, "")
	}
	if got.err != nil {
		if errors.Is(got.err, context.DeadlineExceeded) && a.opts.ApprovalTimeout > 0 {
			return deny(contract.ByTimeout, fmt.Sprintf("no answer within %s", a.opts.ApprovalTimeout))
		}
		a.log.Warn("approver failed", "tool", req.ToolName, "err", got.err)
		return deny(contract.ByError, got.err.Error())
	}
	return got.resp, contract.ByUser
}

// callResolved calls an ApprovalRequest.Resolved callback, ignoring a panic in it.
func callResolved(fn func(contract.ApprovalResponse, contract.ApprovalBy), resp contract.ApprovalResponse, by contract.ApprovalBy) {
	defer func() { _ = recover() }()
	fn(resp, by)
}

// appendCustomEntry appends an extension's custom session entry (ExtensionAPI.AppendEntry). An
// agent without a session drops it.
func (a *Agent) appendCustomEntry(ctx context.Context, customType string, data json.RawMessage) error {
	if a.opts.Session == nil {
		return nil
	}
	_, err := a.opts.Session.Append(ctx, &contract.CustomEntry{CustomType: customType, Data: data})
	return err
}

// customEntries returns the data of the session's custom entries of one type
// (ExtensionAPI.CustomEntries).
func (a *Agent) customEntries(customType string) []json.RawMessage {
	if a.opts.Session == nil {
		return nil
	}
	var out []json.RawMessage
	for _, e := range a.opts.Session.Entries() {
		if c, ok := e.(*contract.CustomEntry); ok && c.CustomType == customType {
			out = append(out, c.Data)
		}
	}
	return out
}

// emitDecision emits a decision event in the active run (ExtensionAPI.EmitDecision). With no run
// (a SessionEnd hook) it is dropped, because events belong to runs.
func (a *Agent) emitDecision(d *contract.DecisionMade) {
	a.mu.Lock()
	r := a.run
	a.mu.Unlock()
	if r != nil {
		a.emit(r, d)
	}
}
