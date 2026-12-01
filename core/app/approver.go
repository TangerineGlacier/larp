package app

import (
	"context"
	"errors"

	"github.com/TangerineGlacier/larp/core/contract"
)

// errNoApprover is returned when an extension asks and no approver is attached to the agent.
var errNoApprover = errors.New("no approval UI is attached to the agent")

// agentApprover forwards a question to the approver of the runtime's current agent at the moment
// it is asked. Extensions are built before the front end exists, and the TUI attaches its
// approver later (agent.SetApprover), also to the agents of later sessions. A question asked
// outside a tool call, like the MCP client's about a project's servers (CORE-120), would
// otherwise find no one to ask.
type agentApprover struct{ r *Runtime }

var _ contract.Approver = agentApprover{}

// Approve implements contract.Approver.
func (a agentApprover) Approve(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	ag := a.r.Agent()
	if ag == nil {
		return contract.ApprovalResponse{}, errNoApprover
	}
	ap := ag.Approver()
	if ap == nil {
		return contract.ApprovalResponse{}, errNoApprover
	}
	return ap.Approve(ctx, req)
}
