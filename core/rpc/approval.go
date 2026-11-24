package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultApprovalTimeout is how long a client has to answer a question about a tool call when
// Options.ApprovalTimeout is 0. A client that never answers (it ignores extension_ui_request)
// must not hang a run for ever, so the call is denied when this passes.
const DefaultApprovalTimeout = 5 * time.Minute

// The labels of a select question, as the client shows and returns them.
var choiceLabels = map[contract.ApprovalChoice]string{
	contract.AllowOnce:   "Allow once",
	contract.AllowAlways: "Allow always",
	contract.Deny:        "Deny",
}

// approvalTimeout is the effective timeout: Options.ApprovalTimeout, the default for 0 and none
// (0 to the engine) for a negative value.
func (s *server) approvalTimeout() time.Duration {
	switch t := s.opts.ApprovalTimeout; {
	case t < 0:
		return 0
	case t == 0:
		return DefaultApprovalTimeout
	default:
		return t
	}
}

// uiApprover answers the agent's approval requests by asking the client with pi's
// extension_ui_request: a select (allow once, allow always, deny) when "always" is offered,
// else a confirm.
type uiApprover struct{ s *server }

// Approve implements contract.Approver. It returns when the client answers or ctx ends (the
// run was aborted, the approval timeout passed, or the agent closed).
func (u uiApprover) Approve(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	s := u.s
	offers := req.Offers()
	ur := contract.RPCExtensionUIRequest{
		Type: contract.RPCLineExtensionUIRequest, Method: contract.UIMethodConfirm, Title: req.Title,
		Timeout: req.TimeoutMs, ToolCallID: req.ToolCallID, ToolName: req.ToolName, Args: req.Args,
		Tier: req.Tier, Rule: req.Rule,
	}
	if ur.Title == "" {
		ur.Title = "Allow " + req.ToolName + "?"
	}
	detail := strings.TrimSpace(req.Message + "\n" + callSummary(req))
	if len(offers) > 2 {
		ur.Method = contract.UIMethodSelect
		ur.Title += "\n" + detail
		for _, c := range offers {
			ur.Options = append(ur.Options, choiceLabels[c])
		}
	} else {
		ur.Message = detail
	}

	ch := make(chan contract.RPCExtensionUIResponse, 1)
	s.uiMu.Lock()
	s.uiSeq++
	ur.ID = fmt.Sprintf("ui_%d", s.uiSeq)
	if s.uiPending == nil {
		s.uiPending = map[string]chan contract.RPCExtensionUIResponse{}
	}
	s.uiPending[ur.ID] = ch
	s.uiMu.Unlock()
	defer func() {
		s.uiMu.Lock()
		delete(s.uiPending, ur.ID)
		s.uiMu.Unlock()
	}()

	// Not under the command gate: a command that waits for the run to end must not keep this
	// question from reaching the client.
	s.write(ur)
	select {
	case r := <-ch:
		return uiChoice(req, ur, r)
	case <-ctx.Done():
		return contract.ApprovalResponse{}, ctx.Err()
	}
}

// callSummary is one line naming the call, for clients that show only the text.
func callSummary(req contract.ApprovalRequest) string {
	args := strings.TrimSpace(string(req.Args))
	if len(args) > 300 {
		args = args[:300] + "…"
	}
	return fmt.Sprintf("%s %s", req.ToolName, args)
}

// uiChoice turns the client's answer into an approval response.
func uiChoice(req contract.ApprovalRequest, ur contract.RPCExtensionUIRequest, r contract.RPCExtensionUIResponse) (contract.ApprovalResponse, error) {
	if r.Cancelled {
		return contract.ApprovalResponse{Choice: contract.Deny, Message: r.Message}, nil
	}
	switch {
	case r.Value != nil:
		for c, label := range choiceLabels {
			if strings.EqualFold(*r.Value, label) || strings.EqualFold(*r.Value, string(c)) {
				resp := contract.ApprovalResponse{Choice: c, Message: r.Message}
				if c == contract.AllowAlways {
					resp.Rule = req.Rule
					if r.Rule != "" {
						resp.Rule = r.Rule
					}
				}
				return resp, nil
			}
		}
		return contract.ApprovalResponse{}, fmt.Errorf("the client answered %q, which is not one of %v", *r.Value, ur.Options)
	case r.Confirmed != nil:
		if *r.Confirmed {
			return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
		}
		return contract.ApprovalResponse{Choice: contract.Deny, Message: r.Message}, nil
	}
	return contract.ApprovalResponse{}, fmt.Errorf("the client's answer to %s has no value, confirmed or cancelled", ur.ID)
}

// uiResponse routes a client's extension_ui_response to the question it answers. Answers to
// unknown questions (already answered, timed out, or from an earlier session) are ignored, as
// in pi. Nothing is written back.
func (s *server) uiResponse(line []byte) {
	var r contract.RPCExtensionUIResponse
	if err := json.Unmarshal(line, &r); err != nil {
		s.log.Warn("bad extension_ui_response", "err", err)
		return
	}
	s.uiMu.Lock()
	ch, ok := s.uiPending[r.ID]
	delete(s.uiPending, r.ID)
	s.uiMu.Unlock()
	if !ok {
		s.log.Debug("extension_ui_response for no pending question", "id", r.ID)
		return
	}
	ch <- r // buffered: one answer per question
}
