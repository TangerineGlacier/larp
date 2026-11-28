package subagent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
)

// EntryType is the custom session entry the parent records for each child: its link and usage.
const EntryType = "larp.subagent"

// Child is what became of one child. It is the entry in the parent's session, and the structured
// details of the tool result for front ends.
type Child struct {
	Agent string `json:"agent"`
	// Task is the task as one short line.
	Task string `json:"task"`
	// Session is the child's own session ID (its file names the parent); empty when unsaved.
	Session    string         `json:"session,omitempty"`
	Model      string         `json:"model,omitempty"`
	EndReason  string         `json:"endReason"`
	ToolCalls  int            `json:"toolCalls"`
	DurationMs int64          `json:"durationMs"`
	Usage      contract.Usage `json:"usage"`
	Error      string         `json:"error,omitempty"`
}

// Status is a running child's state, sent as an UpdateDetails tool update ({"child": Status})
// whenever it changes, so a front end can show each child live (TUI-023).
type Status struct {
	// Index counts children from 0 within the call; Tag names it ("scout", or "scout #2" when the
	// call runs several).
	Index int    `json:"index"`
	Tag   string `json:"tag"`
	Task  string `json:"task"`
	// State is "running", "done" or "failed".
	State  string `json:"state"`
	Turns  int    `json:"turns"`
	Tokens int64  `json:"tokens"`
	// LastTool is the tool the child called last.
	LastTool string `json:"lastTool,omitempty"`
}

// StatusUpdate is the details payload of a child's status update.
type StatusUpdate struct {
	Child Status `json:"child"`
}

// Details is the structured data attached to a subagent tool result.
type Details struct {
	Mode     string  `json:"mode"`
	Children []Child `json:"children"`
}

// EntryOf reads a Child from a session entry, when it is one the extension recorded.
func EntryOf(e contract.SessionEntry) (Child, bool) {
	ce, ok := e.(*contract.CustomEntry)
	if !ok || ce.CustomType != EntryType {
		return Child{}, false
	}
	var c Child
	if json.Unmarshal(ce.Data, &c) != nil {
		return Child{}, false
	}
	return c, true
}

// IsChildSession reports whether a session name is one a child's session was given.
func IsChildSession(name string) bool {
	return len(name) >= len(SessionNamePrefix) && name[:len(SessionNamePrefix)] == SessionNamePrefix
}

// note is the one-line usage summary that ends a child's report.
func (c Child) note() string {
	tokens := c.Usage.InputTokens + c.Usage.OutputTokens + c.Usage.CacheReadTokens + c.Usage.CacheWriteTokens
	cost := ""
	if c.Usage.Cost != nil && c.Usage.Cost.Total > 0 {
		cost = fmt.Sprintf(", $%.4f", c.Usage.Cost.Total)
	}
	return fmt.Sprintf("[%s: %d tool calls, %d tokens%s, %.1fs]", c.Agent, c.ToolCalls, tokens, cost, float64(c.DurationMs)/1000)
}

// labelled marks the questions a child asks with its name, so the person knows whose call it is.
type labelled struct {
	next  contract.Approver
	label string
}

// Approve implements contract.Approver.
func (l labelled) Approve(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	req.Title = l.label + ": " + req.Title
	return l.next.Approve(ctx, req)
}
