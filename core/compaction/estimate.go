package compaction

import (
	"github.com/TangerineGlacier/larp/core/contract"
)

// Estimation constants. The estimate is deliberately simple: providers report exact
// usage after each call, and the estimate only has to cover what was added since.
const (
	bytesPerToken  = 4
	tokensPerImage = 1600
	minReserve     = 16_000
)

// Settings controls automatic compaction.
type Settings struct {
	// Enabled turns automatic (threshold) compaction on. Overflow and manual compaction
	// work regardless.
	Enabled bool
	// ReserveTokens is kept free for the response; 0 means max(MaxOutputTokens, 16k),
	// capped at half the context window.
	ReserveTokens int
	// KeepRecentTokens is roughly how much recent conversation is kept verbatim; 0 means
	// 20k tokens.
	KeepRecentTokens int
	// DefaultContextWindow is the window assumed for a model that reports none (a local or
	// custom model, or one missing from the catalog), so its context is still compacted instead
	// of growing, and costing, without bound; 0 means DefaultContextWindow (128k). If the real
	// window is smaller, the provider's overflow error compacts and retries as usual.
	DefaultContextWindow int
}

// DefaultContextWindow is the window assumed for a model that reports none.
const DefaultContextWindow = 128_000

// DefaultSettings enables compaction with the default reserve and tail size.
var DefaultSettings = Settings{Enabled: true}

// Window is model's context window, or the assumed one (DefaultContextWindow) when it reports
// none.
func (s Settings) Window(model contract.ModelInfo) int {
	if model.ContextWindow > 0 {
		return model.ContextWindow
	}
	if s.DefaultContextWindow > 0 {
		return s.DefaultContextWindow
	}
	return DefaultContextWindow
}

// Limit is the context size at which compaction is due for model.
func (s Settings) Limit(model contract.ModelInfo) int {
	window := s.Window(model)
	reserve := s.ReserveTokens
	if reserve <= 0 {
		reserve = min(max(model.MaxOutputTokens, minReserve), window/2)
	}
	return max(window-reserve, 0)
}

// KeepRecent is the token budget of the verbatim tail.
func (s Settings) KeepRecent() int {
	if s.KeepRecentTokens > 0 {
		return s.KeepRecentTokens
	}
	return 20_000
}

// ShouldCompact reports whether an estimated context size calls for compaction.
func ShouldCompact(estimate int, model contract.ModelInfo, s Settings) bool {
	return s.Enabled && estimate >= s.Limit(model)
}

// Estimate approximates the input tokens of req. It is anchored on the last assistant
// message that reports usage (that message's prompt and output are known exactly) and
// adds about one token per four bytes for everything after it, and 1600 per image. With
// no reported usage, the whole request is estimated that way. The system prompt and the
// tools are system messages, so they are counted like any other message.
func Estimate(req *contract.Request) int {
	anchor, tail := lastUsage(req.Messages)
	if anchor == nil {
		return MessagesTokens(req.Messages)
	}
	known := anchor.InputTokens + anchor.CacheReadTokens + anchor.CacheWriteTokens + anchor.OutputTokens
	return int(known) + MessagesTokens(tail)
}

// lastUsage returns the usage of the last assistant message that has one and the
// messages after it. Usage recorded before the latest compaction summary describes the
// uncompacted context, so only messages newer than the summary are trusted.
func lastUsage(msgs contract.Messages) (*contract.Usage, contract.Messages) {
	var since int64 = -1 << 63
	for _, m := range msgs {
		if cs, ok := m.(*contract.CompactionSummaryMessage); ok {
			since = cs.Timestamp
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if am, ok := msgs[i].(*contract.AssistantMessage); ok && am.Usage != nil && am.Timestamp > since {
			return am.Usage, msgs[i+1:]
		}
	}
	return nil, msgs
}

// MessagesTokens estimates the tokens of messages (chars/4 and 1600 per image).
func MessagesTokens(msgs contract.Messages) int {
	n := 0
	for _, m := range msgs {
		n += MessageTokens(m)
	}
	return n
}

// MessageTokens estimates one message.
func MessageTokens(m contract.Message) int {
	const overhead = 4 // role and framing
	var blocks contract.Blocks
	switch m := m.(type) {
	case *contract.UserMessage:
		blocks = m.Content
	case *contract.AssistantMessage:
		blocks = m.Content
	case *contract.ToolResultMessage:
		blocks = m.Content
	case *contract.CompactionSummaryMessage:
		return overhead + textTokens(m.Text())
	case *contract.BranchSummaryMessage:
		return overhead + textTokens(m.Text())
	case *contract.BashExecutionMessage:
		if m.ExcludeFromContext {
			return 0
		}
		return overhead + textTokens(m.Text())
	case *contract.CustomMessage:
		blocks = m.Content
	case *contract.SystemMessage:
		n := overhead + textTokens(m.Text())
		for _, t := range m.ToolsAdded {
			n += textTokens(t.Name) + textTokens(t.Description) + textTokens(string(t.InputSchema))
		}
		for _, r := range m.ToolsRemoved {
			n += textTokens(r.Name)
		}
		return n
	}
	n := overhead
	for _, b := range blocks {
		switch b := b.(type) {
		case *contract.TextBlock:
			n += textTokens(b.Text)
		case *contract.ImageBlock:
			n += tokensPerImage
		case *contract.ThinkingBlock:
			n += textTokens(b.Thinking)
		case *contract.ToolCallBlock:
			n += textTokens(b.Name) + textTokens(string(b.Args))
		}
	}
	return n
}

func textTokens(s string) int { return (len(s) + bytesPerToken - 1) / bytesPerToken }
