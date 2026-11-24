package kvstore

import (
	"strings"
	"testing"
)

func TestSetGetDelete(t *testing.T) {
	s := New(nil)
	_ = s.Set("a", "1")
	_ = s.Set("b", "2")
	_ = s.Delete("a")
	if _, ok := s.Get("a"); ok {
		t.Error("a was deleted")
	}
	if v, ok := s.Get("b"); !ok || v != "2" {
		t.Errorf("b = %q, %v", v, ok)
	}
	if s.Len() != 1 {
		t.Errorf("Len = %d", s.Len())
	}
}

func TestReplay(t *testing.T) {
	var log strings.Builder
	s := New(&log)
	_ = s.Set("greeting", "hello world")
	_ = s.Set("quote", `she said "hi"`)
	_ = s.Set("multi", "line one\nline two")
	_ = s.Set("gone", "x")
	_ = s.Delete("gone")
	r, err := Replay(strings.NewReader(log.String()), nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"greeting": "hello world", "quote": `she said "hi"`, "multi": "line one\nline two"} {
		if v, ok := r.Get(k); !ok || v != want {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, want)
		}
	}
	if r.Len() != 3 {
		t.Errorf("Len = %d, want 3", r.Len())
	}
}
