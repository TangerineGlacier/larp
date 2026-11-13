package contract

import (
	"bytes"
	"encoding/json"
	"strings"
)

// This file holds the replay helpers for system messages. They are pure functions of a
// message list, ported from pi (ai/src/utils/transcript.ts and text.ts), and are what a
// provider uses to read the system prompt and tools out of a Request.

// Tools returns the tools the model has: every ToolsRemoved and ToolsAdded of the system
// messages in r, replayed in order. It replaces the old Request.Tools field.
func (r *Request) Tools() []ToolSpec { return CurrentTools(r.Messages) }

// SystemPrompt returns the system prompt text the model has: every system message in r
// replayed into one, then rendered (content, then the sections in order, separated by a
// blank line). Providers that carry the prompt outside the message list use this.
func (r *Request) SystemPrompt() string {
	if m := CurrentSystemMessage(r.Messages); m != nil {
		return m.Text()
	}
	return ""
}

// CurrentTools resolves the tools available after applying every system message in msgs,
// in the order they were first declared. A tool removed and declared again moves to the end.
func CurrentTools(msgs Messages) []ToolSpec {
	var order []string
	tools := map[string]ToolSpec{}
	for _, m := range msgs {
		sm, ok := m.(*SystemMessage)
		if !ok {
			continue
		}
		for _, ref := range sm.ToolsRemoved {
			if _, has := tools[ref.Name]; has {
				delete(tools, ref.Name)
				for i, n := range order {
					if n == ref.Name {
						order = append(order[:i], order[i+1:]...)
						break
					}
				}
			}
		}
		for _, t := range sm.ToolsAdded {
			if _, has := tools[t.Name]; !has {
				order = append(order, t.Name)
			}
			tools[t.Name] = t
		}
	}
	out := make([]ToolSpec, 0, len(order))
	for _, n := range order {
		out = append(out, tools[n])
	}
	return out
}

// CurrentSystemMessage replays every system message in msgs into one holding the current
// prompt and tools: later content is appended to the base content, sections are patched by
// name (a replaced section keeps its position, a removed one disappears), and the tools are
// those of CurrentTools. It returns nil when msgs has no system message and no tools.
func CurrentSystemMessage(msgs Messages) *SystemMessage {
	var content []string
	var sections []Section
	var ts int64
	seen := false
	for _, m := range msgs {
		sm, ok := m.(*SystemMessage)
		if !ok {
			continue
		}
		if !seen {
			ts, seen = sm.Timestamp, true
		}
		if t := joinText(sm.Content, "\n"); t != "" {
			content = append(content, t)
		}
		for _, s := range sm.Sections {
			sections = patchSection(sections, s)
		}
	}
	tools := CurrentTools(msgs)
	if !seen && len(tools) == 0 {
		return nil
	}
	out := &SystemMessage{Timestamp: ts, Sections: sections, ToolsAdded: tools}
	if len(content) > 0 {
		out.Content = Blocks{&TextBlock{Text: strings.Join(content, "\n\n")}}
	}
	return out
}

// patchSection applies s to sections: a removal deletes the named section, anything else
// replaces it in place or appends it.
func patchSection(sections []Section, s Section) []Section {
	for i := range sections {
		if sections[i].Name != s.Name {
			continue
		}
		if s.Remove {
			return append(sections[:i], sections[i+1:]...)
		}
		sections[i] = s
		return sections
	}
	if s.Remove {
		return sections
	}
	return append(sections, s)
}

// Text renders the message as a complete prompt: its content followed by its sections.
func (m *SystemMessage) Text() string {
	parts := []string{joinText(m.Content, "\n")}
	for _, s := range m.Sections {
		if !s.Remove {
			parts = append(parts, s.Text)
		}
	}
	return joinNonEmpty(parts)
}

// UpdateText renders a later system message for a provider that accepts system messages
// mid-conversation. Section changes are framed by name, so the model can relate them to the
// leading prompt. The framing is request-time only and may change between versions.
func (m *SystemMessage) UpdateText() string {
	var parts []string
	if t := joinText(m.Content, "\n"); t != "" {
		parts = append(parts, t)
	}
	for _, s := range m.Sections {
		if s.Remove {
			parts = append(parts, `Removed system prompt section "`+s.Name+`".`)
		} else {
			parts = append(parts, `Updated system prompt section "`+s.Name+`":`+"\n\n"+s.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// InitialSystemMessage returns the leading system message, if msgs starts with one.
func InitialSystemMessage(msgs Messages) *SystemMessage {
	if len(msgs) == 0 {
		return nil
	}
	sm, _ := msgs[0].(*SystemMessage)
	return sm
}

// WithoutInitialSystemMessage drops the leading system message, for APIs that carry the
// prompt outside the message list.
func WithoutInitialSystemMessage(msgs Messages) Messages {
	if InitialSystemMessage(msgs) != nil {
		return msgs[1:]
	}
	return msgs
}

// CollapseSystemMessages rebuilds msgs for APIs without mid-conversation system messages:
// the replayed system message leads (CurrentSystemMessage) and every other system message is
// dropped. The result shares the other messages with msgs.
func CollapseSystemMessages(msgs Messages) Messages {
	out := make(Messages, 0, len(msgs))
	if head := CurrentSystemMessage(msgs); head != nil {
		out = append(out, head)
	}
	for _, m := range msgs {
		if _, isSystem := m.(*SystemMessage); !isSystem {
			out = append(out, m)
		}
	}
	return out
}

// ConversationMessages returns msgs without its system messages. Compactors, UIs and the
// RPC message listing work on the conversation.
func ConversationMessages(msgs Messages) Messages {
	out := make(Messages, 0, len(msgs))
	for _, m := range msgs {
		if _, isSystem := m.(*SystemMessage); !isSystem {
			out = append(out, m)
		}
	}
	return out
}

// SectionPatch diffs the sections the model has (replayed, so none is a removal) against the
// desired ones, in pi's way: every desired section that is new or has other text, then a
// removal for every replayed section that is no longer desired. It returns nil when nothing
// changed. Duplicate names in desired are resolved like a map: the last text wins at the
// first position.
func SectionPatch(replayed, desired []Section) []Section {
	desired = dedupeSections(desired)
	have := make(map[string]string, len(replayed))
	for _, s := range replayed {
		have[s.Name] = s.Text
	}
	want := make(map[string]bool, len(desired))
	var patch []Section
	for _, s := range desired {
		want[s.Name] = true
		if text, ok := have[s.Name]; !ok || text != s.Text {
			patch = append(patch, s)
		}
	}
	for _, s := range replayed {
		if !want[s.Name] {
			patch = append(patch, Section{Name: s.Name, Remove: true})
		}
	}
	return patch
}

// DedupeSections resolves duplicate section names like a map: the last section wins, at the
// position of the first.
func DedupeSections(sections []Section) []Section { return dedupeSections(sections) }

func dedupeSections(sections []Section) []Section {
	index := make(map[string]int, len(sections))
	out := make([]Section, 0, len(sections))
	for _, s := range sections {
		if i, dup := index[s.Name]; dup {
			out[i] = s
			continue
		}
		index[s.Name] = len(out)
		out = append(out, s)
	}
	return out
}

// ToolChanges compares two complete tool states. A changed definition is a removal followed
// by an addition. Only the declaration (name, description, schema) is compared and written;
// cache hints are request-time data.
func ToolChanges(previous, current []ToolSpec) (added []ToolSpec, removed []ToolReference) {
	prev := make(map[string]ToolSpec, len(previous))
	for _, t := range previous {
		prev[t.Name] = t
	}
	cur := make(map[string]ToolSpec, len(current))
	for _, t := range current {
		cur[t.Name] = t
	}
	for _, t := range current {
		if p, ok := prev[t.Name]; !ok || !SameToolDeclaration(p, t) {
			t.Cache, t.Exposure = nil, "" // request-time and registry data, not part of the declaration
			added = append(added, t)
		}
	}
	for _, t := range previous {
		if c, ok := cur[t.Name]; !ok || !SameToolDeclaration(t, c) {
			removed = append(removed, ToolReference{Name: t.Name})
		}
	}
	return added, removed
}

// SameToolDeclaration reports whether two tools declare the same interface to the model.
func SameToolDeclaration(a, b ToolSpec) bool {
	return a.Name == b.Name && a.Description == b.Description && compactJSONBytes(a.InputSchema) == compactJSONBytes(b.InputSchema)
}

func compactJSONBytes(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

// joinText joins the text of the text blocks with sep.
func joinText(bs Blocks, sep string) string {
	var parts []string
	for _, b := range bs {
		if t, ok := b.(*TextBlock); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, sep)
}

func joinNonEmpty(parts []string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n\n")
}
