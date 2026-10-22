package teabridge

import (
	"context"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Source is anything that can stream engine events to a channel, such as *agent.Agent.
type Source interface {
	Chan(ctx context.Context) <-chan contract.Event
}

// EventMsg carries one engine event into Bubble Tea's Update.
type EventMsg struct {
	Event contract.Event
}

// ClosedMsg reports that the event stream ended (the subscription or agent was closed).
// Do not call Next again after receiving it.
type ClosedMsg struct{}

// Option configures a subscription.
type Option func(*Sub)

// Coalesce merges consecutive text or thinking deltas for the same message and block that
// arrive within d into one EventMsg, so a streaming view re-renders once per frame rather
// than once per token. A merged delta carries the metadata of the last delta it absorbed.
// 16ms (about 60 fps) is a good value.
func Coalesce(d time.Duration) Option { return func(s *Sub) { s.window = d } }

// Sub is a subscription to an event source for one Bubble Tea program.
//
// Use it the Elm way: return sub.Next() from Init, and again from Update after each
// EventMsg. Next blocks inside the command goroutine Bubble Tea runs, never in Update.
//
//	func (m model) Init() tea.Cmd { return m.sub.Next() }
//	func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
//		switch msg := msg.(type) {
//		case teabridge.EventMsg:
//			m.apply(msg.Event)
//			return m, m.sub.Next()
//		case teabridge.ClosedMsg:
//			return m, nil
//		}
//		return m, nil
//	}
type Sub struct {
	ch     <-chan contract.Event
	cancel context.CancelFunc
	window time.Duration

	mu      sync.Mutex // one Next at a time
	pending contract.Event
}

// Subscribe starts a buffered subscription. Events emitted after this call are delivered.
func Subscribe(src Source, opts ...Option) *Sub {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Sub{ch: src.Chan(ctx), cancel: cancel}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Close ends the subscription; a pending Next then returns ClosedMsg.
func (s *Sub) Close() { s.cancel() }

// Next returns a command that waits for the next event.
func (s *Sub) Next() tea.Cmd {
	return func() tea.Msg { return s.next() }
}

func (s *Sub) next() tea.Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := s.pending
	s.pending = nil
	if first == nil {
		e, ok := <-s.ch
		if !ok {
			return ClosedMsg{}
		}
		first = e
	}
	if s.window <= 0 || !isDelta(first) {
		return EventMsg{Event: first}
	}
	merged := first
	timer := time.NewTimer(s.window)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return EventMsg{Event: merged}
		case e, ok := <-s.ch:
			if !ok {
				return EventMsg{Event: merged} // ClosedMsg follows on the next call
			}
			if m, ok := merge(merged, e); ok {
				merged = m
				continue
			}
			s.pending = e
			return EventMsg{Event: merged}
		}
	}
}

func isDelta(e contract.Event) bool {
	switch e.(type) {
	case *contract.TextDelta, *contract.ThinkingDelta:
		return true
	}
	return false
}

// merge appends b to a when both are deltas of the same kind, message, and block.
func merge(a, b contract.Event) (contract.Event, bool) {
	switch x := a.(type) {
	case *contract.TextDelta:
		y, ok := b.(*contract.TextDelta)
		if !ok || y.MessageID != x.MessageID || y.Index != x.Index {
			return nil, false
		}
		return &contract.TextDelta{EventMeta: y.EventMeta, MessageID: x.MessageID, Index: x.Index, Delta: x.Delta + y.Delta}, true
	case *contract.ThinkingDelta:
		y, ok := b.(*contract.ThinkingDelta)
		if !ok || y.MessageID != x.MessageID || y.Index != x.Index {
			return nil, false
		}
		return &contract.ThinkingDelta{EventMeta: y.EventMeta, MessageID: x.MessageID, Index: x.Index, Delta: x.Delta + y.Delta}, true
	}
	return nil, false
}
