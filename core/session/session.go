package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// ErrNotFound reports an unknown session or entry.
var ErrNotFound = errors.New("not found")

// Options configures a store.
type Options struct {
	// Clock and NewID make stores deterministic in tests; nil means time.Now and random IDs.
	Clock func() time.Time
	NewID func() string
}

func (o Options) withDefaults() Options {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.NewID == nil {
		o.NewID = randomID
	}
	return o
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// sess is the in-memory core shared by the JSONL and memory stores. persist, when set,
// durably records one encoded line before the entry becomes visible.
type sess struct {
	opts    Options
	persist func(line []byte) error

	mu      sync.Mutex
	header  contract.SessionHeader
	entries []contract.SessionEntry
	byID    map[string]int
	leaf    string
}

var _ contract.Session = (*sess)(nil)

func newSess(h contract.SessionHeader, opts Options, persist func([]byte) error) *sess {
	return &sess{header: h, opts: opts, persist: persist, byID: map[string]int{}}
}

// load adds an entry read from storage without persisting it.
func (s *sess) load(e contract.SessionEntry) {
	s.byID[e.Base().ID] = len(s.entries)
	s.entries = append(s.entries, e)
	s.leaf = e.Base().ID
}

// Header implements contract.Session.
func (s *sess) Header() contract.SessionHeader {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.header
}

// LeafID implements contract.Session.
func (s *sess) LeafID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leaf
}

// Entries implements contract.Session.
func (s *sess) Entries() []contract.SessionEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]contract.SessionEntry(nil), s.entries...)
}

// Append implements contract.Session.
func (s *sess) Append(ctx context.Context, e contract.SessionEntry) (contract.SessionEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLocked(e, s.leaf)
}

func (s *sess) appendLocked(e contract.SessionEntry, parent string) (contract.SessionEntry, error) {
	if e == nil {
		return nil, errors.New("session: nil entry")
	}
	base := contract.EntryBase{ID: s.opts.NewID(), Timestamp: contract.EntryTime(s.opts.Clock().UnixMilli())}
	for {
		if _, taken := s.byID[base.ID]; !taken {
			break
		}
		base.ID = s.opts.NewID() // astronomically unlikely collision (or a test's fixed IDs)
	}
	if parent != "" {
		p := parent
		base.ParentID = &p
	}
	e.SetBase(base)
	line, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("session: encode %s entry: %w", e.EntryType(), err)
	}
	if s.persist != nil {
		if err := s.persist(append(line, '\n')); err != nil {
			return nil, fmt.Errorf("session: write: %w", err)
		}
	}
	s.load(e)
	return e, nil
}

// BranchFrom implements contract.Session.
func (s *sess) BranchFrom(ctx context.Context, entryID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[entryID]; !ok {
		return fmt.Errorf("session: branch from %s: entry %w", entryID, ErrNotFound)
	}
	path := s.pathLocked(entryID)
	if problem := unansweredCalls(path); problem != "" {
		return fmt.Errorf("session: cannot branch from %s: %s; branch from its last tool result instead", entryID, problem)
	}
	_, err := s.appendLocked(&contract.BranchEntry{FromEntryID: s.leaf}, entryID)
	return err
}

// PathTo implements contract.Session.
func (s *sess) PathTo(entryID string) ([]contract.SessionEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entryID == "" {
		entryID = s.leaf
	}
	if entryID == "" {
		return nil, nil
	}
	if _, ok := s.byID[entryID]; !ok {
		return nil, fmt.Errorf("session: entry %s %w", entryID, ErrNotFound)
	}
	return s.pathLocked(entryID), nil
}

// pathLocked returns the entries from the root to id. Cycles and dangling parents (only
// possible in hand-edited files) end the walk.
func (s *sess) pathLocked(id string) []contract.SessionEntry {
	var rev []contract.SessionEntry
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		i, ok := s.byID[id]
		if !ok {
			break
		}
		seen[id] = true
		e := s.entries[i]
		rev = append(rev, e)
		if p := e.Base().ParentID; p != nil {
			id = *p
		} else {
			id = ""
		}
	}
	out := make([]contract.SessionEntry, len(rev))
	for i, e := range rev {
		out[len(rev)-1-i] = e
	}
	return out
}

// BuildContext implements contract.Session.
func (s *sess) BuildContext() (contract.Messages, *contract.ModelRef, error) {
	c, err := s.Context()
	if err != nil {
		return nil, nil, err
	}
	return c.Messages, c.Model, nil
}

// Context implements contract.Session.
func (s *sess) Context() (*contract.SessionContext, error) {
	path, err := s.PathTo("")
	if err != nil {
		return nil, err
	}
	return contextOf(path), nil
}

// contextOf turns a root-to-leaf path into a SessionContext. It follows pi's projection
// (session-manager.ts buildSessionProjection):
//
//   - The latest compaction on the path is represented by the compaction entry itself, followed
//     by the kept entries from FirstKeptEntryID on and everything after the compaction. The
//     compaction entry becomes the system message it snapshots (if any) and a
//     CompactionSummaryMessage. System messages in the kept range are dropped, because the
//     snapshot already holds them.
//   - Context edits (found among those entries) change what the model sees of the entry they
//     target: the latest edit of an entry replaces its content, or, when it has no
//     replacement, leaves the entry out. Edits do not apply to a compaction entry.
//   - The model is the later of the last model_change entry and the last assistant message;
//     the thinking level is that of the last thinking_level_change entry ("off" if none).
func contextOf(path []contract.SessionEntry) *contract.SessionContext {
	ctx := &contract.SessionContext{ThinkingLevel: "off"}
	latest := -1
	for i, e := range path {
		switch e := e.(type) {
		case *contract.CompactionEntry:
			latest = i
		case *contract.ModelChangeEntry:
			ctx.Model = &contract.ModelRef{Provider: e.Provider, Model: e.Model}
		case *contract.ThinkingLevelChangeEntry:
			ctx.ThinkingLevel = e.ThinkingLevel
		case *contract.MessageEntry:
			if am, ok := e.Message.(*contract.AssistantMessage); ok {
				ctx.Model = &contract.ModelRef{Provider: am.Provider, Model: am.Model}
			}
		}
	}
	entries := path
	if latest >= 0 {
		comp := path[latest]
		entries = []contract.SessionEntry{comp}
		kept := false
		for _, e := range path[:latest] {
			if e.Base().ID == comp.(*contract.CompactionEntry).FirstKeptEntryID {
				kept = true
			}
			if kept && !isSystemEntry(e) {
				entries = append(entries, e)
			}
		}
		entries = append(entries, path[latest+1:]...)
	}
	edits := map[string]*contract.ContextEditEntry{}
	for _, e := range entries {
		if ce, ok := e.(*contract.ContextEditEntry); ok {
			edits[ce.TargetID] = ce
		}
	}
	ctx.Messages = contract.Messages{}
	for i, e := range entries {
		msgs := projectEntry(e, i == 0, path)
		if ce := edits[e.Base().ID]; ce != nil {
			if _, isCompaction := e.(*contract.CompactionEntry); !isCompaction {
				msgs = applyEdit(msgs, ce)
			}
		}
		ctx.Messages = append(ctx.Messages, msgs...)
	}
	return ctx
}

// applyEdit applies a context edit to the messages one entry projected. A nil replacement
// removes them. A replacement with a summary turns them into one compaction summary message.
// Otherwise the content of a user, assistant, tool-result or custom message is replaced; other
// messages are left alone. An edit that would put a block the role cannot
// carry (an image in an assistant message, a tool call in a user message) is ignored for that
// message.
func applyEdit(msgs contract.Messages, e *contract.ContextEditEntry) contract.Messages {
	if e.Replacement == nil {
		return nil
	}
	if r := e.Replacement; r.Summary != "" { // a compaction summary in the target's place
		return contract.Messages{&contract.CompactionSummaryMessage{
			ID: e.TargetID, Summary: r.Summary, TokensBefore: r.TokensBefore, Timestamp: e.Timestamp.Millis(),
		}}
	}
	repl := e.Replacement.Content
	out := make(contract.Messages, 0, len(msgs))
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.UserMessage:
			c := *m
			if allowed(repl, contract.BlockText, contract.BlockImage) {
				c.Content = repl
			}
			out = append(out, &c)
		case *contract.AssistantMessage:
			c := *m
			if allowed(repl, contract.BlockText, contract.BlockThinking, contract.BlockToolCall) {
				c.Content = repl
			}
			out = append(out, &c)
		case *contract.ToolResultMessage:
			c := *m
			if allowed(repl, contract.BlockText, contract.BlockImage) {
				c.Content = repl
			}
			out = append(out, &c)
		case *contract.CustomMessage:
			c := *m
			if allowed(repl, contract.BlockText, contract.BlockImage) {
				c.Content = repl
			}
			out = append(out, &c)
		default:
			out = append(out, m)
		}
	}
	return out
}

func allowed(bs contract.Blocks, kinds ...contract.BlockType) bool {
	for _, b := range bs {
		ok := false
		for _, k := range kinds {
			ok = ok || b.BlockType() == k
		}
		if !ok {
			return false
		}
	}
	return true
}

func isSystemEntry(e contract.SessionEntry) bool {
	me, ok := e.(*contract.MessageEntry)
	return ok && me.Message.Role() == contract.RoleSystem
}

// projectEntry returns the messages an entry contributes to the context. Messages written by
// pi carry no ID; they get the entry's.
func projectEntry(e contract.SessionEntry, first bool, path []contract.SessionEntry) contract.Messages {
	ms := e.Base().Timestamp.Millis()
	switch e := e.(type) {
	case *contract.MessageEntry:
		return contract.Messages{withEntryID(e.Message, e.ID)}
	case *contract.CustomMessageEntry:
		return contract.Messages{&contract.CustomMessage{
			ID: e.ID, CustomType: e.CustomType, Content: e.Content, Display: e.Display, Details: e.Details, Timestamp: ms,
		}}
	case *contract.BranchSummaryEntry:
		if e.Summary == "" {
			return nil
		}
		from := e.FromID
		return contract.Messages{&contract.BranchSummaryMessage{ID: e.ID, Summary: e.Summary, FromID: &from, Timestamp: ms}}
	case *contract.CompactionEntry:
		if !first { // an older compaction inside the kept range: already folded into the newest
			return nil
		}
		out := contract.Messages{}
		snapshot := e.SystemMessage
		if snapshot == nil {
			var before contract.Messages
			for _, p := range path {
				if p.Base().ID == e.ID {
					break
				}
				if me, ok := p.(*contract.MessageEntry); ok {
					before = append(before, me.Message)
				}
			}
			snapshot = contract.CurrentSystemMessage(before)
		}
		if snapshot != nil {
			out = append(out, snapshot)
		}
		return append(out, &contract.CompactionSummaryMessage{ID: e.ID, Summary: e.Summary, TokensBefore: e.TokensBefore, Timestamp: ms})
	}
	return nil
}

// withEntryID returns m with ID set to id when it has none. The stored message is not
// modified. System messages keep no ID.
func withEntryID(m contract.Message, id string) contract.Message {
	if m.MessageID() != "" {
		return m
	}
	switch m := m.(type) {
	case *contract.UserMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.AssistantMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.ToolResultMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.CustomMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.BashExecutionMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.BranchSummaryMessage:
		c := *m
		c.ID = id
		return &c
	case *contract.CompactionSummaryMessage:
		c := *m
		c.ID = id
		return &c
	}
	return m
}

// unansweredCalls reports tool calls on a path that have no result after them: a branch
// point there would leave them unanswered.
func unansweredCalls(path []contract.SessionEntry) string {
	open := map[string]bool{}
	for _, e := range path {
		me, ok := e.(*contract.MessageEntry)
		if !ok {
			continue
		}
		switch m := me.Message.(type) {
		case *contract.AssistantMessage:
			open = map[string]bool{}
			for _, c := range m.ToolCalls() {
				open[c.ID] = true
			}
		case *contract.ToolResultMessage:
			delete(open, m.ToolCallID)
		}
	}
	for id := range open {
		return "tool call " + id + " has no result at that point"
	}
	return ""
}
