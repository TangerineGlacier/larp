package task

import "sort"

// Interval is a closed range [Start, End].
type Interval struct{ Start, End int }

// Merge returns the union of the intervals, sorted by start, with overlapping or touching
// intervals ([1,3] and [3,5]) merged. It does not modify its argument.
func Merge(in []Interval) []Interval {
	s := append([]Interval(nil), in...)
	sort.Slice(s, func(i, j int) bool { return s[i].Start < s[j].Start })
	var out []Interval
	for _, iv := range s {
		if n := len(out); n > 0 && iv.Start <= out[n-1].End {
			if iv.End > out[n-1].End {
				out[n-1].End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}
