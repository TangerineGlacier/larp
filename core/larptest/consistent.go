package larptest

import (
	"fmt"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// CheckConsistent verifies the conversation invariant the engine keeps even across aborts:
// every tool call in an assistant message is answered by exactly one tool-result message
// after it and before the next assistant message, and no tool result answers a call that
// was not made. It returns a description of the first problem, or "".
func CheckConsistent(messages contract.Messages) string {
	var open map[string]bool // calls of the latest assistant message still unanswered
	var order []string
	answered := map[string]bool{}
	for i, m := range messages {
		switch m := m.(type) {
		case *contract.AssistantMessage:
			for _, id := range order {
				if open[id] {
					return fmt.Sprintf("message %d (%s): tool call %s was never answered", i, m.ID, id)
				}
			}
			open, order = map[string]bool{}, nil
			for _, c := range m.ToolCalls() {
				if open[c.ID] || answered[c.ID] {
					return fmt.Sprintf("message %d (%s): duplicate tool call id %s", i, m.ID, c.ID)
				}
				open[c.ID] = true
				order = append(order, c.ID)
			}
		case *contract.ToolResultMessage:
			if !open[m.ToolCallID] {
				if answered[m.ToolCallID] {
					return fmt.Sprintf("message %d (%s): second result for tool call %s", i, m.ID, m.ToolCallID)
				}
				return fmt.Sprintf("message %d (%s): result for unknown tool call %s", i, m.ID, m.ToolCallID)
			}
			open[m.ToolCallID] = false
			answered[m.ToolCallID] = true
		}
	}
	for _, id := range order {
		if open[id] {
			return fmt.Sprintf("end of conversation: tool call %s was never answered", id)
		}
	}
	return ""
}

// AssertConsistent fails t if CheckConsistent finds a problem.
func AssertConsistent(t testing.TB, messages contract.Messages) {
	t.Helper()
	if problem := CheckConsistent(messages); problem != "" {
		t.Errorf("inconsistent conversation: %s", problem)
	}
}
