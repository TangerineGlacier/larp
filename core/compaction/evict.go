package compaction

// EvictionSettings tunes the evict decision hook (CORE-110, hooks.evict in the decision policy),
// which replaces old tool output that is no longer relevant with a one-line stub. A zero field
// takes its default; Resolved fills them in.
//
// Evicting rewrites the prompt from the first evicted message on, so the provider's cache has to
// be written again. The settings keep that rare: the hook evicts only at the start of a run,
// never in the middle of one, and only once enough turns have passed and enough would be saved.
type EvictionSettings struct {
	// KeepRecentTurns is how many of the latest assistant turns keep their tool output
	// whatever its relevance. The default is 6.
	KeepRecentTurns int `json:"keepRecentTurns,omitempty"`
	// EveryTurns is how many assistant turns pass before the hook looks again: the batching that
	// keeps the cached prefix still. The default is 5.
	EveryTurns int `json:"everyTurns,omitempty"`
	// MinItemTokens is the size under which a tool result is not worth a stub. The default is 300.
	MinItemTokens int `json:"minItemTokens,omitempty"`
	// MinSavedTokens is the least the hook must save in one batch to evict at all: a smaller gain
	// does not pay for writing the cache again. The default is 2000.
	MinSavedTokens int `json:"minSavedTokens,omitempty"`
	// MaxItems is how many old tool results one classifier call judges, oldest first. The default
	// is 16.
	MaxItems int `json:"maxItems,omitempty"`
}

// Defaults of EvictionSettings.
const (
	DefaultEvictKeepRecentTurns = 6
	DefaultEvictEveryTurns      = 5
	DefaultEvictMinItemTokens   = 300
	DefaultEvictMinSavedTokens  = 2000
	DefaultEvictMaxItems        = 16
)

// Resolved returns s with every zero field set to its default.
func (s EvictionSettings) Resolved() EvictionSettings {
	if s.KeepRecentTurns <= 0 {
		s.KeepRecentTurns = DefaultEvictKeepRecentTurns
	}
	if s.EveryTurns <= 0 {
		s.EveryTurns = DefaultEvictEveryTurns
	}
	if s.MinItemTokens <= 0 {
		s.MinItemTokens = DefaultEvictMinItemTokens
	}
	if s.MinSavedTokens <= 0 {
		s.MinSavedTokens = DefaultEvictMinSavedTokens
	}
	if s.MaxItems <= 0 {
		s.MaxItems = DefaultEvictMaxItems
	}
	return s
}
