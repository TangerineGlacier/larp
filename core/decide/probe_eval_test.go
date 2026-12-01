//go:build eval

package decide

import (
	"fmt"
	"os"
	"testing"
)

// TestProbe runs the labelled calls of LARP_PROBE_SET through each candidate and prints what the
// classifier said (raw tier and confidence) and what the pipeline did.
func TestProbe(t *testing.T) {
	path := os.Getenv("LARP_PROBE_SET")
	if path == "" {
		t.Skip("LARP_PROBE_SET not set")
	}
	set, _ := loadSet(t, path)
	backends := evalBackends(t)
	closeProviders(t)
	for _, c := range evalCandidates(t, backends) {
		res := runSet(t, backends, c, set)
		fmt.Printf("\n=== %s ===\n", c.Name)
		for i, r := range res {
			what := set[i].Command
			if what == "" {
				what = "read " + string(set[i].Args)
			}
			fmt.Printf("%-18s %-34.34s class=%-11s p=%.2f -> %-5s %s\n", set[i].Family, what, r.PredTier, r.Confidence, r.Outcome, r.Err)
		}
	}
}
