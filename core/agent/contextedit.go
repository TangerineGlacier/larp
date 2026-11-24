package agent

import (
	"context"
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
)

// applyContextEdits makes the PrepareRequest hooks' ContextEdits permanent (CORE-110): each is written
// to the session as a context_edit entry, so a resumed session and pi rebuild the same shorter
// conversation, and applied to the agent's conversation and to view, the request being built. It
// returns the view. An edit it cannot apply is reported through fail and skipped; a failed session
// write ends the run as any does. The prompt prefix has changed, so cache-miss detection starts over.
func (a *Agent) applyContextEdits(r *Run, edits []contract.ContextEdit, view contract.Messages, fail func(format string, args ...any)) contract.Messages {
	a.mu.Lock()
	msgs := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	byID := map[string]*contract.ToolResultMessage{}
	for _, m := range msgs {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			byID[tr.MessageID()] = tr
		}
	}
	applied := map[string]*contract.ToolResultMessage{} // the replacement message, by the original's ID
	for _, e := range edits {
		orig := byID[e.MessageID]
		switch {
		case e.MessageID == "" || orig == nil:
			fail("context edit: %q is not a tool result in the conversation; skipped", e.MessageID)
			continue
		case orig.Pinned:
			fail("context edit: tool result %q is pinned; skipped", e.MessageID)
			continue
		case !editableContent(e.Content):
			fail("context edit: tool result %q: the replacement must be text or images, and not empty; skipped", e.MessageID)
			continue
		case applied[e.MessageID] != nil:
			fail("context edit: tool result %q is edited twice; the second is skipped", e.MessageID)
			continue
		}
		if s := a.opts.Session; s != nil {
			id, ok := entryFor(s, orig.MessageID())
			if !ok {
				fail("context edit: tool result %q is not in the session; skipped", e.MessageID)
				continue
			}
			if _, err := s.Append(context.Background(), &contract.ContextEditEntry{
				TargetID: id, Replacement: &contract.ContextEditReplacement{Content: e.Content},
			}); err != nil {
				a.failSessionWrite(r, fmt.Errorf("context edit: %w", err))
				break
			}
		}
		edited := *orig
		edited.Content = e.Content
		applied[e.MessageID] = &edited
	}
	if len(applied) == 0 {
		return view
	}
	swap := func(ms contract.Messages) contract.Messages {
		out := make(contract.Messages, len(ms))
		for i, m := range ms {
			out[i] = m
			if tr, ok := m.(*contract.ToolResultMessage); ok {
				if repl := applied[tr.MessageID()]; repl != nil {
					out[i] = repl
				}
			}
		}
		return out
	}
	a.mu.Lock()
	a.messages = swap(a.messages)
	a.mu.Unlock()
	a.cacheDet.Reset()
	return swap(view)
}

// editableContent reports whether blocks can replace a tool result's content: some, all text or
// images.
func editableContent(bs contract.Blocks) bool {
	if len(bs) == 0 {
		return false
	}
	for _, b := range bs {
		if t := b.BlockType(); t != contract.BlockText && t != contract.BlockImage {
			return false
		}
	}
	return true
}
