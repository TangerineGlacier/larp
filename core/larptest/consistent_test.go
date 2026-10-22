package larptest

import (
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func asst(id string, calls ...string) *contract.AssistantMessage {
	m := &contract.AssistantMessage{ID: id}
	for _, c := range calls {
		m.Content = append(m.Content, &contract.ToolCallBlock{ID: c, Name: "t"})
	}
	return m
}

func result(id, call string) *contract.ToolResultMessage {
	return &contract.ToolResultMessage{ID: id, ToolCallID: call}
}

func TestCheckConsistent(t *testing.T) {
	u := &contract.UserMessage{ID: "u"}
	tests := []struct {
		name string
		msgs contract.Messages
		want string
	}{
		{"empty", nil, ""},
		{"text only", contract.Messages{u, asst("a1")}, ""},
		{"answered", contract.Messages{u, asst("a1", "c1", "c2"), result("r1", "c1"), result("r2", "c2"), asst("a2")}, ""},
		{"answered out of order is fine", contract.Messages{asst("a1", "c1", "c2"), result("r2", "c2"), result("r1", "c1")}, ""},
		{"unanswered at end", contract.Messages{u, asst("a1", "c1")}, "c1 was never answered"},
		{"unanswered before next", contract.Messages{asst("a1", "c1", "c2"), result("r1", "c1"), asst("a2")}, "c2 was never answered"},
		{"unknown call", contract.Messages{asst("a1"), result("r1", "zz")}, "unknown tool call zz"},
		{"double answer", contract.Messages{asst("a1", "c1"), result("r1", "c1"), result("r2", "c1")}, "second result for tool call c1"},
		{"late answer", contract.Messages{asst("a1", "c1"), result("r1", "c1"), asst("a2"), result("r2", "c1")}, "second result"},
		{"duplicate call id", contract.Messages{asst("a1", "c1", "c1")}, "duplicate tool call id c1"},
		{"reused call id", contract.Messages{asst("a1", "c1"), result("r", "c1"), asst("a2", "c1")}, "duplicate tool call id c1"},
	}
	for _, tt := range tests {
		got := CheckConsistent(tt.msgs)
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestAssertConsistent(t *testing.T) {
	ft := &fakeTB{TB: t}
	AssertConsistent(ft, contract.Messages{asst("a1", "c1")})
	if !ft.failed {
		t.Error("AssertConsistent did not fail")
	}
	ok := &fakeTB{TB: t}
	AssertConsistent(ok, contract.Messages{asst("a1")})
	if ok.failed {
		t.Error("AssertConsistent failed a consistent conversation")
	}
}
