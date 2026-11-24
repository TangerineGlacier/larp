package cache_test

import (
	"math"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/contract"
)

// Prices in US dollars per million tokens: the shape of Anthropic's (a write costs more than an
// input token, a read much less).
var prices = contract.ModelPricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3.75}

const model = "claude-x"

// call is one assistant message with the usage of a provider call; ms is its request time.
func call(ms int64, in, read, write int64) *contract.AssistantMessage {
	return callOn("anthropic", model, ms, in, read, write)
}

func callOn(provider, id string, ms, in, read, write int64) *contract.AssistantMessage {
	u := contract.Usage{InputTokens: in, CacheReadTokens: read, CacheWriteTokens: write}
	c := prices.Cost(u)
	u.Cost = &c
	return &contract.AssistantMessage{Provider: provider, Model: id, Timestamp: ms, Usage: &u}
}

func price(provider, id string) float64 {
	if provider == "anthropic" && id == model {
		return prices.CacheReadPerMTok / 1e6
	}
	return 0
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// CORE-114: a port of pi's detectMiss: what is counted and what is not.
func TestDetectorCountsOnlyRealMisses(t *testing.T) {
	var d cache.Detector
	// The first call has nothing before it, however cold it is.
	if m := d.Observe(call(0, 500, 0, 9500), price); m != nil {
		t.Errorf("first call: %+v", m)
	}
	// A warm call: 9500 of 10000 read. The 500 missed are under the noise floor.
	if m := d.Observe(call(1000, 500, 9500, 0), price); m != nil {
		t.Errorf("noise: %+v", m)
	}
	// The prefix was lost: 10000 sent last time, 4000 read now, 6000 billed again, 5000 of them
	// as cache writes. The cost is what they cost over the read price.
	m := d.Observe(call(7*60_000, 1000, 4000, 5000), price)
	if m == nil || m.MissedTokens != 6000 || m.IdleMs != 7*60_000-1000 || m.ModelChanged {
		t.Fatalf("miss %+v", m)
	}
	paid := (1000*3 + 5000*3.75) / 1e6 / 6000.0 // dollars per token actually paid
	if want := 6000 * (paid - 0.3/1e6); !near(m.MissedCost, want) {
		t.Errorf("cost %v, want %v", m.MissedCost, want)
	}
	if time.Duration(m.IdleMs)*time.Millisecond <= cache.DefaultTTL {
		t.Errorf("idle %d ms is not past the TTL", m.IdleMs)
	}
}

// A prompt that shrank cannot miss more than it contains; one that grew misses only what was
// there before.
func TestDetectorBoundsAMissByBothPrompts(t *testing.T) {
	var d cache.Detector
	d.Observe(call(0, 0, 0, 20000), price)
	// 5000 sent, none read: only 5000 of the old 20000 could have been read.
	if m := d.Observe(call(1, 5000, 0, 0), price); m == nil || m.MissedTokens != 5000 {
		t.Errorf("shrunk: %+v", m)
	}
	d.Reset()
	d.Observe(call(0, 0, 0, 3000), price)
	// 30000 sent, 1000 read: of the 3000 before, 2000 were billed again.
	if m := d.Observe(call(1, 29000, 1000, 0), price); m == nil || m.MissedTokens != 2000 {
		t.Errorf("grown: %+v", m)
	}
}

func TestDetectorModelChange(t *testing.T) {
	var d cache.Detector
	d.Observe(call(0, 0, 0, 10000), price)
	// Another model has its own cache: the whole prompt is billed again, and it is counted.
	m := d.Observe(callOn("anthropic", "claude-y", 1, 10000, 0, 0), price)
	if m == nil || m.MissedTokens != 10000 || !m.ModelChanged {
		t.Errorf("%+v", m)
	}
}

// A provider that never reports cache activity has no misses: its zeros mean nothing. One that
// reports reads only does, once it has reported a read.
func TestDetectorProvidersThatDoNotReportCaching(t *testing.T) {
	var d cache.Detector
	for i := int64(0); i < 4; i++ {
		if m := d.Observe(call(i, 8000, 0, 0), price); m != nil {
			t.Fatalf("call %d: %+v", i, m)
		}
	}
	d.Reset()
	d.Observe(call(0, 1000, 7000, 0), price) // reported a read (writes are not reported)
	m := d.Observe(call(1, 8000, 0, 0), price)
	if m == nil || m.MissedTokens != 8000 {
		t.Fatalf("total miss on a read-only provider: %+v", m)
	}
	// With no read in this message, the read price comes from the model: 8000 tokens at (3-0.3)/M.
	if want := 8000 * (3 - 0.3) / 1e6; !near(m.MissedCost, want) {
		t.Errorf("cost %v, want %v", m.MissedCost, want)
	}
	// With no read price the read rate counts as 0, as in pi: the whole paid rate is the cost.
	var e cache.Detector
	e.Observe(call(0, 1000, 7000, 0), nil)
	if m := e.Observe(call(1, 8000, 0, 0), nil); m == nil || !near(m.MissedCost, 8000*3/1e6) {
		t.Errorf("no read price: %+v", m)
	}
	// With no cost on the messages either (a model without pricing) the cost is 0, not wrong.
	free := func(ms, in, read, write int64) *contract.AssistantMessage {
		m := call(ms, in, read, write)
		m.Usage.Cost = nil
		return m
	}
	var f cache.Detector
	f.Observe(free(0, 1000, 7000, 0), nil)
	if m := f.Observe(free(1, 8000, 0, 0), nil); m == nil || m.MissedTokens != 8000 || m.MissedCost != 0 {
		t.Errorf("no prices: %+v", m)
	}
}

func TestDetectorResetFailuresAndWarming(t *testing.T) {
	var d cache.Detector
	d.Observe(call(0, 0, 0, 10000), price)
	// A failed call sent nothing: no miss, and the previous request still stands.
	if m := d.Observe(&contract.AssistantMessage{Usage: &contract.Usage{}}, price); m != nil {
		t.Errorf("failed call: %+v", m)
	}
	if m := d.Observe(&contract.AssistantMessage{}, price); m != nil { // no usage at all
		t.Errorf("no usage: %+v", m)
	}
	if m := d.Observe(call(2, 10000, 0, 0), price); m == nil || m.MissedTokens != 10000 {
		t.Errorf("after a failure: %+v", m)
	}
	// After a reset (a compaction) the next call is new content.
	d.Reset()
	if m := d.Observe(call(3, 10000, 0, 0), price); m != nil {
		t.Errorf("after reset: %+v", m)
	}
	// A cache warm-up is the request the next call is compared with.
	var w cache.Detector
	w.Warm("anthropic", model, 0, contract.Usage{CacheWriteTokens: 9000, InputTokens: 100})
	if m := w.Observe(call(5, 9100, 0, 0), price); m == nil || m.MissedTokens != 9100 {
		t.Errorf("after a warm-up: %+v", m)
	}
}

// Waste totals the misses of a session, and the entries that change the context on purpose
// start the count over, as pi's scan does for compactions and branch summaries.
func TestWasteOverSessionEntries(t *testing.T) {
	msg := func(m *contract.AssistantMessage) contract.SessionEntry { return &contract.MessageEntry{Message: m} }
	entries := []contract.SessionEntry{
		msg(call(0, 0, 0, 10000)),
		msg(call(1, 10000, 0, 0)), // miss: 10000 billed again
		&contract.CompactionEntry{},
		msg(call(2, 0, 0, 10000)),    // new content after the compaction
		msg(call(3, 0, 10000, 0)),    // a full hit
		&contract.ContextEditEntry{}, // an eviction: the prefix changed on purpose
		msg(call(4, 0, 0, 6000)),
		msg(call(5, 6000, 0, 0)), // miss: 6000
		&contract.BranchSummaryEntry{},
		msg(call(6, 0, 0, 6000)),
		&contract.BranchEntry{},
		msg(call(7, 6000, 0, 0)), // the branch changed the prompt: not a miss
		// A summarization call is not a request the next call is compared with.
		&contract.UsageEntry{Kind: "compaction", Usage: contract.Usage{InputTokens: 99999}},
	}
	w := cache.Waste(entries, price)
	if w.MissCount != 2 || w.MissedTokens != 16000 || w.MissedCost <= 0 {
		t.Errorf("waste %+v", w)
	}
	if w := cache.Waste(nil, price); w != (contract.CacheWaste{}) {
		t.Errorf("empty: %+v", w)
	}
	// A warm-up entry is the request the next message is compared with.
	warm := []contract.SessionEntry{
		&contract.UsageEntry{Kind: "cache_warm", Provider: "anthropic", Model: model, Usage: contract.Usage{CacheWriteTokens: 9000}},
		msg(call(1, 9000, 0, 0)),
	}
	if w := cache.Waste(warm, price); w.MissCount != 1 || w.MissedTokens != 9000 {
		t.Errorf("warm: %+v", w)
	}
}

func TestReadPrice(t *testing.T) {
	info := contract.ModelInfo{Provider: "anthropic", ID: model, Pricing: &prices}
	lookup := func(p, id string) (contract.ModelInfo, bool) { return info, p == info.Provider && id == info.ID }
	if got := cache.ReadPrice(lookup)("anthropic", model); !near(got, 0.3/1e6) {
		t.Errorf("price %v", got)
	}
	if cache.ReadPrice(lookup)("openai", "gpt") != 0 || cache.ReadPrice(nil)("anthropic", model) != 0 {
		t.Error("unknown model priced")
	}
	info.Pricing = nil
	if cache.ReadPrice(lookup)("anthropic", model) != 0 {
		t.Error("model without pricing priced")
	}
}
