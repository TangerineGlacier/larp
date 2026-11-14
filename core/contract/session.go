package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// SessionFormatVersion is the version written in every session header. It is pi's session
// format (v3): a header, then entries that form a tree. Other versions are refused.
const SessionFormatVersion = 3

// EntryTime is a point in time stored as Unix milliseconds. Session files write it as an
// ISO 8601 string in UTC ("2026-11-12T10:30:00.123Z"), as pi does, and read either that or a
// number of milliseconds.
type EntryTime int64

// Millis returns the time as Unix milliseconds.
func (t EntryTime) Millis() int64 { return int64(t) }

// Time returns the time as a time.Time (UTC).
func (t EntryTime) Time() time.Time { return time.UnixMilli(int64(t)).UTC() }

// MarshalJSON writes the ISO 8601 form.
func (t EntryTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.Time().Format("2006-01-02T15:04:05.000Z"))
}

// UnmarshalJSON reads an ISO 8601 / RFC 3339 string or a number of milliseconds.
func (t *EntryTime) UnmarshalJSON(data []byte) error {
	if d := bytes.TrimSpace(data); len(d) > 0 && d[0] != '"' {
		var n int64
		if err := json.Unmarshal(d, &n); err != nil {
			return fmt.Errorf("timestamp must be an ISO 8601 string or a number of milliseconds")
		}
		*t = EntryTime(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	parsed, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fmt.Errorf("timestamp %q is not ISO 8601: %w", s, err)
	}
	*t = EntryTime(parsed.UnixMilli())
	return nil
}

// SessionHeader is the first line of a session file.
type SessionHeader struct {
	// Type is always "session".
	Type string `json:"type"`
	// Version is the format version, SessionFormatVersion.
	Version   int       `json:"version"`
	ID        string    `json:"id"`
	Timestamp EntryTime `json:"timestamp"`
	CWD       string    `json:"cwd"`
	// ParentSession is set on forked sessions: the session forked from (pi: its file path).
	ParentSession string `json:"parentSession,omitempty"`
	// ForkedFromEntryID is the entry of the parent the fork was made at (a larp extra).
	ForkedFromEntryID string `json:"forkedFromEntryId,omitempty"`
}

// EntryBase is carried by every session entry. Entries form a tree through ParentID.
type EntryBase struct {
	ID string `json:"id"`
	// ParentID is nil for the first entry.
	ParentID  *string   `json:"parentId"`
	Timestamp EntryTime `json:"timestamp"`
}

// Base returns the entry's base fields.
func (b EntryBase) Base() EntryBase { return b }

// SetBase replaces the base fields. Session.Append calls it.
func (b *EntryBase) SetBase(base EntryBase) { *b = base }

// Session entry types. All but EntryBranch are pi's.
const (
	EntryMessage             = "message"
	EntryModelChange         = "model_change"
	EntryThinkingLevelChange = "thinking_level_change"
	EntryUsage               = "usage"
	EntryCompaction          = "compaction"
	EntryBranchSummary       = "branch_summary"
	EntryCustom              = "custom"
	EntryCustomMessage       = "custom_message"
	EntryContextEdit         = "context_edit"
	EntryLabel               = "label"
	EntrySessionInfo         = "session_info"
	// EntryBranch is larp's: it records where the tree branched. Pi ignores it.
	EntryBranch = "branch"
)

// SessionEntry is one line of a session file after the header: *MessageEntry,
// *ModelChangeEntry, *ThinkingLevelChangeEntry, *UsageEntry, *CompactionEntry,
// *BranchSummaryEntry, *CustomEntry, *CustomMessageEntry, *ContextEditEntry, *LabelEntry,
// *SessionInfoEntry, *BranchEntry, or *UnknownEntry (a type this version does not know,
// preserved verbatim).
type SessionEntry interface {
	// EntryType returns the JSON discriminator.
	EntryType() string
	Base() EntryBase
	SetBase(EntryBase)
	isEntry()
}

// MessageEntry records a message: a conversation message, or a system message that declares
// or patches the prompt and tools.
type MessageEntry struct {
	EntryBase
	Message Message `json:"message"`
}

// ModelChangeEntry records a switch to another model.
type ModelChangeEntry struct {
	EntryBase
	Provider string `json:"provider"`
	// Model is the model ID (JSON "modelId").
	Model string `json:"modelId"`
}

// ThinkingLevelChangeEntry records a change of the reasoning level.
type ThinkingLevelChangeEntry struct {
	EntryBase
	ThinkingLevel string `json:"thinkingLevel"`
}

// UsageEntry records token usage that belongs to no message, such as a summarization call.
type UsageEntry struct {
	EntryBase
	// Kind is a usage category, such as "compaction" or "cache_warm".
	Kind     string `json:"kind"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Usage    Usage  `json:"usage"`
	// Note is an optional human-readable qualifier.
	Note string `json:"note,omitempty"`
}

// CompactionEntry records that the in-context view was compacted. History stays on disk;
// context building replaces everything before FirstKeptEntryID with Summary (see
// SessionContext in the session package).
type CompactionEntry struct {
	EntryBase
	// Summary is the summary text, without the framing the model gets (LLMMessage).
	Summary          string `json:"summary"`
	FirstKeptEntryID string `json:"firstKeptEntryId"`
	TokensBefore     int    `json:"tokensBefore"`
	// Details is compactor-specific data.
	Details json.RawMessage `json:"details,omitempty"`
	// Usage is the usage of any model call the compactor made.
	Usage *Usage `json:"usage,omitempty"`
	// FromHook is true when an extension produced the summary.
	FromHook bool `json:"fromHook,omitempty"`
	// SystemMessage is the system prompt and tools in effect at the compaction, replayed
	// from every system message before it (CurrentSystemMessage). The compacted context
	// starts with it, ahead of the summary, so it keeps the prompt and tools.
	SystemMessage *SystemMessage `json:"systemMessage,omitempty"`
	// TokensAfter and Compactor are larp extras: the estimated size afterwards and the
	// name of the compactor.
	TokensAfter int    `json:"tokensAfter,omitempty"`
	Compactor   string `json:"compactor,omitempty"`
}

// BranchSummaryEntry holds the summary of a branch the conversation came back from.
type BranchSummaryEntry struct {
	EntryBase
	// FromID is the entry the branch left from.
	FromID  string          `json:"fromId"`
	Summary string          `json:"summary"`
	Details json.RawMessage `json:"details,omitempty"`
	Usage   *Usage          `json:"usage,omitempty"`
	// FromHook is true when an extension produced the summary.
	FromHook bool `json:"fromHook,omitempty"`
}

// CustomEntry holds extension state. It takes no part in the context.
type CustomEntry struct {
	EntryBase
	CustomType string          `json:"customType"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// CustomMessageEntry holds a message an extension injected; it takes part in the context as a
// CustomMessage.
type CustomMessageEntry struct {
	EntryBase
	CustomType string `json:"customType"`
	// Content holds text and image blocks. JSON may also give a plain string.
	Content Blocks          `json:"content"`
	Details json.RawMessage `json:"details,omitempty"`
	// Display says whether UIs show it.
	Display bool `json:"display"`
}

// ContextEditReplacement is the content that replaces an entry's content in the context.
type ContextEditReplacement struct {
	// Content replaces the message's content. JSON may also give a plain string.
	Content Blocks `json:"content"`
	// Summary, when set, makes the replacement a compaction summary (a larp extra; pi ignores
	// it and shows Content): the context holds a CompactionSummaryMessage with this text, with
	// the target's ID, in the target's place. Content then holds the same summary in the form the
	// model is sent, so a reader that does not know Summary still shows it.
	Summary string `json:"summary,omitempty"`
	// TokensBefore is the context size before the compaction that made the summary.
	TokensBefore int `json:"tokensBefore,omitempty"`
}

// ContextEditEntry changes what the model sees of an earlier entry without touching it: the
// entry's content is replaced, or, when Replacement is nil (JSON null), the entry is left
// out of the context. The latest edit of an entry wins.
type ContextEditEntry struct {
	EntryBase
	TargetID    string                  `json:"targetId"`
	Replacement *ContextEditReplacement `json:"replacement"`
}

// LabelEntry sets or clears a label on an entry.
type LabelEntry struct {
	EntryBase
	TargetID string `json:"targetId"`
	// Label is the label; empty clears it.
	Label string `json:"label,omitempty"`
}

// SessionInfoEntry sets session properties; the latest name wins.
type SessionInfoEntry struct {
	EntryBase
	Name string `json:"name,omitempty"`
}

// BranchEntry records that the session continued from an earlier entry. Its ParentID is
// that entry, so later entries form a new branch of the tree. It is larp's own entry type;
// pi ignores it.
type BranchEntry struct {
	EntryBase
	// FromEntryID is the leaf that was current before branching.
	FromEntryID string `json:"fromEntryId"`
}

// UnknownEntry is an entry of a type this version does not understand. It is kept so
// files written by newer versions survive a round trip.
type UnknownEntry struct {
	EntryBase
	Kind string
	Raw  json.RawMessage
}

// entryKinds maps each known entry type to a constructor and drives EntryType, the codec
// and the tests.
var entryKinds = map[string]func() SessionEntry{
	EntryMessage:             func() SessionEntry { return &MessageEntry{} },
	EntryModelChange:         func() SessionEntry { return &ModelChangeEntry{} },
	EntryThinkingLevelChange: func() SessionEntry { return &ThinkingLevelChangeEntry{} },
	EntryUsage:               func() SessionEntry { return &UsageEntry{} },
	EntryCompaction:          func() SessionEntry { return &CompactionEntry{} },
	EntryBranchSummary:       func() SessionEntry { return &BranchSummaryEntry{} },
	EntryCustom:              func() SessionEntry { return &CustomEntry{} },
	EntryCustomMessage:       func() SessionEntry { return &CustomMessageEntry{} },
	EntryContextEdit:         func() SessionEntry { return &ContextEditEntry{} },
	EntryLabel:               func() SessionEntry { return &LabelEntry{} },
	EntrySessionInfo:         func() SessionEntry { return &SessionInfoEntry{} },
	EntryBranch:              func() SessionEntry { return &BranchEntry{} },
}

// EntryType implements SessionEntry.
func (*MessageEntry) EntryType() string { return EntryMessage }

// EntryType implements SessionEntry.
func (*ModelChangeEntry) EntryType() string { return EntryModelChange }

// EntryType implements SessionEntry.
func (*ThinkingLevelChangeEntry) EntryType() string { return EntryThinkingLevelChange }

// EntryType implements SessionEntry.
func (*UsageEntry) EntryType() string { return EntryUsage }

// EntryType implements SessionEntry.
func (*CompactionEntry) EntryType() string { return EntryCompaction }

// EntryType implements SessionEntry.
func (*BranchSummaryEntry) EntryType() string { return EntryBranchSummary }

// EntryType implements SessionEntry.
func (*CustomEntry) EntryType() string { return EntryCustom }

// EntryType implements SessionEntry.
func (*CustomMessageEntry) EntryType() string { return EntryCustomMessage }

// EntryType implements SessionEntry.
func (*ContextEditEntry) EntryType() string { return EntryContextEdit }

// EntryType implements SessionEntry.
func (*LabelEntry) EntryType() string { return EntryLabel }

// EntryType implements SessionEntry.
func (*SessionInfoEntry) EntryType() string { return EntrySessionInfo }

// EntryType implements SessionEntry.
func (*BranchEntry) EntryType() string { return EntryBranch }

// EntryType implements SessionEntry.
func (e *UnknownEntry) EntryType() string { return e.Kind }

func (*MessageEntry) isEntry()             {}
func (*ModelChangeEntry) isEntry()         {}
func (*ThinkingLevelChangeEntry) isEntry() {}
func (*UsageEntry) isEntry()               {}
func (*CompactionEntry) isEntry()          {}
func (*BranchSummaryEntry) isEntry()       {}
func (*CustomEntry) isEntry()              {}
func (*CustomMessageEntry) isEntry()       {}
func (*ContextEditEntry) isEntry()         {}
func (*LabelEntry) isEntry()               {}
func (*SessionInfoEntry) isEntry()         {}
func (*BranchEntry) isEntry()              {}
func (*UnknownEntry) isEntry()             {}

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
func (e ThinkingLevelChangeEntry) MarshalJSON() ([]byte, error) {
	type plain ThinkingLevelChangeEntry
	return marshalTagged("type", EntryThinkingLevelChange, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e UsageEntry) MarshalJSON() ([]byte, error) {
	type plain UsageEntry
	return marshalTagged("type", EntryUsage, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e CompactionEntry) MarshalJSON() ([]byte, error) {
	type plain CompactionEntry
	return marshalTagged("type", EntryCompaction, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e BranchSummaryEntry) MarshalJSON() ([]byte, error) {
	type plain BranchSummaryEntry
	return marshalTagged("type", EntryBranchSummary, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e CustomEntry) MarshalJSON() ([]byte, error) {
	type plain CustomEntry
	return marshalTagged("type", EntryCustom, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e CustomMessageEntry) MarshalJSON() ([]byte, error) {
	type plain CustomMessageEntry
	return marshalTagged("type", EntryCustomMessage, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e ContextEditEntry) MarshalJSON() ([]byte, error) {
	type plain ContextEditEntry
	return marshalTagged("type", EntryContextEdit, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e LabelEntry) MarshalJSON() ([]byte, error) {
	type plain LabelEntry
	return marshalTagged("type", EntryLabel, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e SessionInfoEntry) MarshalJSON() ([]byte, error) {
	type plain SessionInfoEntry
	return marshalTagged("type", EntrySessionInfo, plain(e))
}

// MarshalJSON adds the "type" discriminator.
func (e BranchEntry) MarshalJSON() ([]byte, error) {
	type plain BranchEntry
	return marshalTagged("type", EntryBranch, plain(e))
}

// MarshalJSON writes the entry exactly as it was read.
func (e UnknownEntry) MarshalJSON() ([]byte, error) {
	if !json.Valid(e.Raw) {
		return nil, fmt.Errorf("unknown entry %q: raw JSON is invalid", e.Kind)
	}
	return e.Raw, nil
}

// UnmarshalJSON decodes the entry, checking the message's content block kinds.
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

// UnmarshalJSON decodes the entry, checking the content block kinds.
func (e *CustomMessageEntry) UnmarshalJSON(data []byte) error {
	type plain CustomMessageEntry
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if err := allowBlocks(p.Content, RoleCustom, BlockText, BlockImage); err != nil {
		return err
	}
	*e = CustomMessageEntry(p)
	return nil
}

// UnmarshalEntry decodes one session entry using its "type" field. An unknown type is kept
// verbatim as an *UnknownEntry.
func UnmarshalEntry(data []byte) (SessionEntry, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("session entry: %w", err)
	}
	if kind == "session" {
		return nil, fmt.Errorf("session entry: unexpected session header")
	}
	newEntry, known := entryKinds[kind]
	if !known {
		u := &UnknownEntry{Kind: kind, Raw: append(json.RawMessage(nil), data...)}
		if err := json.Unmarshal(data, &u.EntryBase); err != nil {
			return nil, fmt.Errorf("session entry %q: %w", kind, err)
		}
		return u, nil
	}
	e := newEntry()
	if err := json.Unmarshal(data, e); err != nil {
		return nil, fmt.Errorf("session entry %q: %w", kind, err)
	}
	return e, nil
}

// SessionContext is what a session says about the conversation at its leaf: the messages the
// model sees, the model, and the thinking level. It is pi's SessionContext.
type SessionContext struct {
	// Messages is the in-context view: the latest compaction applied and the context edits
	// made. It includes the system messages.
	Messages Messages
	// Model is the model in effect: the later of the last model_change entry and the last
	// assistant message on the path. Nil if neither exists.
	Model *ModelRef
	// ThinkingLevel is the level of the last thinking_level_change entry; "off" if none.
	ThinkingLevel string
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
	Name          string `json:"name,omitempty"`
	MessageCount  int    `json:"messageCount"`
	FirstUserText string `json:"firstUserText,omitempty"`
	// ParentSession is the session this one was forked from (a file path for stored sessions).
	ParentSession string `json:"parentSession,omitempty"`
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
	// compaction and the context edits applied, and the model in effect at the leaf (nil if
	// never set). It is Context without the thinking level.
	BuildContext() (Messages, *ModelRef, error)
	// Context returns everything BuildContext does and the thinking level in effect.
	Context() (*SessionContext, error)
}

// CreateOptions configures SessionStore.Create.
type CreateOptions struct {
	CWD string
	// ParentSession identifies the session this one is forked from: its file path for stored
	// sessions, as in pi.
	ParentSession string
	// ForkedFromEntryID is the entry of the parent the fork was made at (a larp extra).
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
