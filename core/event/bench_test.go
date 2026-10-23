package event

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// benchEvent is a typical streaming event (a text delta).
func benchEvent() contract.Event {
	return &contract.TextDelta{MessageID: "msg_1", Index: 0, Delta: "hello "}
}

// BenchmarkBus emits to three subscribers: a callback, a channel consumer, and a run
// stream drained afterwards, which is what an RPC server with a TUI attached does.
// It reports events/s; the CORE-049 budget is 50k/s (docs/perf.md).
func BenchmarkBus(b *testing.B) {
	bus := New(WithClock(time.Now))
	var counted atomic.Int64
	bus.Subscribe(func(contract.Event) { counted.Add(1) })
	ch := bus.Chan(context.Background())
	drained := make(chan int)
	go func() {
		n := 0
		for range ch {
			n++
		}
		drained <- n
	}()
	stream := bus.RunEvents("r")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		bus.Emit("r", benchEvent())
	}
	b.StopTimer()
	bus.Close()
	if got := <-drained; got != b.N || counted.Load() != int64(b.N) {
		b.Fatalf("channel got %d, callback %d, want %d", got, counted.Load(), b.N)
	}
	n := 0
	for range stream.All(context.Background()) {
		n++
	}
	if n != b.N {
		b.Fatalf("stream got %d, want %d", n, b.N)
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "events/s")
}

// TestBusThroughput enforces the budget with a wide margin, outside -short and -race.
func TestBusThroughput(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing budget: not under -short or -race")
	}
	res := testing.Benchmark(BenchmarkBus)
	rate := float64(res.N) / res.T.Seconds()
	t.Logf("bus: %.0f events/s to 3 subscribers, %d B/op", rate, res.AllocedBytesPerOp())
	if rate < 50_000 {
		t.Errorf("%.0f events/s, budget 50k/s", rate)
	}
}
