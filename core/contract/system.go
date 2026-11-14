package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Section is one named, ordered part of the system prompt. Sections are how the prompt is
// declared and later patched: a later system message replaces a section by name, or removes
// it. Keep each section's text self-delimiting (a tag or a heading), so the model can relate
// an update to the original.
//
// Conventional names are "base", "tools", "agents:<path>", "env" and "ext:<extension>".
type Section struct {
	// Name identifies the section within the prompt.
	Name string
	// Text is the section's text. It is ignored when Remove is set.
	Text string
	// Remove removes the named section (JSON null). It only makes sense in an update.
	Remove bool
	// Cache is an optional prompt-caching hint for this section. It travels in the
	// message's "sectionCacheHints" map, a larp extra that pi ignores.
	Cache *CacheHint
}

// ToolReference names a tool without declaring it, in SystemMessage.ToolsRemoved.
type ToolReference struct {
	Name string `json:"name"`
}

// SystemMessage declares or updates the system prompt and the tool set, at the point in the
// conversation where the change happens. It is pi's SystemMessage.
//
// The leading system message declares the prompt (Sections) and the tools (ToolsAdded).
// Later system messages are patches: sections are replaced by name or removed, tools are
// added or removed. Replaying every system message in order (CurrentSystemMessage) gives the
// prompt and tools the model has now. Appending a patch instead of rewriting the start of
// the request keeps the cached prefix intact when the prompt or tools change.
//
// The engine builds system messages; providers read them. contracts.md says how a provider
// without native support carries later system messages (CollapseSystemMessages).
type SystemMessage struct {
	// ID is a larp extra (pi messages carry none). The engine leaves it empty.
	ID string
	// Timestamp is Unix time in milliseconds.
	Timestamp int64
	// Content is instruction text: the base prompt on the leading message and additional
	// instructions on later ones. It holds text blocks only. Pi's own coding agent leaves it
	// empty and carries the whole prompt in Sections.
	Content Blocks
	// Sections are rendered, in order, after Content. On a later message they patch the
	// sections replayed so far.
	Sections []Section
	// ToolsAdded are complete definitions of tools that become available here. A definition
	// under an existing name replaces the earlier one.
	ToolsAdded []ToolSpec
	// ToolsRemoved are tools that stop being available here.
	ToolsRemoved []ToolReference
	// Cache is an optional caching hint for the message as a whole (a larp extra).
	Cache *CacheHint
}

// Role implements Message.
func (*SystemMessage) Role() Role { return RoleSystem }

// MessageID implements Message.
func (m *SystemMessage) MessageID() string { return m.ID }

func (*SystemMessage) isMessage() {}

// systemWire is the JSON form of a SystemMessage.
type systemWire struct {
	ID                string                `json:"id,omitempty"`
	Timestamp         int64                 `json:"timestamp"`
	Content           Blocks                `json:"content"`
	Sections          sectionObject         `json:"sections,omitempty"`
	SectionCacheHints map[string]*CacheHint `json:"sectionCacheHints,omitempty"`
	ToolsAdded        []ToolSpec            `json:"toolsAdded,omitempty"`
	ToolsRemoved      []ToolReference       `json:"toolsRemoved,omitempty"`
	Cache             *CacheHint            `json:"cacheHint,omitempty"`
}

// MarshalJSON adds the "role" discriminator and writes the sections as an ordered object.
func (m SystemMessage) MarshalJSON() ([]byte, error) {
	w := systemWire{
		ID: m.ID, Timestamp: m.Timestamp, Content: m.Content, Sections: m.Sections,
		ToolsAdded: m.ToolsAdded, ToolsRemoved: m.ToolsRemoved, Cache: m.Cache,
	}
	for _, s := range m.Sections {
		if s.Cache != nil && !s.Remove {
			if w.SectionCacheHints == nil {
				w.SectionCacheHints = map[string]*CacheHint{}
			}
			w.SectionCacheHints[s.Name] = s.Cache
		}
	}
	return json.Marshal(struct {
		Role Role `json:"role"`
		systemWire
	}{RoleSystem, w})
}

// UnmarshalJSON decodes the message, keeping the sections in the order they were written.
func (m *SystemMessage) UnmarshalJSON(data []byte) error {
	var w systemWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	if err := allowBlocks(w.Content, RoleSystem, BlockText); err != nil {
		return err
	}
	sections := []Section(w.Sections)
	for i := range sections {
		if h := w.SectionCacheHints[sections[i].Name]; h != nil && !sections[i].Remove {
			sections[i].Cache = h
		}
	}
	*m = SystemMessage{
		ID: w.ID, Timestamp: w.Timestamp, Content: w.Content, Sections: sections,
		ToolsAdded: w.ToolsAdded, ToolsRemoved: w.ToolsRemoved, Cache: w.Cache,
	}
	return nil
}

// sectionObject is the JSON object of a system message's sections: names in order, each
// mapped to its text, or to null for a removal. encoding/json cannot keep an object's key
// order, so it has its own codec.
type sectionObject []Section

// MarshalJSON writes {"name": "text", "gone": null, …} in order.
func (so sectionObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, s := range so {
		if i > 0 {
			buf.WriteByte(',')
		}
		name, err := json.Marshal(s.Name)
		if err != nil {
			return nil, err
		}
		buf.Write(name)
		buf.WriteByte(':')
		if s.Remove {
			buf.WriteString("null")
			continue
		}
		text, err := json.Marshal(s.Text)
		if err != nil {
			return nil, err
		}
		buf.Write(text)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads an object in key order. A repeated key keeps its first position and
// its last value, as when a JavaScript object is parsed.
func (so *sectionObject) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		if tok == nil { // null
			*so = nil
			return nil
		}
		return errors.New("sections must be a JSON object")
	}
	var out []Section
	index := map[string]int{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		name, ok := keyTok.(string)
		if !ok {
			return errors.New("sections: object key is not a string")
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		sec := Section{Name: name}
		switch {
		case bytes.Equal(bytes.TrimSpace(raw), []byte("null")):
			sec.Remove = true
		default:
			if err := json.Unmarshal(raw, &sec.Text); err != nil {
				return fmt.Errorf("sections: section %q must be a string or null", name)
			}
		}
		if i, dup := index[name]; dup {
			out[i] = sec
			continue
		}
		index[name] = len(out)
		out = append(out, sec)
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return err
	}
	*so = out
	return nil
}
