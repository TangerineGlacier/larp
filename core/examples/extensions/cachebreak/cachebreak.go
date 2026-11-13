// Package cachebreak is an example extension that marks prompt-cache breakpoints. It sets
// a CacheHint with Breakpoint on the last section and the last tool definition of the
// leading system message (the stable prefix of every request; later system messages are
// patches and come after it) and, optionally, on the newest message, so a provider
// that supports prompt caching can reuse the prefix between turns.
//
// It works through a TransformContext hook, which receives a deep copy of the request:
// the hints reach the provider but never the agent's messages or the session file.
//
//	agent.New(agent.Options{..., Extensions: []contract.Extension{&cachebreak.Breakpoints{TTL: "1h"}}})
package cachebreak

import (
	"context"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Breakpoints is the extension.
type Breakpoints struct {
	// TTL is passed through in each hint ("" leaves it to the provider).
	TTL string
	// Messages also marks the last block of the newest message, so the conversation so
	// far is cached too.
	Messages bool
}

var _ contract.Extension = (*Breakpoints)(nil)

// Name implements contract.Extension.
func (b *Breakpoints) Name() string { return "cachebreak" }

// Setup implements contract.Extension: it registers a TransformContext hook.
func (b *Breakpoints) Setup(api contract.ExtensionAPI) error {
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
