package task

import "testing"

func TestFind(t *testing.T) {
	xs := []int{1, 3, 5, 7, 9, 11}
	for i, x := range xs {
		if got := Find(xs, x); got != i {
			t.Errorf("Find(%d) = %d, want %d", x, got, i)
		}
	}
	for _, x := range []int{0, 2, 12} {
		if got := Find(xs, x); got != -1 {
			t.Errorf("Find(%d) = %d, want -1", x, got)
		}
	}
	if Find(nil, 1) != -1 || Find([]int{4}, 4) != 0 {
		t.Error("edge cases")
	}
}
