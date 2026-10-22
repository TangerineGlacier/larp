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

	"github.com/sreevatsansridhar/larp/core/contract"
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
	base := contract.EntryBase{ID: s.opts.NewID(), Timestamp: s.opts.Clock().UnixMilli()}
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
	path, err := s.PathTo("")
	if err != nil {
		return nil, nil, err
	}
	return contextOf(path)
}

// contextOf turns a root-to-leaf path into the in-context messages, applying the latest
// compaction on the path, and the model in effect at the end.
func contextOf(path []contract.SessionEntry) (contract.Messages, *contract.ModelRef, error) {
	start := 0
	var summary *contract.UserMessage
	var model *contract.ModelRef
	for i, e := range path {
		switch e := e.(type) {
		case *contract.CompactionEntry:
			kept := -1
			for j := i - 1; j >= 0; j-- {
				if path[j].Base().ID == e.FirstKeptEntryID {
					kept = j
					break
				}
			}
			if kept < 0 {
				// The kept entry is not before the compaction on this path: keep only
				// what follows the compaction.
				kept = i + 1
			}
			start, summary = kept, e.Summary
		case *contract.ModelChangeEntry:
			model = &contract.ModelRef{Provider: e.Provider, Model: e.Model}
		}
	}
	msgs := contract.Messages{}
	if summary != nil {
		msgs = append(msgs, summary)
	}
	for _, e := range path[start:] {
		if me, ok := e.(*contract.MessageEntry); ok {
			msgs = append(msgs, me.Message)
		}
	}
	return msgs, model, nil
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
