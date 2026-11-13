package session

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Memory is a contract.SessionStore that keeps everything in memory, for tests and for
// headless runs that do not persist.
type Memory struct {
	opts     Options
	mu       sync.Mutex
	sessions map[string]*sess
}

var _ contract.SessionStore = (*Memory)(nil)

// NewMemory returns an empty in-memory store.
func NewMemory(opts Options) *Memory {
	return &Memory{opts: opts.withDefaults(), sessions: map[string]*sess{}}
}

// Create implements contract.SessionStore.
func (m *Memory) Create(ctx context.Context, o contract.CreateOptions) (contract.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h := newHeader(m.opts, o)
	s := newSess(h, m.opts, nil)
	m.mu.Lock()
	m.sessions[h.ID] = s
	m.mu.Unlock()
	return s, nil
}

// Open implements contract.SessionStore.
func (m *Memory) Open(ctx context.Context, id string) (contract.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session %s %w", id, ErrNotFound)
	}
	return s, nil
}

// Fork implements contract.SessionStore.
func (m *Memory) Fork(ctx context.Context, sessionID, entryID string) (contract.Session, error) {
	src, err := m.Open(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	path, err := forkPath(src, entryID)
	if err != nil {
		return nil, err
	}
	h := newHeader(m.opts, contract.CreateOptions{CWD: src.Header().CWD, ParentSession: sessionID, ForkedFromEntryID: entryID})
	s := newSess(h, m.opts, nil)
	for _, e := range path {
		s.load(e)
	}
	m.mu.Lock()
	m.sessions[h.ID] = s
	m.mu.Unlock()
	return s, nil
}

// List implements contract.SessionStore.
func (m *Memory) List(ctx context.Context, f contract.ListFilter) ([]contract.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	all := make([]*sess, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	var out []contract.SessionSummary
	for _, s := range all {
		sum := summarize(s, "")
		if f.CWD == "" || sum.CWD == f.CWD {
			out = append(out, sum)
		}
	}
	sortSummaries(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func newHeader(opts Options, o contract.CreateOptions) contract.SessionHeader {
	return contract.SessionHeader{
		Type: "session", Version: contract.SessionFormatVersion, ID: opts.NewID(), CWD: o.CWD,
		Timestamp: contract.EntryTime(opts.Clock().UnixMilli()), ParentSession: o.ParentSession, ForkedFromEntryID: o.ForkedFromEntryID,
	}
}

// forkPath validates a fork point and returns the path to copy.
func forkPath(src contract.Session, entryID string) ([]contract.SessionEntry, error) {
	if entryID == "" {
		return nil, fmt.Errorf("session: fork needs an entry ID")
	}
	path, err := src.PathTo(entryID)
	if err != nil {
		return nil, err
	}
	if problem := unansweredCalls(path); problem != "" {
		return nil, fmt.Errorf("session: cannot fork at %s: %s; fork at its last tool result instead", entryID, problem)
	}
	return path, nil
}

// summarize builds a listing entry from a loaded session.
func summarize(s *sess, path string) contract.SessionSummary {
	h := s.Header()
	sum := contract.SessionSummary{ID: h.ID, Path: path, CWD: h.CWD, CreatedAt: h.Timestamp.Millis(), UpdatedAt: h.Timestamp.Millis(), ParentSession: h.ParentSession}
	for _, e := range s.Entries() {
		sum.UpdatedAt = max(sum.UpdatedAt, e.Base().Timestamp.Millis())
		switch e := e.(type) {
		case *contract.MessageEntry:
			sum.MessageCount++
			if u, ok := e.Message.(*contract.UserMessage); ok && sum.FirstUserText == "" {
				sum.FirstUserText = firstLineOf(u.Content.Text())
			}
		case *contract.SessionInfoEntry:
			sum.Name = strings.TrimSpace(e.Name) // the latest wins; an empty name clears it, as in pi
		}
	}
	return sum
}

func sortSummaries(s []contract.SessionSummary) {
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].UpdatedAt != s[j].UpdatedAt {
			return s[i].UpdatedAt > s[j].UpdatedAt
		}
		return s[i].ID < s[j].ID
	})
}
