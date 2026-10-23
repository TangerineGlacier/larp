package larptest

import "testing"

var sink []byte

func TestPeakHeap(t *testing.T) {
	small := PeakHeap(func() {})
	big := PeakHeap(func() {
		sink = make([]byte, 64<<20)
		for i := range sink {
			sink[i] = 1
		}
	})
	sink = nil
	if big < small+60<<20 {
		t.Errorf("peak %d MB after a 64 MB allocation (baseline %d MB)", big>>20, small>>20)
	}
}
