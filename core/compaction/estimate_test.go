package compaction

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

func text(role contract.Role, s string) contract.Message {
	switch role {
	case contract.RoleAssistant:
		return &contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: s}}}
	case contract.RoleToolResult:
		return &contract.ToolResultMessage{Content: contract.Blocks{&contract.TextBlock{Text: s}}}
	}
	return &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: s}}}
}

func TestMessageTokens(t *testing.T) {
	cases := []struct {
		m    contract.Message
		want int
	}{
		{text(contract.RoleUser, ""), 4},
		{text(contract.RoleUser, strings.Repeat("a", 400)), 104},
		{text(contract.RoleUser, "abc"), 5}, // rounds up
		{&contract.UserMessage{Content: contract.Blocks{&contract.ImageBlock{Data: strings.Repeat("A", 1<<20)}}}, 1604},
		{&contract.AssistantMessage{Content: contract.Blocks{&contract.ThinkingBlock{Thinking: "abcdefgh"}, &contract.ToolCallBlock{Name: "read", Args: json.RawMessage(`{"path":"a"}`)}}}, 4 + 2 + 1 + 3},
		{text(contract.RoleToolResult, strings.Repeat("x", 8)), 6},
	}
	for i, c := range cases {
		if got := MessageTokens(c.m); got != c.want {
			t.Errorf("case %d: %d, want %d", i, got, c.want)
		}
	}
}

func TestEstimateAnchorsOnReportedUsage(t *testing.T) {
	usage := &contract.Usage{InputTokens: 1000, CacheReadTokens: 500, CacheWriteTokens: 100, OutputTokens: 50}
	system := &contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: strings.Repeat("s", 4000)}}}
	req := &contract.Request{
		Messages: contract.Messages{
			system,
			text(contract.RoleUser, strings.Repeat("u", 4000)),
			&contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: "ok"}}, Usage: usage},
			text(contract.RoleToolResult, strings.Repeat("r", 400)),
		},
	}
	if got, want := Estimate(req), 1650+104; got != want {
		t.Errorf("anchored estimate %d, want %d", got, want)
	}
	// Without usage everything is estimated, system prompt and tools included.
	req.Messages[2].(*contract.AssistantMessage).Usage = nil
	system.ToolsAdded = []contract.ToolSpec{{Name: "read", Description: strings.Repeat("d", 40), InputSchema: json.RawMessage(`{"type":"object"}`)}}
	system.ToolsRemoved = []contract.ToolReference{{Name: "old"}}
	got := Estimate(req)
	want := (4 + 1000 + (1 + 10 + 5) + 1) + 1004 + 5 + 104
	if got != want {
		t.Errorf("unanchored estimate %d, want %d", got, want)
	}
	// More content never estimates smaller.
	bigger := *req
	bigger.Messages = append(append(contract.Messages(nil), req.Messages...), text(contract.RoleUser, "more"))
	if Estimate(&bigger) <= got {
		t.Error("estimate is not monotonic")
	}
}

func TestShouldCompact(t *testing.T) {
	model := contract.ModelInfo{ContextWindow: 200_000, MaxOutputTokens: 8_000}
	s := DefaultSettings
	if s.Limit(model) != 184_000 { // reserve = max(8k, 16k)
		t.Errorf("limit %d", s.Limit(model))
	}
	if ShouldCompact(183_999, model, s) || !ShouldCompact(184_000, model, s) {
		t.Error("threshold")
	}
	big := contract.ModelInfo{ContextWindow: 200_000, MaxOutputTokens: 64_000}
	if s.Limit(big) != 136_000 {
		t.Errorf("large output reserve: %d", s.Limit(big))
	}
	custom := Settings{Enabled: true, ReserveTokens: 50_000}
	if custom.Limit(model) != 150_000 {
		t.Errorf("custom reserve %d", custom.Limit(model))
	}
	if ShouldCompact(1_000_000, model, Settings{}) {
		t.Error("disabled settings compacted")
	}
	// A model that reports no window is compacted against the assumed one, not never.
	unknown := contract.ModelInfo{}
	if s.Window(unknown) != DefaultContextWindow || s.Limit(unknown) != DefaultContextWindow-16_000 {
		t.Errorf("unknown window: window %d, limit %d", s.Window(unknown), s.Limit(unknown))
	}
	if ShouldCompact(10, unknown, s) || !ShouldCompact(DefaultContextWindow, unknown, s) {
		t.Error("unknown context window: threshold")
	}
	set := Settings{Enabled: true, DefaultContextWindow: 32_000}
	if set.Window(unknown) != 32_000 || set.Window(model) != 200_000 || !ShouldCompact(16_000, unknown, set) {
		t.Errorf("defaultContextWindow: window %d, limit %d", set.Window(unknown), set.Limit(unknown))
	}
	if (Settings{ReserveTokens: 1 << 30}).Limit(model) != 0 {
		t.Error("limit must not go negative")
	}
	small := contract.ModelInfo{ContextWindow: 8_000, MaxOutputTokens: 1_000}
	if s.Limit(small) != 4_000 {
		t.Errorf("small window: limit %d, want half the window", s.Limit(small))
	}
	if s.KeepRecent() != 20_000 || (Settings{KeepRecentTokens: 5}).KeepRecent() != 5 {
		t.Error("KeepRecent")
	}
}
