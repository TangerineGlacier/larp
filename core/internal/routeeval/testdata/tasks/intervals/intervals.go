package task

// Interval is a closed range [Start, End].
type Interval struct{ Start, End int }

// Merge returns the union of the intervals, sorted by start, with overlapping or touching
// intervals ([1,3] and [3,5]) merged. It does not modify its argument.
func Merge(in []Interval) []Interval {
	return nil
}
