package contract

// CacheStats is how much of the prompt a provider read from its prompt cache (CORE-114, a larp
// extra pi's events do not carry; pi derives the same numbers in cache-stats.ts).
//
// The prompt is everything the model was sent: the input tokens billed at the full price, the
// tokens read from the cache and the tokens written to it. Providers report the three apart
// (Usage.InputTokens excludes the cached ones), so the prompt is their sum.
type CacheStats struct {
	// PromptTokens is InputTokens + CacheReadTokens + CacheWriteTokens.
	PromptTokens int64 `json:"promptTokens"`
	// ReadTokens is the part of the prompt read from the cache.
	ReadTokens int64 `json:"readTokens"`
	// WriteTokens is the part written to the cache, which costs more than a plain input token.
	WriteTokens int64 `json:"writeTokens"`
	// HitRatio is ReadTokens / PromptTokens, 0 when there was no prompt. A ratio of 0 with no
	// writes either means a cold prefix or a provider that reports no cache activity.
	HitRatio float64 `json:"hitRatio"`
}

// CacheStats returns the cache statistics of u, one provider call or a total, or nil when u
// has no prompt tokens (nothing was sent, or nothing was reported). The ratio of a total is
// read tokens over prompt tokens of the whole, not the mean of per-call ratios.
func (u Usage) CacheStats() *CacheStats {
	s := CacheStats{
		PromptTokens: u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens,
		ReadTokens:   u.CacheReadTokens,
		WriteTokens:  u.CacheWriteTokens,
	}
	if s.PromptTokens <= 0 {
		return nil
	}
	s.HitRatio = float64(s.ReadTokens) / float64(s.PromptTokens)
	return &s
}

// CacheMiss is a cache miss on one provider call (CORE-114), pi's CacheMiss in cache-stats.ts: the
// part of the previous request's prompt that should have been read from the cache and was billed
// again. Misses at or below 1024 tokens are breakpoint-granularity noise and are not reported.
type CacheMiss struct {
	// MissedTokens is the prompt tokens that were in the previous request's prompt but were not
	// read from the cache.
	MissedTokens int64 `json:"missedTokens"`
	// MissedCost is the extra US dollars paid against a full cache hit; 0 when prices are unknown.
	MissedCost float64 `json:"missedCost"`
	// IdleMs is the time since the previous request, which last refreshed the cache. A gap longer
	// than the cache's TTL (five minutes by default) is the likely cause.
	IdleMs int64 `json:"idleMs"`
	// ModelChanged is true when the model differs from the previous request's: a model has its own
	// cache.
	ModelChanged bool `json:"modelChanged,omitempty"`
}

// CacheWaste is the total of the cache misses of a run or a session.
type CacheWaste struct {
	MissedTokens int64   `json:"missedTokens"`
	MissedCost   float64 `json:"missedCost"`
	// MissCount is the number of counted misses.
	MissCount int `json:"missCount"`
}

// Add counts one miss.
func (w *CacheWaste) Add(m *CacheMiss) {
	if m == nil {
		return
	}
	w.MissedTokens += m.MissedTokens
	w.MissedCost += m.MissedCost
	w.MissCount++
}
