package cachebreak_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/examples/extensions/cachebreak"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func tools(t *testing.T) contract.ToolRegistry {
	t.Helper()
	schema := json.RawMessage(`{"type":"object"}`)
	noop := func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("ok"), nil
	}
	reg, err := tool.NewRegistry(
		tool.New(contract.ToolSpec{Name: "a", Description: "A.", InputSchema: schema}, noop),
		tool.New(contract.ToolSpec{Name: "b", Description: "B.", InputSchema: schema}, noop),
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestBreakpointsReachTheProvider(t *testing.T) {
	sess, err := session.NewMemory(session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	if err != nil {
		t.Fatal(err)
	}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("a", `{}`).Build(), larptest.Turn().Text("done").Build())
	ext := &cachebreak.Breakpoints{TTL: "1h", Messages: true}
	a, err := agent.New(agent.Options{
		Provider: m, Tools: tools(t), Session: sess, Extensions: []contract.Extension{ext},
		System: []contract.Section{{Name: "base", Text: "You are helpful."}, {Name: "env", Text: "cwd: /r"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "go")
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	ok := func(h *contract.CacheHint) bool { return h != nil && h.Breakpoint && h.TTL == "1h" }
	for i, req := range m.Requests() {
		sm := contract.InitialSystemMessage(req.Messages)
		if sm == nil || len(sm.Sections) != 2 || len(sm.ToolsAdded) != 2 {
			t.Fatalf("request %d: leading system message %+v", i, sm)
		}
		if sm.Sections[0].Cache != nil || !ok(sm.Sections[1].Cache) {
			t.Errorf("request %d section hints %+v %+v", i, sm.Sections[0].Cache, sm.Sections[1].Cache)
		}
		if sm.ToolsAdded[0].Cache != nil || !ok(sm.ToolsAdded[1].Cache) {
			t.Errorf("request %d tool hints", i)
		}
	}
	// The newest message's last block is marked: the prompt, then the tool result.
	first := m.Requests()[0].Messages[1].(*contract.UserMessage).Content[0].(*contract.TextBlock) // [0] is the system message
	second := m.Requests()[1].Messages
	last := second[len(second)-1].(*contract.ToolResultMessage).Content[0].(*contract.TextBlock)
	if !ok(first.Cache) || !ok(last.Cache) || second[1].(*contract.UserMessage).Content[0].(*contract.TextBlock).Cache != nil {
		t.Error("message breakpoints not on the newest message only")
	}
	// Nothing leaks into agent state or the session file.
	state, _ := json.Marshal(a.Messages())
	var file strings.Builder
	for _, e := range sess.Entries() {
		b, _ := json.Marshal(e)
		file.Write(b)
	}
	if strings.Contains(string(state), "cacheHint") || strings.Contains(file.String(), "cacheHint") {
		t.Error("cache hints leaked into the conversation or the session")
	}
}

func TestBreakpointsWithoutMessagesAndEmptyRequest(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	ext := &cachebreak.Breakpoints{}
	if ext.Name() != "cachebreak" {
		t.Fatal(ext.Name())
	}
	a, _ := agent.New(agent.Options{Provider: m, Extensions: []contract.Extension{ext}})
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "go")
	r.Wait()
	req := m.Requests()[0]
	if len(req.Messages) != 1 || len(req.Tools()) != 0 || req.SystemPrompt() != "" ||
		req.Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Cache != nil {
		t.Errorf("request %+v", req)
	}
}
