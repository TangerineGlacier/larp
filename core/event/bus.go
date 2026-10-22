package event

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"sync"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Bus stamps events with metadata and delivers them to every consumer: synchronous
// callbacks (Subscribe), iterators (Events, Stream.All), and channels (Chan, Stream.Chan).
//
// Emit is safe to call from many goroutines. Stamping and delivery happen under one lock,
// so every consumer sees events in Seq order. Callbacks run on the emitting goroutine while
// that lock is held: they must be fast and must not call Emit. Slow consumers should use
// an iterator or a channel, which buffer without limit and never block the emitter.
type Bus struct {
	clock    func() time.Time
	devCheck bool

	deliver sync.Mutex // serializes stamping and dispatch
	seq     int64

	mu        sync.Mutex // guards subs, streams, closed
	subs      []*subscriber
	streams   map[*Stream]struct{}
	closed    bool
	nextSubID int64
}

type subscriber struct {
	id       int64
	fn       func(contract.Event)
	reported bool // a panic has been reported for this subscriber
}

// Option configures a Bus.
type Option func(*Bus)

// WithClock sets the clock used for EventMeta.TS (for deterministic tests).
func WithClock(clock func() time.Time) Option { return func(b *Bus) { b.clock = clock } }

// WithSeqStart makes the first event's Seq start+1 instead of 1, so a consumer that moves
// from one bus to another (an RPC server replacing its agent) sees Seq keep increasing.
func WithSeqStart(start int64) Option { return func(b *Bus) { b.seq = max(start, 0) } }

// WithDevChecks makes Emit panic if an event does not survive a JSON round trip unchanged.
// It defaults to true when the LARP_DEV environment variable is "1".
func WithDevChecks(on bool) Option { return func(b *Bus) { b.devCheck = on } }

// New returns an empty Bus.
func New(opts ...Option) *Bus {
	b := &Bus{clock: time.Now, devCheck: os.Getenv("LARP_DEV") == "1", streams: map[*Stream]struct{}{}}
	for _, o := range opts {
		o(b)
	}
	return b
}

// Seq returns the Seq of the last emitted event (or the start set by WithSeqStart).
func (b *Bus) Seq() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seq
}

// Emit stamps e with the next Seq, the current time, and runID, then delivers it. Emitting
// on a closed Bus does nothing.
func (b *Bus) Emit(runID string, e contract.Event) {
	b.deliver.Lock()
	defer b.deliver.Unlock()

	queue := []contract.Event{e}
	for len(queue) > 0 {
		ev := queue[0]
		queue = queue[1:]

		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return
		}
		b.seq++
		ev.SetMeta(contract.EventMeta{Seq: b.seq, TS: b.clock().UnixMilli(), RunID: runID})
		subs := append([]*subscriber(nil), b.subs...)
		streams := make([]*Stream, 0, len(b.streams))
		for s := range b.streams {
			streams = append(streams, s)
		}
		b.mu.Unlock()

		if b.devCheck {
			checkRoundTrip(ev)
		}
		for _, s := range streams {
			if s.push(ev) {
				b.mu.Lock()
				delete(b.streams, s)
				b.mu.Unlock()
			}
		}
		for _, sub := range subs {
			if msg, panicked := call(sub.fn, ev); panicked {
				b.mu.Lock()
				first := !sub.reported
				sub.reported = true
				b.mu.Unlock()
				if first {
					queue = append(queue, &contract.ErrorEvent{
						Message: fmt.Sprintf("event subscriber panicked on %s: %s", ev.Type(), msg),
						Source:  contract.SourceEngine,
						Code:    "subscriber_panic",
					})
				}
			}
		}
	}
}

func call(fn func(contract.Event), e contract.Event) (msg string, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			msg, panicked = fmt.Sprint(r), true
		}
	}()
	fn(e)
	return "", false
}

func checkRoundTrip(e contract.Event) {
	first, err := json.Marshal(e)
	if err != nil {
		panic(fmt.Sprintf("LARP_DEV: event %s does not marshal: %v", e.Type(), err))
	}
	back, err := contract.UnmarshalEvent(first)
	if err != nil {
		panic(fmt.Sprintf("LARP_DEV: event %s does not unmarshal: %v\n%s", e.Type(), err, first))
	}
	second, err := json.Marshal(back)
	if err != nil || !bytes.Equal(first, second) {
		panic(fmt.Sprintf("LARP_DEV: event %s changes in a JSON round trip\n1: %s\n2: %s", e.Type(), first, second))
	}
}

// Subscribe calls fn synchronously for every event emitted after it returns, in
// subscription order. A panic in fn is recovered; the first one per subscriber is reported
// as a non-fatal ErrorEvent. The returned function unsubscribes and is safe to call more
// than once.
func (b *Bus) Subscribe(fn func(contract.Event)) (unsubscribe func()) {
	b.mu.Lock()
	b.nextSubID++
	id := b.nextSubID
	b.subs = append(b.subs, &subscriber{id: id, fn: fn})
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			for i, s := range b.subs {
				if s.id == id {
					b.subs = append(b.subs[:i:i], b.subs[i+1:]...)
					return
				}
			}
		})
	}
}

// NewStream registers a buffered stream of every event emitted from now on. If runID is
// non-empty, the stream receives only that run's events and ends after its AgentEnd.
// Release it with Close if it is not consumed to the end.
func (b *Bus) NewStream(runID string) *Stream {
	s := &Stream{bus: b, runID: runID, notify: make(chan struct{}, 1)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		s.ended = true
		return s
	}
	b.streams[s] = struct{}{}
	return s
}

// Events returns an iterator over every event emitted after the call. It ends when ctx is
// done, the Bus is closed, or the loop breaks.
func (b *Bus) Events(ctx context.Context) iter.Seq[contract.Event] {
	s := b.NewStream("")
	stop := context.AfterFunc(ctx, s.Close)
	return func(yield func(contract.Event) bool) {
		defer stop()
		defer s.Close()
		for e := range s.All(ctx) {
			if !yield(e) {
				return
			}
		}
	}
}

// Chan returns a channel of every event emitted after the call. It is closed when ctx is
// done or the Bus is closed (after buffered events are delivered). A goroutine feeds it
// until then.
func (b *Bus) Chan(ctx context.Context) <-chan contract.Event {
	return b.NewStream("").Chan(ctx)
}

// RunEvents returns a stream of one run's events that ends after the run's AgentEnd.
// Create it before the run's first event is emitted.
func (b *Bus) RunEvents(runID string) *Stream { return b.NewStream(runID) }

// Close ends every stream (after their buffered events) and drops later events.
// Subscribers are not called after Close returns.
func (b *Bus) Close() {
	b.deliver.Lock() // wait for an in-flight Emit
	defer b.deliver.Unlock()
	b.mu.Lock()
	b.closed = true
	streams := b.streams
	b.streams = map[*Stream]struct{}{}
	b.subs = nil
	b.mu.Unlock()
	for s := range streams {
		s.end()
	}
}

// Stream is a buffered sequence of events. Its buffer grows without limit, so the emitter
// never blocks; consume it or Close it.
type Stream struct {
	bus    *Bus
	runID  string
	notify chan struct{}

	mu    sync.Mutex
	buf   []contract.Event
	ended bool
}

// push appends e if it belongs to the stream and reports whether the stream just ended.
func (s *Stream) push(e contract.Event) (ended bool) {
	if s.runID != "" && e.Meta().RunID != s.runID {
		return false
	}
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return true
	}
	s.buf = append(s.buf, e)
	if s.runID != "" && e.Type() == contract.EventAgentEnd {
		s.ended = true
		ended = true
	}
	s.mu.Unlock()
	s.wake()
	return ended
}

func (s *Stream) wake() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Stream) end() {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	s.wake()
}

// Close unregisters the stream. Buffered events can still be read; then it ends.
func (s *Stream) Close() {
	s.bus.mu.Lock()
	delete(s.bus.streams, s)
	s.bus.mu.Unlock()
	s.end()
}

// next returns the next event, waiting for one. ok is false when the stream has ended and
// is drained, or ctx is done.
func (s *Stream) next(ctx context.Context) (e contract.Event, ok bool) {
	for {
		s.mu.Lock()
		if len(s.buf) > 0 {
			e = s.buf[0]
			s.buf[0] = nil
			s.buf = s.buf[1:]
			s.mu.Unlock()
			return e, true
		}
		ended := s.ended
		s.mu.Unlock()
		if ended {
			return nil, false
		}
		select {
		case <-s.notify:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// All returns an iterator over the stream. It ends when the stream ends, ctx is done, or
// the loop breaks; breaking or ctx ending also closes the stream.
func (s *Stream) All(ctx context.Context) iter.Seq[contract.Event] {
	return func(yield func(contract.Event) bool) {
		for {
			e, ok := s.next(ctx)
			if !ok {
				if ctx.Err() != nil {
					s.Close()
				}
				return
			}
			if !yield(e) {
				s.Close()
				return
			}
		}
	}
}

// Chan feeds the stream into a channel from a goroutine. The channel is closed when the
// stream ends (after its buffer drains) or ctx is done.
func (s *Stream) Chan(ctx context.Context) <-chan contract.Event {
	ch := make(chan contract.Event)
	go func() {
		defer close(ch)
		defer s.Close()
		for {
			e, ok := s.next(ctx)
			if !ok {
				return
			}
			select {
			case ch <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}
