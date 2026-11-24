package cache

import (
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultTTL is how long Anthropic keeps a cached prefix without a request that reads it. An idle
// gap longer than this is the likely cause of a miss.
const DefaultTTL = 5 * time.Minute

// NoiseFloorTokens is the size at or below which a miss is breakpoint-granularity noise.
const NoiseFloorTokens = 1024

// Detector finds cache misses (CORE-114), a port of pi's detectMiss and scan in cache-stats.ts. It
// is fed the provider calls of a session in order and says, for each, how much of the previous
// call's prompt was billed again instead of read from the cache. Its zero value is ready to use and
// it is safe for concurrent use.
//
// What counts as a miss, as in pi: nothing for the first call, after Reset, for a provider that
// has never reported cache activity, or at or below NoiseFloorTokens. Model switches are counted:
// they re-bill the whole prompt. A call that sent no prompt (a failed one) changes nothing.
type Detector struct {
	mu   sync.Mutex
	prev *previous
}

// previous is the last request seen: everything in its prompt should be cached by now.
type previous struct {
	prompt int64
	model  string
	ts     int64
	// reported is sticky: an earlier request of this segment reported cache activity. It tells a
	// total miss on a provider that reports reads only (OpenAI-style, writes unreported) from a
	// provider that never reports caching, where a zero means nothing.
	reported bool
}

// Reset forgets the previous request. Call it when the context legitimately changed (a
// compaction, an eviction, a branch): the next prompt is new content, not re-billed content.
func (d *Detector) Reset() {
	d.mu.Lock()
	d.prev = nil
	d.mu.Unlock()
}

// Observe records an assistant message and returns the miss it suffered, or nil. readPrice gives
// the price of a cache-read token in US dollars for a model; it is used when the message itself
// has no cache reads to price them by, and may be nil (then the cost of a total miss is 0).
func (d *Detector) Observe(m *contract.AssistantMessage, readPrice func(provider, model string) float64) *contract.CacheMiss {
	if m == nil || m.Usage == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	u := *m.Usage
	miss := d.detect(m, u, readPrice)
	if p := newPrevious(m.Provider+"/"+m.Model, m.Timestamp, u, d.prev != nil && d.prev.reported); p != nil {
		d.prev = p
	}
	return miss
}

// Warm records a request made only to refresh the cache (a session usage entry of kind
// "cache_warm"): it becomes the previous request, and it counts as having reported the cache.
func (d *Detector) Warm(provider, model string, timestamp int64, u contract.Usage) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := newPrevious(provider+"/"+model, timestamp, u, true); p != nil {
		d.prev = p
	}
}

func newPrevious(model string, ts int64, u contract.Usage, reported bool) *previous {
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	if prompt <= 0 {
		return nil
	}
	return &previous{prompt: prompt, model: model, ts: ts, reported: reported || u.CacheReadTokens+u.CacheWriteTokens > 0}
}

func (d *Detector) detect(m *contract.AssistantMessage, u contract.Usage, readPrice func(provider, model string) float64) *contract.CacheMiss {
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	// A call with no cache activity only counts when cache activity was reported before: on a
	// provider that reports reads only that is a total miss, and on one that never reports
	// caching it means nothing.
	if d.prev == nil || prompt <= 0 || (u.CacheReadTokens+u.CacheWriteTokens == 0 && !d.prev.reported) {
		return nil
	}
	missed := min(d.prev.prompt, prompt) - u.CacheReadTokens
	if missed <= NoiseFloorTokens {
		return nil
	}
	// The extra cost is the missed tokens at the rate actually paid (input or cache write, with the
	// write premium) instead of the read rate. Missed tokens land only in those two buckets, so the
	// paid rate comes straight from this message's own cost breakdown.
	var paidPerToken, readPerToken float64
	paid := u.InputTokens + u.CacheWriteTokens
	if u.Cost != nil && paid > 0 {
		paidPerToken = (u.Cost.Input + u.Cost.CacheWrite) / float64(paid)
	}
	switch {
	case u.CacheReadTokens > 0 && u.Cost != nil:
		readPerToken = u.Cost.CacheRead / float64(u.CacheReadTokens)
	case readPrice != nil:
		readPerToken = readPrice(m.Provider, m.Model)
	}
	return &contract.CacheMiss{
		MissedTokens: missed,
		MissedCost:   float64(missed) * max(0, paidPerToken-readPerToken),
		IdleMs:       max(0, m.Timestamp-d.prev.ts),
		ModelChanged: m.Provider+"/"+m.Model != d.prev.model,
	}
}

// Waste scans a session's entries in order and totals the cache misses of its assistant messages.
// Entries that change the context legitimately (a compaction, a context edit, a branch summary or
// branch) reset the detector, as pi's scan does for compaction and branch summaries.
func Waste(entries []contract.SessionEntry, readPrice func(provider, model string) float64) contract.CacheWaste {
	var d Detector
	var w contract.CacheWaste
	for _, e := range entries {
		switch e := e.(type) {
		case *contract.CompactionEntry, *contract.BranchSummaryEntry, *contract.ContextEditEntry, *contract.BranchEntry:
			d.Reset()
		case *contract.UsageEntry:
			if e.Kind == "cache_warm" {
				d.Warm(e.Provider, e.Model, e.Timestamp.Millis(), e.Usage)
			}
		case *contract.MessageEntry:
			if m, ok := e.Message.(*contract.AssistantMessage); ok {
				w.Add(d.Observe(m, readPrice))
			}
		}
	}
	return w
}

// ReadPrice returns a price function for Detector.Observe and Waste: the price of one cache-read
// token in US dollars, from the model information lookup finds for a provider and model ID, or 0
// when it finds none or the model has no pricing.
func ReadPrice(lookup func(provider, id string) (contract.ModelInfo, bool)) func(provider, model string) float64 {
	return func(provider, model string) float64 {
		if lookup == nil {
			return 0
		}
		if info, ok := lookup(provider, model); ok && info.Pricing != nil {
			return info.Pricing.CacheReadPerMTok / 1e6
		}
		return 0
	}
}
