package teabridge

import (
	"context"
	"errors"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
)

// ApprovalRequestMsg asks the program to show a dialog for one tool call that a hook wants the
// user to approve (CORE-098). Call Reply exactly once with the user's answer; later calls, and
// calls after the engine stopped waiting (see ApprovalEndedMsg), do nothing. It is safe to call
// Reply from Update or from a command.
//
// Requests arrive one at a time in tool-call order, but a UI should still cope with a second
// one arriving before it has handled ApprovalEndedMsg for the first.
type ApprovalRequestMsg struct {
	Request contract.ApprovalRequest
	Reply   func(contract.ApprovalResponse)
}

// ApprovalEndedMsg tells the program that the engine stopped waiting for the answer to the
// request for ToolCallID: the run was aborted, or the approval timeout passed (TimedOut). A UI
// closes the dialog for that call.
type ApprovalEndedMsg struct {
	ToolCallID string
	TimedOut   bool
}

// Sender is where an Approver delivers messages, normally a *tea.Program.
type Sender interface {
	Send(msg tea.Msg)
}

// Approver is a contract.Approver that turns each request into an ApprovalRequestMsg for a
// Bubble Tea program. Register it with agent.SetApprover once the program exists:
//
//	p := tea.NewProgram(model)
//	a.SetApprover(teabridge.NewApprover(p))
type Approver struct{ to Sender }

var _ contract.Approver = (*Approver)(nil)

// NewApprover returns an Approver that sends to to.
func NewApprover(to Sender) *Approver { return &Approver{to: to} }

// Approve implements contract.Approver. It returns the answer given to Reply, or ctx's error
// (after sending ApprovalEndedMsg) when the engine stops waiting first.
func (a *Approver) Approve(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	answer := make(chan contract.ApprovalResponse, 1)
	var once sync.Once
	reply := func(r contract.ApprovalResponse) { once.Do(func() { answer <- r }) }
	a.to.Send(ApprovalRequestMsg{Request: req, Reply: reply})
	select {
	case r := <-answer:
		return r, nil
	case <-ctx.Done():
		once.Do(func() {}) // no answer is taken from now on
		a.to.Send(ApprovalEndedMsg{ToolCallID: req.ToolCallID, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)})
		return contract.ApprovalResponse{}, ctx.Err()
	}
}
