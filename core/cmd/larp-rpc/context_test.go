package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/internal/routeeval"
)

// TestContextEvalOverRPC runs a long task of the context eval (CORE-112) through larp-rpc without
// a key: a scripted model answers five prompts in one session, writing the reference solution at
// the first. It proves the harness sends the prompts in turn, passes the task, and reads the
// context measures: the prompt of each call, the cache tokens, and a compaction forced by a
// setup's settings overlay.
func TestContextEvalOverRPC(t *testing.T) {
	tasks, err := routeeval.LoadTasks("../../internal/routeeval/testdata/longtasks")
	if err != nil {
		t.Fatal(err)
	}
	var task routeeval.Task
	for _, tk := range tasks {
		if tk.Name == "inventory" {
			task = tk
		}
	}
	sol := "../../internal/routeeval/testdata/longsolutions/inventory/"
	var reads, writes []map[string]any
	for _, f := range []string{"inventory/item.go", "inventory/store.go", "report/report.go"} {
		data, err := os.ReadFile(sol + f)
		if err != nil {
			t.Fatal(err)
		}
		reads = append(reads, map[string]any{"name": "read", "args": map[string]string{"path": f}})
		writes = append(writes, map[string]any{"name": "write", "args": map[string]string{"path": f, "content": string(data)}})
	}
	usage := func(input, read int64) map[string]int64 {
		return map[string]int64{"input": input, "cacheRead": read, "output": 50}
	}
	turns := []map[string]any{
		{"toolCalls": reads, "usage": usage(1200, 0)}, // a file is read before it is overwritten
		{"toolCalls": writes, "usage": usage(1500, 1200)},
		{"text": "Fixed and implemented.", "usage": usage(300, 1500)},
	}
	for i := 0; i < 4; i++ { // prompts 2 to 5: the context grows past the limit below
		turns = append(turns, map[string]any{"text": "Done.", "usage": usage(400, 1800+int64(i)*1100)})
	}
	script, _ := json.Marshal(map[string]any{
		"model": map[string]any{"provider": "mock", "id": "mock-1", "contextWindow": 7500, "maxTokens": 1000},
		"turns": turns,
	})
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, script, 0o600); err != nil {
		t.Fatal(err)
	}
	results, err := routeeval.Run(context.Background(), routeeval.Setup{
		Configs: []routeeval.Config{{
			Name: "scripted", Args: []string{"--mock", path},
			// A limit of 7500 - 3500 = 4000 tokens: the session compacts once it passes it. The tools'
			// schemas alone take about 2,400 tokens since background jobs and subagents (TUI-012).
			Settings: json.RawMessage(`{"compaction":{"reserveTokens":3500,"keepRecentTokens":200}}`),
		}},
		Tasks: []routeeval.Task{task}, Serve: rpcServe, WorkDir: t.TempDir(), MaxTurns: 4,
		CheckEnv: []string{"GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GOPROXY=off"},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := results[0]
	t.Logf("%+v", r)
	if !r.Passed || r.Runs != 5 || r.Turns != 7 || r.Error != "" || r.ToolErrors != 0 {
		t.Fatalf("passed %v, runs %d, turns %d, tool errors %d, error %q; want a pass in 5 runs and 7 turns", r.Passed, r.Runs, r.Turns, r.ToolErrors, r.Error)
	}
	if len(r.ContextTokens) != 7 || r.ContextTokens[0] != 1200 || r.ContextTokens[2] != 1800 {
		t.Errorf("context per call %v", r.ContextTokens)
	}
	if want := []int{0, 3, 4, 5, 6}; !slices.Equal(r.RunStarts, want) {
		t.Errorf("run starts %v, want %v", r.RunStarts, want)
	}
	if r.CacheReadTokens != 1200+1500+1800+2900+4000+5100 || r.HitRatio() <= 0 {
		t.Errorf("cache read %d, hit ratio %.2f", r.CacheReadTokens, r.HitRatio())
	}
	if r.Compactions["threshold"] == 0 {
		t.Errorf("no compaction: %v (failed %d)", r.Compactions, r.CompactionsFailed)
	}
}

// ContextConfigs are the context eval's setups (CORE-112) for a model: the same compaction limit
// (reserveTokens below the model's window) in each, and the evict and compact hooks off or on.
// The hooks ask the decision backend named "decider". "evict eager" is eviction with lower counts
// (EagerEviction): on small repositories the defaults rarely find enough old output to act.
func ContextConfigs(model string, reserveTokens int) []routeeval.Config {
	settings := json.RawMessage(fmt.Sprintf(`{"compaction":{"enabled":true,"reserveTokens":%d}}`, reserveTokens))
	evict := `"evict":{"mode":"on","tiers":["decider"]}`
	compact := `"compact":{"mode":"on","tiers":["decider"]}`
	hooks := func(h ...string) json.RawMessage {
		if len(h) == 0 {
			return nil
		}
		return json.RawMessage(`{"hooks":{` + strings.Join(h, ",") + `}}`)
	}
	return []routeeval.Config{
		{Name: "baseline", Model: model, Settings: settings},
		{Name: "evict", Model: model, Settings: settings, Hooks: hooks(evict)},
		{Name: "compact", Model: model, Settings: settings, Hooks: hooks(compact)},
		{Name: "both", Model: model, Settings: settings, Hooks: hooks(evict, compact)},
		{Name: "evict eager", Model: model, Hooks: hooks(evict), Settings: json.RawMessage(fmt.Sprintf(
			`{"compaction":{"enabled":true,"reserveTokens":%d},"eviction":%s}`, reserveTokens, EagerEviction))},
	}
}

// EagerEviction are the eviction counts of the "evict eager" setup: smaller results count, a
// smaller batch is worth it, and the hook looks more often.
const EagerEviction = `{"keepRecentTurns":4,"everyTurns":3,"minItemTokens":100,"minSavedTokens":600}`

// The context eval's setups are valid: each hooks file parses with the evict and compact hooks in
// the right modes, and the settings overlay sets the compaction limit.
func TestContextConfigs(t *testing.T) {
	cs := ContextConfigs("openrouter/deepseek/deepseek-v4.1-flash", 1000)
	want := map[string][2]policy.Mode{"baseline": {"", ""}, "evict": {policy.ModeOn, ""}, "compact": {"", policy.ModeOn}, "both": {policy.ModeOn, policy.ModeOn}, "evict eager": {policy.ModeOn, ""}}
	if len(cs) != len(want) {
		t.Fatalf("%d setups", len(cs))
	}
	for _, c := range cs {
		var s struct {
			Compaction struct{ ReserveTokens int }  `json:"compaction"`
			Eviction   *compaction.EvictionSettings `json:"eviction"`
		}
		if err := json.Unmarshal(c.Settings, &s); err != nil || s.Compaction.ReserveTokens != 1000 {
			t.Errorf("%s: settings %s (%v)", c.Name, c.Settings, err)
		}
		if eager := c.Name == "evict eager"; eager != (s.Eviction != nil) || (eager && s.Eviction.MinSavedTokens != 600) {
			t.Errorf("%s: eviction %+v", c.Name, s.Eviction)
		}
		var got [2]policy.Mode
		if len(c.Hooks) > 0 {
			p, err := policy.Parse("hooks.json", c.Hooks, []string{"decider"})
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			got = [2]policy.Mode{p.Hooks[policy.HookEvict].Mode, p.Hooks[policy.HookCompact].Mode}
		}
		if got != want[c.Name] {
			t.Errorf("%s: evict and compact modes %v, want %v", c.Name, got, want[c.Name])
		}
	}
}
