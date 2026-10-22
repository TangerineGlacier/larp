package contract

import (
	"context"
	"encoding/json"
	"fmt"
)

// SessionFormatVersion is the version written in every session header.
const SessionFormatVersion = 1

// SessionHeader is the first line of a session file.
type SessionHeader struct {
	// Type is always "session".
	Type      string `json:"type"`
	Version   int    `json:"version"`
	ID        string `json:"id"`
	CWD       string `json:"cwd"`
	CreatedAt int64  `json:"createdAt"`
	// ParentSessionID and ForkedFromEntryID are set on forked sessions.
	ParentSessionID   string `json:"parentSessionId,omitempty"`
	ForkedFromEntryID string `json:"forkedFromEntryId,omitempty"`
}

// EntryBase is carried by every session entry. Entries form a tree through ParentID.
type EntryBase struct {
	ID string `json:"id"`
	// ParentID is nil for the first entry.
	ParentID *string `json:"parentId"`
	// Timestamp is Unix milliseconds.
	Timestamp int64 `json:"timestamp"`
}

// Base returns the entry's base fields.
func (b EntryBase) Base() EntryBase { return b }

// SetBase replaces the base fields. Session.Append calls it.
func (b *EntryBase) SetBase(base EntryBase) { *b = base }

// Session entry types.
const (
	EntryMessage     = "message"
	EntryModelChange = "model_change"
	EntryCompaction  = "compaction"
	EntryBranch      = "branch"
	EntryMetadata    = "metadata"
	EntryCustom      = "custom"
)

// SessionEntry is one line of a session file after the header: *MessageEntry,
// *ModelChangeEntry, *CompactionEntry, *BranchEntry, *MetadataEntry, *CustomEntry, or
// *UnknownEntry (a type this version does not know, preserved verbatim).
type SessionEntry interface {
	// EntryType returns the JSON discriminator.
	EntryType() string
	Base() EntryBase
	SetBase(EntryBase)
	isEntry()
}

// MessageEntry records a conversation message.
type MessageEntry struct {
	EntryBase
	Message Message `json:"message"`
}

// ModelChangeEntry records a switch to another model.
type ModelChangeEntry struct {
	EntryBase
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// CompactionEntry records that the in-context view was compacted. History stays on disk;
// context building replaces everything before FirstKeptEntryID with Summary.
type CompactionEntry struct {
	EntryBase
	Summary          *UserMessage    `json:"summary"`
	FirstKeptEntryID string          `json:"firstKeptEntryId"`
	TokensBefore     int             `json:"tokensBefore"`
	TokensAfter      int             `json:"tokensAfter"`
	Compactor        string          `json:"compactor"`
	Details          json.RawMessage `json:"details,omitempty"`
}

// BranchEntry records that the session continued from an earlier entry. Its ParentID is
// that entry, so later entries form a new branch of the tree.
type BranchEntry struct {
	EntryBase
	// FromEntryID is the leaf that was current before branching.
	FromEntryID string `json:"fromEntryId"`
}

// MetadataEntry sets a session property such as "name" or "label".
type MetadataEntry struct {
	EntryBase
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// CustomEntry holds extension data. Core ignores it when building context.
type CustomEntry struct {
	EntryBase
	Namespace string          `json:"namespace"`
	Data      json.RawMessage `json:"data"`
}

// UnknownEntry is an entry of a type this version does not understand. It is kept so
// files written by newer versions survive a round trip.
type UnknownEntry struct {
	EntryBase
	Kind string
	Raw  json.RawMessage
}

// EntryType implements SessionEntry.
func (*MessageEntry) EntryType() string { return EntryMessage }

// EntryType implements SessionEntry.
func (*ModelChangeEntry) EntryType() string { return EntryModelChange }

// EntryType implements SessionEntry.
func (*CompactionEntry) EntryType() string { return EntryCompaction }

// EntryType implements SessionEntry.
func (*BranchEntry) EntryType() string { return EntryBranch }

// EntryType implements SessionEntry.
func (*MetadataEntry) EntryType() string { return EntryMetadata }

// EntryType implements SessionEntry.
func (*CustomEntry) EntryType() string { return EntryCustom }

// EntryType implements SessionEntry.
func (e *UnknownEntry) EntryType() string { return e.Kind }

func (*MessageEntry) isEntry()     {}
func (*ModelChangeEntry) isEntry() {}
func (*CompactionEntry) isEntry()  {}
func (*BranchEntry) isEntry()      {}
func (*MetadataEntry) isEntry()    {}
func (*CustomEntry) isEntry()      {}
func (*UnknownEntry) isEntry()     {}

// MarshalJSON adds the "type" discriminator.
func (e MessageEntry) MarshalJSON() ([]byte, error) {
	type plain MessageEntry
	return marshalTagged("type", EntryMessage, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e ModelChangeEntry) MarshalJSON() ([]byte, error) {
	type plain ModelChangeEntry
	return marshalTagged("type", EntryModelChange, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e CompactionEntry) MarshalJSON() ([]byte, error) {
	type plain CompactionEntry
	return marshalTagged("type", EntryCompaction, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e BranchEntry) MarshalJSON() ([]byte, error) {
	type plain BranchEntry
	return marshalTagged("type", EntryBranch, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e MetadataEntry) MarshalJSON() ([]byte, error) {
	type plain MetadataEntry
	return marshalTagged("type", EntryMetadata, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e CustomEntry) MarshalJSON() ([]byte, error) {
	type plain CustomEntry
	return marshalTagged("type", EntryCustom, plain(e))
}

// MarshalJSON writes the original JSON unchanged.
func (e UnknownEntry) MarshalJSON() ([]byte, error) {
	if !json.Valid(e.Raw) {
		return nil, fmt.Errorf("unknown entry %q: raw JSON is invalid", e.Kind)
	}
	return e.Raw, nil
}

// UnmarshalJSON decodes the message in one pass (falling back to UnmarshalMessage for a
// precise error).
func (e *MessageEntry) UnmarshalJSON(data []byte) error {
	var fast struct {
		EntryBase
		Message *wireMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &fast); err == nil {
		if msg, err := fast.Message.message(); err == nil {
			e.EntryBase, e.Message = fast.EntryBase, msg
			return nil
		}
	}
	var raw struct {
		EntryBase
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	msg, err := UnmarshalMessage(raw.Message)
	if err != nil {
		return err
	}
	e.EntryBase, e.Message = raw.EntryBase, msg
	return nil
}

// UnmarshalEntry decodes one session entry. Unknown types become *UnknownEntry.
func UnmarshalEntry(data []byte) (SessionEntry, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("session entry: %w", err)
	}
	var e SessionEntry
	switch kind {
	case EntryMessage:
		e = &MessageEntry{}
	case EntryModelChange:
		e = &ModelChangeEntry{}
	case EntryCompaction:
		e = &CompactionEntry{}
	case EntryBranch:
		e = &BranchEntry{}
	case EntryMetadata:
		e = &MetadataEntry{}
	case EntryCustom:
		e = &CustomEntry{}
	case "session":
		return nil, fmt.Errorf("session entry: unexpected session header")
	default:
		u := &UnknownEntry{Kind: kind, Raw: append(json.RawMessage(nil), data...)}
		if err := json.Unmarshal(data, &u.EntryBase); err != nil {
			return nil, fmt.Errorf("session entry %q: %w", kind, err)
		}
		return u, nil
	}
	if err := json.Unmarshal(data, e); err != nil {
		return nil, fmt.Errorf("session entry %q: %w", kind, err)
	}
	return e, nil
}

// ModelRef names a model by provider and model ID.
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// SessionSummary describes a stored session for listings.
type SessionSummary struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	CWD       string `json:"cwd"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	// Name is the latest "name" metadata value, if any.
	Name            string `json:"name,omitempty"`
	MessageCount    int    `json:"messageCount"`
	FirstUserText   string `json:"firstUserText,omitempty"`
	ParentSessionID string `json:"parentSessionId,omitempty"`
}

// Session is one conversation tree, persisted append-only.
type Session interface {
	Header() SessionHeader
	// LeafID is the entry new entries attach to ("" for an empty session).
	LeafID() string
	// Entries returns every entry in file order.
	Entries() []SessionEntry
	// Append assigns the entry's ID, ParentID (the current leaf), and Timestamp, persists
	// it, makes it the new leaf, and returns it.
	Append(ctx context.Context, e SessionEntry) (SessionEntry, error)
	// BranchFrom makes entryID the attachment point for new entries by appending a
	// BranchEntry. Branching from an assistant message whose tool results would be cut off
	// is an error.
	BranchFrom(ctx context.Context, entryID string) error
	// PathTo returns the entries from the root to entryID inclusive ("" means the leaf).
	PathTo(entryID string) ([]SessionEntry, error)
	// BuildContext returns the in-context messages along the leaf path, with the latest
	// compaction applied, and the model in effect at the leaf (nil if never set).
	BuildContext() (Messages, *ModelRef, error)
}

// CreateOptions configures SessionStore.Create.
type CreateOptions struct {
	CWD               string
	ParentSessionID   string
	ForkedFromEntryID string
}

// ListFilter narrows SessionStore.List.
type ListFilter struct {
	// CWD limits the listing to sessions started in this directory; "" lists all.
	CWD string
	// Limit caps the number of results; 0 means no limit.
	Limit int
}

// SessionStore creates, opens, forks, and lists sessions.
type SessionStore interface {
	Create(ctx context.Context, opts CreateOptions) (Session, error)
	Open(ctx context.Context, id string) (Session, error)
	// Fork creates a new session containing the path from the root to entryID of an
	// existing session (IDs preserved).
	Fork(ctx context.Context, sessionID, entryID string) (Session, error)
	// List returns sessions, most recently updated first.
	List(ctx context.Context, filter ListFilter) ([]SessionSummary, error)
}
