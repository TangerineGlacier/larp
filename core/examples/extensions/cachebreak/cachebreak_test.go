package cachebreak_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/examples/extensions/cachebreak"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/session"
	"github.com/sreevatsansridhar/larp/core/tool"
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
		System: []contract.SystemPart{{ID: "base", Text: "You are helpful."}, {ID: "env", Text: "cwd: /r"}},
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
		if req.System[0].Cache != nil || !ok(req.System[1].Cache) {
			t.Errorf("request %d system hints %+v %+v", i, req.System[0].Cache, req.System[1].Cache)
		}
		if req.Tools[0].Cache != nil || !ok(req.Tools[1].Cache) {
			t.Errorf("request %d tool hints", i)
		}
	}
	// The newest message's last block is marked: the prompt, then the tool result.
	first := m.Requests()[0].Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock)
	second := m.Requests()[1].Messages
	last := second[len(second)-1].(*contract.ToolResultMessage).Content[0].(*contract.TextBlock)
	if !ok(first.Cache) || !ok(last.Cache) || second[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Cache != nil {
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
	if len(req.System) != 0 || len(req.Tools) != 0 || req.Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Cache != nil {
		t.Errorf("request %+v", req)
	}
}
