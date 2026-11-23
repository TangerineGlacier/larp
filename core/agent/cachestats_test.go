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
