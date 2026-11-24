package bifrostx_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/bifrostx"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// cacheControlOf returns the cache_control of a decoded request item, or nil.
func cacheControlOf(item any) map[string]any {
	m, _ := item.(map[string]any)
	cc, _ := m["cache_control"].(map[string]any)
	return cc
}

// CORE-113: cache.Breakpoints, run by the agent, puts cache_control on the last system block, the last
// tool and the last block of the newest message of every request Anthropic receives, and nowhere else.
func TestBreakpointsReachAnthropic(t *testing.T) {
	f := newFakeAnthropic(t, func(n int, _ map[string]any) (int, []sse) {
		if n == 1 {
			return http.StatusOK, thinkingToolReply("Use the tool.", "sig-1", "toolu_1", "a", `{}`)
		}
		return http.StatusOK, textReply("done")
	})
	noop := func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("ok"), nil
	}
	schema := []byte(`{"type":"object"}`)
	reg, err := tool.NewRegistry(
		tool.New(contract.ToolSpec{Name: "a", Description: "A.", InputSchema: schema}, noop),
		tool.New(contract.ToolSpec{Name: "b", Description: "B.", InputSchema: schema}, noop),
	)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Options{
		Provider: open(t, client(t, f)), Tools: reg,
		System:     []contract.Section{{Name: "base", Text: "You are helpful."}, {Name: "env", Text: "cwd: /r"}},
		Extensions: []contract.Extension{&cache.Breakpoints{TTL: "1h", Messages: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	run, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res := run.Wait(); res.Reason != contract.EndCompleted {
		t.Fatalf("result %+v", res)
	}
	reqs := f.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, req := range reqs {
		isOneHour := func(item any) bool {
			cc := cacheControlOf(item)
			return cc != nil && cc["type"] == "ephemeral" && cc["ttl"] == "1h"
		}
		sys, _ := req["system"].([]any)
		if len(sys) != 2 || cacheControlOf(sys[0]) != nil || !isOneHour(sys[1]) {
			t.Errorf("request %d: system %v", i, sys)
		}
		tools, _ := req["tools"].([]any)
		if len(tools) != 2 || cacheControlOf(tools[0]) != nil || !isOneHour(tools[1]) {
			t.Errorf("request %d: tools %v", i, tools)
		}
		msgs := messagesOf(req)
		marked := 0
		for j, m := range msgs {
			for k, b := range blocksOf(m) {
				if cacheControlOf(b) == nil {
					continue
				}
				marked++
				if j != len(msgs)-1 || k != len(blocksOf(m))-1 || !isOneHour(b) {
					t.Errorf("request %d: message %d block %d is marked but is not the newest message's last block", i, j, k)
				}
			}
		}
		if marked != 1 {
			t.Errorf("request %d: %d message blocks marked, want 1 (%v)", i, marked, msgs)
		}
		// Anthropic accepts four breakpoints in one request; three are used.
	}
}

// CORE-113: a provider that does not cache never sees the hints: an OpenAI-compatible request
// carries no cache_control, and the reply is read as usual.
func TestBreakpointsAreIgnoredWhereUnsupported(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"id":"c","object":"chat.completion.chunk","model":"qwen","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
			`{"id":"c","object":"chat.completion.chunk","model":"qwen","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c := bifrostx.New(bifrostx.Config{Getenv: func(k string) string {
		if k == "OLLAMA_HOST" {
			return host
		}
		return ""
	}})
	defer c.Close()
	p, err := c.Open("ollama", "qwen")
	if err != nil {
		t.Fatal(err)
	}
	hint := &contract.CacheHint{Breakpoint: true, TTL: "1h"}
	req := &contract.Request{Messages: contract.Messages{
		&contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: "Be brief.", Cache: hint}}},
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hi", Cache: hint}}, Cache: hint},
	}}
	events := collect(t, p.Stream(context.Background(), req))
	if done, ok := events[len(events)-1].(*contract.StreamDone); !ok || done.StopReason != contract.StopEndTurn {
		t.Fatalf("events %v", types(events))
	}
	if body == "" || strings.Contains(body, "cache_control") {
		t.Errorf("request body %q", body)
	}
}

// Breakpoints reach OpenRouter as cache_control on the content blocks, which OpenRouter passes on
// to Anthropic models (CORE-112 runs Claude Haiku through it).
func TestBreakpointsReachOpenRouter(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"id":"c","object":"chat.completion.chunk","model":"anthropic/claude-haiku-5.5","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
			`{"id":"c","object":"chat.completion.chunk","model":"anthropic/claude-haiku-5.5","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := bifrostx.New(bifrostx.Config{
		BaseURLs: map[string]string{"openrouter": srv.URL},
		Getenv: func(k string) string {
			if k == "OPENROUTER_API_KEY" {
				return "test-key"
			}
			return ""
		},
	})
	defer c.Close()
	p, err := c.Open("openrouter", "anthropic/claude-haiku-5.5")
	if err != nil {
		t.Fatal(err)
	}
	hint := &contract.CacheHint{Breakpoint: true}
	req := &contract.Request{Messages: contract.Messages{
		&contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: "Be brief.", Cache: hint}}},
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hi", Cache: hint}}},
	}}
	collect(t, p.Stream(context.Background(), req))
	if n := strings.Count(body, `"cache_control"`); n != 2 {
		t.Errorf("%d cache_control markers in the request, want 2 (system, user):\n%s", n, body)
	}
}
