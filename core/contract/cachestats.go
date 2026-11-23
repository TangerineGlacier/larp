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
