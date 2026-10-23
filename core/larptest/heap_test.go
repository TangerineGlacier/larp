package larptest

import "testing"

var sink []byte

func TestPeakHeap(t *testing.T) {
	// Other tests share the heap, so only a lower bound is reliable: while 64 MB is
	// live, the sampled peak must be at least that.
	peak := PeakHeap(func() {
		sink = make([]byte, 64<<20)
		for i := range sink {
			sink[i] = 1
		}
	})
	sink = nil
	if peak < 64<<20 {
		t.Errorf("peak %d MB while 64 MB was live", peak>>20)
	}
}
