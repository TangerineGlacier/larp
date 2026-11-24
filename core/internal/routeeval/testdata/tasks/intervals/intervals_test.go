package task

import (
	"reflect"
	"testing"
)

func TestMerge(t *testing.T) {
	in := []Interval{{8, 10}, {1, 3}, {2, 6}, {15, 18}, {10, 12}, {18, 18}}
	orig := append([]Interval(nil), in...)
	want := []Interval{{1, 6}, {8, 12}, {15, 18}}
	if got := Merge(in); !reflect.DeepEqual(got, want) {
		t.Errorf("Merge = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Error("Merge modified its argument")
	}
	if got := Merge([]Interval{{1, 4}, {2, 3}}); !reflect.DeepEqual(got, []Interval{{1, 4}}) {
		t.Errorf("contained: %v", got)
	}
	if got := Merge(nil); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
}
