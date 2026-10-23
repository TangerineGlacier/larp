package larptest

import (
	"runtime"
	"sync"
	"time"
)

// PeakHeap runs fn and returns the highest live heap (runtime.MemStats.HeapAlloc) seen
// while it ran, sampled every few milliseconds. It is an approximation for memory-budget
// tests: short spikes between samples can be missed.
func PeakHeap(fn func()) uint64 {
	var (
		mu   sync.Mutex
		peak uint64
		ms   runtime.MemStats
	)
	sample := func() {
		runtime.ReadMemStats(&ms)
		mu.Lock()
		peak = max(peak, ms.HeapAlloc)
		mu.Unlock()
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		t := time.NewTicker(5 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				sample()
			}
		}
	}()
	sample()
	fn()
	sample()
	close(done)
	<-stopped
	mu.Lock()
	defer mu.Unlock()
	return peak
}
