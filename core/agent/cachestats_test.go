package agent_test

import (
	"context"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// CORE-114: each usage event carries the call's cache statistics and the run's, and agent_end the
// run's, computed from the scripted usage.
func TestUsageEventsCarryCacheStats(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{}`).UsagePatch(contract.UsagePatch{InputTokens: i64(100), OutputTokens: i64(10), CacheWriteTokens: i64(900)}).Build(),
		larptest.Turn().Text("done").UsagePatch(contract.UsagePatch{InputTokens: i64(100), OutputTokens: i64(10), CacheReadTokens: i64(900)}).Build(),
	)
	a, err := agent.New(agent.Options{Provider: p, CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var usages []*contract.UsageReport
	var end *contract.AgentEnd
	for e := range r.Events() {
		switch e := e.(type) {
		case *contract.UsageReport:
			usages = append(usages, e)
		case *contract.AgentEnd:
			end = e
		}
	}
	r.Wait()
	if len(usages) != 2 || end == nil {
		t.Fatalf("%d usage events, agent_end %v", len(usages), end)
	}
	want := []struct{ turn, cum contract.CacheStats }{
		{contract.CacheStats{PromptTokens: 1000, WriteTokens: 900}, contract.CacheStats{PromptTokens: 1000, WriteTokens: 900}},
		{contract.CacheStats{PromptTokens: 1000, ReadTokens: 900, HitRatio: 0.9}, contract.CacheStats{PromptTokens: 2000, ReadTokens: 900, WriteTokens: 900, HitRatio: 0.45}},
	}
	for i, u := range usages {
		if u.Cache == nil || u.CumulativeCache == nil || *u.Cache != want[i].turn || *u.CumulativeCache != want[i].cum {
			t.Errorf("usage %d: cache %+v, cumulative %+v", i, u.Cache, u.CumulativeCache)
		}
	}
	if end.Cache == nil || *end.Cache != want[1].cum {
		t.Errorf("agent_end cache %+v", end.Cache)
	}
}

// A run whose provider reports no usage has no cache statistics at all.
func TestNoUsageNoCacheStats(t *testing.T) {
	a, err := agent.New(agent.Options{Provider: larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "go")
	for e := range r.Events() {
		if end, ok := e.(*contract.AgentEnd); ok && end.Cache != nil {
			t.Errorf("agent_end cache %+v with no usage", end.Cache)
		}
	}
	r.Wait()
}

// CORE-114: a call that re-bills the previous call's prompt reports the miss on its usage event, the
// run's agent_end totals them, and a compaction in between starts the comparison over.
func TestUsageEventsReportCacheMisses(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	usage := func(in, read, write int64) contract.UsagePatch {
		return contract.UsagePatch{InputTokens: i64(in), OutputTokens: i64(5), CacheReadTokens: i64(read), CacheWriteTokens: i64(write)}
	}
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{}`).UsagePatch(usage(0, 0, 8000)).Build(),
		larptest.Turn().ToolCall("ls", `{}`).UsagePatch(usage(0, 8000, 100)).Build(), // a hit
		larptest.Turn().ToolCall("ls", `{}`).UsagePatch(usage(8100, 0, 0)).Build(),   // the cache is gone
		larptest.Turn().Text("done").UsagePatch(usage(100, 8000, 0)).Build(),         // and back
	)
	a, err := agent.New(agent.Options{Provider: p, CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var misses []*contract.CacheMiss
	var end *contract.AgentEnd
	for e := range r.Events() {
		switch e := e.(type) {
		case *contract.UsageReport:
			misses = append(misses, e.CacheMiss)
		case *contract.AgentEnd:
			end = e
		}
	}
	r.Wait()
	if len(misses) != 4 || misses[0] != nil || misses[1] != nil || misses[3] != nil {
		t.Fatalf("misses %+v", misses)
	}
	if m := misses[2]; m == nil || m.MissedTokens != 8100 || m.ModelChanged {
		t.Errorf("third call %+v", m)
	}
	if end == nil || end.CacheWaste == nil || end.CacheWaste.MissCount != 1 || end.CacheWaste.MissedTokens != 8100 {
		t.Errorf("agent_end waste %+v", end)
	}
}

// A total miss on a model other than the agent's (a request the route hook sent elsewhere) is priced
// at that model's cache-read price from the catalog, not as if reading were free.
func TestCacheMissOnAnotherModelUsesTheCatalog(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	usage := func(in, read int64) contract.UsagePatch {
		return contract.UsagePatch{InputTokens: i64(in), OutputTokens: i64(5), CacheReadTokens: i64(read)}
	}
	info := larptest.DefaultModel
	info.Provider, info.ID = "anthropic", "not-in-the-catalog"
	info.Pricing = &contract.ModelPricing{InputPerMTok: 8, CacheReadPerMTok: 4}
	// claude-fable-5-2's catalog cache-read price is $0.20 per million tokens.
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{}`).UsagePatch(usage(100, 8000)).Build(),
		larptest.Turn().Model("claude-fable-5-2").Text("done").UsagePatch(usage(8100, 0)).Build(),
	).WithInfo(info)
	a, err := agent.New(agent.Options{Provider: p, CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var miss *contract.CacheMiss
	for e := range r.Events() {
		if u, ok := e.(*contract.UsageReport); ok && u.CacheMiss != nil {
			miss = u.CacheMiss
		}
	}
	r.Wait()
	if miss == nil || miss.MissedTokens != 8100 {
		t.Fatalf("miss %+v", miss)
	}
	if want := 8100 * (8 - 0.2) / 1e6; miss.MissedCost < want-1e-9 || miss.MissedCost > want+1e-9 {
		t.Errorf("missed cost %v, want %v", miss.MissedCost, want)
	}
}
