package event

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func turn(n int) contract.Event { return &contract.TurnStart{Turn: n} }

func fixedClock() func() time.Time {
	t := time.UnixMilli(1792000000000)
	return func() time.Time { t = t.Add(time.Millisecond); return t }
}

func TestEmitStampsMeta(t *testing.T) {
	b := New(WithClock(fixedClock()))
	var got []contract.EventMeta
	b.Subscribe(func(e contract.Event) { got = append(got, e.Meta()) })
	b.Emit("r1", turn(1))
	b.Emit("r2", turn(2))
	want := []contract.EventMeta{{Seq: 1, TS: 1792000000001, RunID: "r1"}, {Seq: 2, TS: 1792000000002, RunID: "r2"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("meta = %+v, want %+v", got, want)
	}
}

func TestSeqStart(t *testing.T) {
	b := New(WithSeqStart(41))
	if b.Seq() != 41 {
		t.Fatalf("Seq() = %d before any event", b.Seq())
	}
	e := turn(1)
	b.Emit("r", e)
	if e.Meta().Seq != 42 || b.Seq() != 42 {
		t.Errorf("seq %d, Seq() %d", e.Meta().Seq, b.Seq())
	}
	if New(WithSeqStart(-5)).Seq() != 0 {
		t.Error("negative start not clamped")
	}
}

func TestSubscribeOrderAndUnsubscribe(t *testing.T) {
	b := New()
	var calls []string
	unA := b.Subscribe(func(contract.Event) { calls = append(calls, "a") })
	b.Subscribe(func(contract.Event) { calls = append(calls, "b") })
	unC := b.Subscribe(func(contract.Event) { calls = append(calls, "c") })
	b.Emit("r", turn(1))
	unA()
	unA() // idempotent
	unC()
	b.Emit("r", turn(2))
	if got := strings.Join(calls, ""); got != "abcb" {
		t.Errorf("calls = %q, want abcb", got)
	}
}

func TestSubscribeAndUnsubscribeInsideCallback(t *testing.T) {
	b := New()
	var late int
	var unsub func()
	unsub = b.Subscribe(func(contract.Event) {
		unsub() // must not deadlock
		b.Subscribe(func(contract.Event) { late++ })
	})
	b.Emit("r", turn(1)) // snapshot: the new subscriber does not get this event
	b.Emit("r", turn(2))
	if late != 1 {
		t.Errorf("late subscriber got %d events, want 1", late)
	}
}

func TestPanickingSubscriberIsIsolatedAndReportedOnce(t *testing.T) {
	b := New()
	var seen []contract.EventType
	b.Subscribe(func(e contract.Event) {
		if _, ok := e.(*contract.TurnStart); ok {
			panic("boom")
		}
	})
	b.Subscribe(func(e contract.Event) { seen = append(seen, e.Type()) })
	b.Emit("r", turn(1))
	b.Emit("r", turn(2))
	// turn 1, the error report, turn 2 (second panic not reported again)
	want := []contract.EventType{contract.EventTurnStart, contract.EventError, contract.EventTurnStart}
	if len(seen) != len(want) {
		t.Fatalf("seen %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("seen %v, want %v", seen, want)
		}
	}
}

func TestPanicReportContents(t *testing.T) {
	b := New()
	var errEv *contract.ErrorEvent
	b.Subscribe(func(e contract.Event) {
		if ee, ok := e.(*contract.ErrorEvent); ok {
			errEv = ee
			panic("again") // a panic while handling the report must not recurse
		}
		panic("first")
	})
	b.Emit("run9", turn(1))
	if errEv == nil {
		t.Fatal("no error event")
	}
	if errEv.Fatal || errEv.Source != contract.SourceEngine || errEv.Code != "subscriber_panic" ||
		!strings.Contains(errEv.Message, "first") || errEv.Meta().RunID != "run9" || errEv.Meta().Seq != 2 {
		t.Errorf("error event = %+v meta %+v", errEv, errEv.Meta())
	}
}

func TestEventsIteratorGetsOnlyLaterEvents(t *testing.T) {
	b := New()
	b.Emit("r", turn(1))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seq := b.Events(ctx)
	b.Emit("r", turn(2))
	b.Emit("r", turn(3))
	var got []int
	for e := range seq {
		got = append(got, e.(*contract.TurnStart).Turn)
		if len(got) == 2 {
			break
		}
	}
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("got %v, want [2 3]", got)
	}
	b.mu.Lock()
	n := len(b.streams)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("%d streams still registered after break", n)
	}
}

func TestEventsIteratorEndsOnContextAndClose(t *testing.T) {
	b := New()
	ctx, cancel := context.WithCancel(context.Background())
	seq := b.Events(ctx)
	done := make(chan int)
	go func() {
		n := 0
		for range seq {
			n++
		}
		done <- n
	}()
	b.Emit("r", turn(1))
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("iterator did not stop on cancel")
	}

	b2 := New()
	seq2 := b2.Events(context.Background())
	b2.Emit("r", turn(1))
	b2.Emit("r", turn(2))
	b2.Close()
	n := 0
	for range seq2 {
		n++
	}
	if n != 2 {
		t.Errorf("after Close, iterator drained %d events, want 2", n)
	}
}

func TestChanDeliversInOrderAndCloses(t *testing.T) {
	b := New()
	ch := b.Chan(context.Background())
	for i := 1; i <= 1000; i++ {
		b.Emit("r", turn(i)) // never blocks even though nobody reads yet
	}
	b.Close()
	i := 0
	for e := range ch {
		i++
		if e.(*contract.TurnStart).Turn != i {
			t.Fatalf("event %d out of order", i)
		}
	}
	if i != 1000 {
		t.Errorf("received %d events", i)
	}
}

func TestChanStopsOnCancel(t *testing.T) {
	b := New()
	ctx, cancel := context.WithCancel(context.Background())
	ch := b.Chan(ctx)
	b.Emit("r", turn(1))
	cancel()
	for range ch { // must close
	}
	b.mu.Lock()
	n := len(b.streams)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("%d streams registered after cancel", n)
	}
}

func TestRunEventsFiltersAndEndsAtAgentEnd(t *testing.T) {
	b := New()
	s := b.RunEvents("r2")
	b.Emit("r1", turn(1))
	b.Emit("r2", &contract.AgentStart{})
	b.Emit("r1", turn(2))
	b.Emit("r2", &contract.AgentEnd{})
	b.Emit("r2", turn(3)) // after agent_end: not delivered
	var got []contract.EventType
	for e := range s.All(context.Background()) {
		if e.Meta().RunID != "r2" {
			t.Errorf("got event of run %s", e.Meta().RunID)
		}
		got = append(got, e.Type())
	}
	if len(got) != 2 || got[0] != contract.EventAgentStart || got[1] != contract.EventAgentEnd {
		t.Errorf("got %v", got)
	}
	b.mu.Lock()
	_, still := b.streams[s]
	b.mu.Unlock()
	if still {
		t.Error("run stream still registered after agent_end")
	}
}

func TestRunStreamChan(t *testing.T) {
	b := New()
	s := b.RunEvents("r")
	b.Emit("r", &contract.AgentStart{})
	b.Emit("r", &contract.AgentEnd{})
	n := 0
	for range s.Chan(context.Background()) {
		n++
	}
	if n != 2 {
		t.Errorf("got %d events", n)
	}
}

func TestStreamCloseKeepsBufferedEvents(t *testing.T) {
	b := New()
	s := b.NewStream("")
	b.Emit("r", turn(1))
	s.Close()
	b.Emit("r", turn(2))
	n := 0
	for range s.All(context.Background()) {
		n++
	}
	if n != 1 {
		t.Errorf("got %d events, want the 1 buffered before Close", n)
	}
	s.push(turn(9)) // pushing to an ended stream is a no-op
	if len(s.buf) != 0 {
		t.Error("ended stream accepted an event")
	}
}

func TestAllStopsOnCancelledContext(t *testing.T) {
	b := New()
	s := b.NewStream("")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range s.All(ctx) {
		t.Fatal("yielded after cancel")
	}
	b.mu.Lock()
	n := len(b.streams)
	b.mu.Unlock()
	if n != 0 {
		t.Error("stream not closed after its context ended")
	}
}

func TestEmitAndStreamsAfterClose(t *testing.T) {
	b := New()
	called := false
	b.Subscribe(func(contract.Event) { called = true })
	b.Close()
	b.Emit("r", turn(1))
	if called {
		t.Error("subscriber called after Close")
	}
	for range b.NewStream("").All(context.Background()) {
		t.Fatal("stream created after Close yielded")
	}
}

func TestConcurrentEmittersKeepSeqOrder(t *testing.T) {
	b := New()
	var mu sync.Mutex
	var seqs []int64
	b.Subscribe(func(e contract.Event) {
		mu.Lock()
		seqs = append(seqs, e.Meta().Seq)
		mu.Unlock()
	})
	ch := b.Chan(context.Background())
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 250 {
				b.Emit("r", turn(g*1000+i))
			}
		}()
	}
	wg.Wait()
	b.Close()
	var chanSeqs []int64
	for e := range ch {
		chanSeqs = append(chanSeqs, e.Meta().Seq)
	}
	for name, list := range map[string][]int64{"subscriber": seqs, "channel": chanSeqs} {
		if len(list) != 2000 {
			t.Fatalf("%s got %d events", name, len(list))
		}
		for i, s := range list {
			if s != int64(i+1) {
				t.Fatalf("%s: event %d has seq %d", name, i, s)
			}
		}
	}
}

func TestDevChecks(t *testing.T) {
	b := New(WithDevChecks(true))
	b.Emit("r", turn(1)) // valid event: no panic
	for name, bad := range map[string]contract.Event{
		"unmarshalable": &contract.ToolCallEnd{Args: json.RawMessage(`{bad`)},
		"nil message":   &contract.MessageStart{},
	} {
		func() {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(r.(string), "LARP_DEV") {
					t.Errorf("%s: recover() = %v", name, r)
				}
			}()
			b.Emit("r", bad)
		}()
	}
	t.Setenv("LARP_DEV", "1")
	if !New().devCheck {
		t.Error("LARP_DEV=1 did not enable dev checks")
	}
}
