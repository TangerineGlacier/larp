// Package cache places prompt-cache breakpoints (CORE-113, D-094).
//
// A provider that caches prompts reuses the longest unchanged prefix of a request, but only
// up to a breakpoint the request marks. Breakpoints marks three: the last section of the
// leading system message, the last tool definition, and the last block of the newest
// message. The first two end the stable prefix (system prompt, then tools) that every
// request of a session shares; the third lets the conversation so far be reused by the next
// turn. Anthropic allows four breakpoints in a request, so one is left over.
//
// Breakpoints works through a TransformContext hook, which receives a deep copy of the
// request: the hints reach the provider and never the agent's messages or the session file.
// bifrostx turns them into cache_control on Anthropic requests and ignores them for providers
// that do not take them. Register it after every other extension that edits the request, so
// the hints land on the request that is sent.
package cache

import (
	"context"
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Breakpoints is the extension.
type Breakpoints struct {
	// TTL is passed through in each hint: "5m", "1h", or "" to leave it to the provider.
	TTL string
	// Messages also marks the last block of the newest message, so the conversation so far is
	// cached too.
	Messages bool
}

var _ contract.Extension = (*Breakpoints)(nil)

// Name implements contract.Extension.
func (b *Breakpoints) Name() string { return "cache" }

// Setup implements contract.Extension: it registers a TransformContext hook.
func (b *Breakpoints) Setup(api contract.ExtensionAPI) error {
	switch b.TTL {
	case "", "5m", "1h":
	default:
		return fmt.Errorf("cache: ttl %q is not 5m or 1h", b.TTL)
	}
	api.TransformContext(b.transform)
	return nil
}

func (b *Breakpoints) hint() *contract.CacheHint {
	return &contract.CacheHint{Breakpoint: true, TTL: b.TTL}
}

func (b *Breakpoints) transform(_ context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
	if sm := contract.InitialSystemMessage(req.Messages); sm != nil {
		if n := len(sm.Sections); n > 0 {
			sm.Sections[n-1].Cache = b.hint()
		}
		if n := len(sm.ToolsAdded); n > 0 {
			sm.ToolsAdded[n-1].Cache = b.hint()
		}
	}
	if b.Messages && len(req.Messages) > 0 {
		var blocks contract.Blocks
		switch m := req.Messages[len(req.Messages)-1].(type) {
		case *contract.UserMessage:
			blocks = m.Content
		case *contract.AssistantMessage:
			blocks = m.Content
		case *contract.ToolResultMessage:
			blocks = m.Content
		}
		if n := len(blocks); n > 0 {
			setHint(blocks[n-1], b.hint())
		}
	}
	return req, nil
}

func setHint(b contract.Block, h *contract.CacheHint) {
	switch b := b.(type) {
	case *contract.TextBlock:
		b.Cache = h
	case *contract.ImageBlock:
		b.Cache = h
	case *contract.ThinkingBlock:
		b.Cache = h
	case *contract.ToolCallBlock:
		b.Cache = h
	}
}
