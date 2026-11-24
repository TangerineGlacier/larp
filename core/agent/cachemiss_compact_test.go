package agent

import (
	"context"
	"testing"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// CORE-114: a compaction changes the prompt on purpose, so the call after it is new content, not a
// cache miss, even though it reads nothing of the previous call's cache.
func TestCompactionResetsCacheMissDetection(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	usage := func(in, write int64) contract.UsagePatch {
		return contract.UsagePatch{InputTokens: i64(in), OutputTokens: i64(5), CacheWriteTokens: i64(write)}
	}
	m := larptest.NewMockProvider(
		larptest.Turn().Text("one").UsagePatch(usage(0, 8000)).Build(),
		larptest.Turn().Text("two").UsagePatch(usage(0, 8000)).Build(),
		larptest.Turn().Text("three").UsagePatch(usage(8000, 0)).Build(), // after the compaction
	)
	a := compactAgent(t, m, newSession(t), func(o *Options) { o.Compaction = &compaction.Settings{KeepRecentTokens: 50} })
	run(t, a, big(300))
	run(t, a, big(300))
	r, err := a.Compact(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, res := wait(t, r); !res.Compacted {
		t.Fatalf("not compacted: %+v", res)
	}
	r, err = a.PromptText(context.Background(), "again")
	if err != nil {
		t.Fatal(err)
	}
	events, _ := wait(t, r)
	var seen bool
	for _, e := range events {
		if u, ok := e.(*contract.UsageReport); ok {
			seen = true
			if u.CacheMiss != nil {
				t.Errorf("a miss right after a compaction: %+v", u.CacheMiss)
			}
		}
	}
	if !seen {
		t.Error("no usage event")
	}
}
