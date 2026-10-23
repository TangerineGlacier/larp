package builtin

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/larptest"
)

// writeBigFile writes about size bytes of numbered 64-byte lines and returns the line count.
func writeBigFile(t testing.TB, path string, size int) int {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	pad := strings.Repeat("x", 50)
	n := 0
	for written := 0; written < size; n++ {
		k, _ := fmt.Fprintf(w, "%012d %s\n", n+1, pad)
		written += k
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestReadNearEndOf100MBFile is the CORE-049 budget: under a second, without holding the
// file in memory. Numbers are recorded in docs/perf.md.
func TestReadNearEndOf100MBFile(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: writes a 100 MB file")
	}
	te := newEnv(t)
	lines := writeBigFile(t, te.path("big.log"), 100<<20)
	args := fmt.Sprintf(`{"path":"big.log","offset":%d,"limit":20}`, lines-10)
	var elapsed time.Duration
	var text string
	peak := larptest.PeakHeap(func() {
		start := time.Now()
		res := te.call(Read(), args)
		elapsed = time.Since(start)
		text = res.Content.Text()
	})
	if !strings.Contains(text, fmt.Sprintf("%012d", lines)) {
		t.Fatalf("last line missing:\n%s", text)
	}
	t.Logf("read near the end of 100 MB: %s, peak heap %d MB", elapsed, peak>>20)
	if elapsed > time.Second && !raceEnabled {
		t.Errorf("took %s (budget 1 s)", elapsed)
	}
	if peak > 50<<20 {
		t.Errorf("peak heap %d MB: the file was held in memory", peak>>20)
	}
}
