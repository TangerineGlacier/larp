package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func intp(n int) *int { return &n }

// Messages as pi writes them (packages/coding-agent/src/core/messages.ts and a real session fixture).
func TestPiCodingAgentRolesDecode(t *testing.T) {
	cases := map[string]string{
		"bash":   `{"role":"bashExecution","command":"ls","output":"AGENTS.md\n","exitCode":0,"cancelled":false,"truncated":false,"timestamp":1765238302057}`,
		"custom": `{"role":"custom","customType":"x","content":"plain string","display":false,"timestamp":1}`,
		"branch": `{"role":"branchSummary","summary":"s","fromId":null,"timestamp":2}`,
		"comp":   `{"role":"compactionSummary","summary":"s","tokensBefore":10,"timestamp":3}`,
	}
	for name, in := range cases {
		m, err := UnmarshalMessage([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		out, _ := json.Marshal(m)
		if again, err := UnmarshalMessage(out); err != nil {
			t.Errorf("%s: own output does not decode: %v", name, err)
		} else if b, _ := json.Marshal(again); string(b) != string(out) {
			t.Errorf("%s: encoding is not stable\n%s\n%s", name, out, b)
		}
	}
	m, _ := UnmarshalMessage([]byte(cases["custom"]))
	if cm := m.(*CustomMessage); cm.Content.Text() != "plain string" || cm.Display {
		t.Errorf("custom with string content: %+v", cm)
	}
	m, _ = UnmarshalMessage([]byte(cases["branch"]))
	if bm := m.(*BranchSummaryMessage); bm.FromID != nil {
		t.Errorf("null fromId decoded as %v", *bm.FromID)
	}
	if out, _ := json.Marshal(&BranchSummaryMessage{Summary: "s"}); !strings.Contains(string(out), `"fromId":null`) {
		t.Errorf("nil FromID encodes as %s", out)
	}
	m, _ = UnmarshalMessage([]byte(cases["bash"]))
	if bm := m.(*BashExecutionMessage); bm.ExitCode == nil || *bm.ExitCode != 0 || bm.Role() != RoleBashExecution {
		t.Errorf("bash: %+v", bm)
	}
	if _, err := UnmarshalMessage([]byte(`{"role":"custom","customType":"x","content":[{"type":"toolCall","id":"c","name":"n","arguments":{}}],"display":true,"timestamp":1}`)); err == nil {
		t.Error("a custom message accepted a tool call")
	}
}

// The wording is pi's, character for character (bashExecutionToText and the summary prefixes).
func TestLLMConversionMatchesPi(t *testing.T) {
	text := func(m Message) string {
		um, ok := LLMMessage(m).(*UserMessage)
		if !ok {
			t.Fatalf("%T did not convert to a user message", m)
		}
		return um.Content.Text()
	}
	tests := []struct {
		name string
		m    Message
		want string
	}{
		{
			"compaction", &CompactionSummaryMessage{Summary: "S", Timestamp: 5},
			"The conversation history before this point was compacted into the following summary:\n\n<summary>\nS\n</summary>",
		},
		{
			"branch", &BranchSummaryMessage{Summary: "S"},
			"The following is a summary of a branch that this conversation came back from:\n\n<summary>\nS</summary>",
		},
		{"bash ok", &BashExecutionMessage{Command: "ls", Output: "a\nb", ExitCode: intp(0)}, "Ran `ls`\n```\na\nb\n```"},
		{"bash no output", &BashExecutionMessage{Command: "true", ExitCode: intp(0)}, "Ran `true`\n(no output)"},
		{"bash failed", &BashExecutionMessage{Command: "false", ExitCode: intp(2)}, "Ran `false`\n(no output)\n\nCommand exited with code 2"},
		{"bash cancelled", &BashExecutionMessage{Command: "sleep 9", Output: "x", Cancelled: true, ExitCode: intp(1)}, "Ran `sleep 9`\n```\nx\n```\n\n(command cancelled)"},
		{
			"bash truncated", &BashExecutionMessage{Command: "big", Output: "x", Truncated: true, FullOutputPath: "/tmp/f", ExitCode: intp(0)},
			"Ran `big`\n```\nx\n```\n\n[Output truncated. Full output: /tmp/f]",
		},
		{"bash truncated without a path", &BashExecutionMessage{Command: "big", Output: "x", Truncated: true}, "Ran `big`\n```\nx\n```"},
		{"custom", &CustomMessage{CustomType: "n", Content: Blocks{&TextBlock{Text: "hello"}}}, "hello"},
	}
	for _, tt := range tests {
		if got := text(tt.m); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
	if LLMMessage(&BashExecutionMessage{Command: "secret", ExcludeFromContext: true}) != nil {
		t.Error("an excluded bash execution was sent to the model")
	}
	// Timestamp and id survive; the standard roles pass through untouched.
	um := LLMMessage(&CompactionSummaryMessage{ID: "cs", Summary: "S", Timestamp: 5}).(*UserMessage)
	if um.ID != "cs" || um.Timestamp != 5 {
		t.Errorf("converted %+v", um)
	}
	u, a, tr, s := &UserMessage{}, &AssistantMessage{}, &ToolResultMessage{}, &SystemMessage{}
	for _, m := range []Message{u, a, tr, s} {
		if LLMMessage(m) != m {
			t.Errorf("%T was changed", m)
		}
	}
	in := Messages{u, &BashExecutionMessage{Command: "x", ExcludeFromContext: true}, &CustomMessage{Content: Blocks{&TextBlock{Text: "c"}}}, a}
	out := LLMMessages(in)
	if len(out) != 3 || out[0] != Message(u) || out[2] != Message(a) {
		t.Errorf("LLMMessages kept %d", len(out))
	}
	for _, m := range out {
		switch m.(type) {
		case *UserMessage, *AssistantMessage, *ToolResultMessage, *SystemMessage:
		default:
			t.Errorf("a provider would see %T", m)
		}
	}
}
