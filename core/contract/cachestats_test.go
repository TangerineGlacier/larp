package contract_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// CORE-114: the prompt is input + cache read + cache write, and the hit ratio is read over prompt.
func TestUsageCacheStats(t *testing.T) {
	cases := []struct {
		name  string
		usage contract.Usage
		want  *contract.CacheStats
	}{
		{"nothing sent", contract.Usage{OutputTokens: 5}, nil},
		{"no cache activity", contract.Usage{InputTokens: 100}, &contract.CacheStats{PromptTokens: 100}},
		{"cold write", contract.Usage{InputTokens: 20, CacheWriteTokens: 980}, &contract.CacheStats{PromptTokens: 1000, WriteTokens: 980}},
		{
			"mostly read",
			contract.Usage{InputTokens: 50, CacheReadTokens: 900, CacheWriteTokens: 50},
			&contract.CacheStats{PromptTokens: 1000, ReadTokens: 900, WriteTokens: 50, HitRatio: 0.9},
		},
		{"all read", contract.Usage{CacheReadTokens: 400}, &contract.CacheStats{PromptTokens: 400, ReadTokens: 400, HitRatio: 1}},
	}
	for _, c := range cases {
		got := c.usage.CacheStats()
		if (got == nil) != (c.want == nil) || (got != nil && (*got != *c.want)) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// The ratio of a total is over the whole, not the mean of the ratios: 0/100 and 900/1000 give
	// 900/1100, not 0.45.
	total := contract.Usage{InputTokens: 100}.Add(contract.Usage{InputTokens: 100, CacheReadTokens: 900})
	if got := total.CacheStats().HitRatio; math.Abs(got-900.0/1100.0) > 1e-9 {
		t.Errorf("total ratio %v", got)
	}
	b, err := json.Marshal(contract.CacheStats{PromptTokens: 10, ReadTokens: 5, HitRatio: 0.5})
	if err != nil || string(b) != `{"promptTokens":10,"readTokens":5,"writeTokens":0,"hitRatio":0.5}` {
		t.Errorf("json %s %v", b, err)
	}
}
