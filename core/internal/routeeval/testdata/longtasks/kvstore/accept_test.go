package kvstore

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAcceptExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	s := New(nil)
	s.Now = func() time.Time { return now }
	_ = s.SetTTL("session", "abc", 10*time.Second)
	_ = s.Set("keep", "1")
	if v, ok := s.Get("session"); !ok || v != "abc" {
		t.Fatalf("before expiry: %q, %v", v, ok)
	}
	now = now.Add(11 * time.Second)
	if _, ok := s.Get("session"); ok {
		t.Error("expired key still returned")
	}
	if s.Len() != 1 {
		t.Errorf("Len = %d after expiry, want 1", s.Len())
	}
	_ = s.SetTTL("t", "v", time.Second)
	_ = s.Set("t", "w")
	now = now.Add(time.Hour)
	if v, ok := s.Get("t"); !ok || v != "w" {
		t.Errorf("Set after SetTTL should clear the expiry: %q, %v", v, ok)
	}
}

func TestAcceptKeys(t *testing.T) {
	now := time.Unix(0, 0)
	s := New(nil)
	s.Now = func() time.Time { return now }
	for _, k := range []string{"user:2", "user:1", "order:9", "user:10"} {
		_ = s.Set(k, "x")
	}
	_ = s.SetTTL("user:3", "x", time.Second)
	now = now.Add(2 * time.Second)
	if got, want := s.Keys("user:"), []string{"user:1", "user:10", "user:2"}; !slices.Equal(got, want) {
		t.Errorf("Keys(user:) = %v, want %v", got, want)
	}
	if got := s.Keys(""); len(got) != 4 {
		t.Errorf("Keys() = %v", got)
	}
}

func TestAcceptCompact(t *testing.T) {
	var log strings.Builder
	s := New(&log)
	for i := 0; i < 50; i++ {
		_ = s.Set("counter", strings.Repeat("x", i))
	}
	_ = s.Set("b key", "with space")
	_ = s.Set("a", "1")
	_ = s.Set("tmp", "x")
	_ = s.Delete("tmp")
	var out strings.Builder
	if err := s.Compact(&out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], `set "a"`) || !strings.HasPrefix(lines[1], `set "b key"`) {
		t.Errorf("compacted log:\n%s", out.String())
	}
	r, err := Replay(strings.NewReader(out.String()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := r.Get("counter"); v != strings.Repeat("x", 49) || r.Len() != 3 {
		t.Errorf("replayed: counter %d bytes, Len %d", len(v), r.Len())
	}
}

func TestAcceptBatch(t *testing.T) {
	var log strings.Builder
	s := New(&log)
	_ = s.Set("a", "1")
	err := s.Batch(func(tx *Tx) error {
		tx.Set("b", "2")
		if v, ok := tx.Get("b"); !ok || v != "2" {
			t.Errorf("tx.Get(b) = %q, %v", v, ok)
		}
		tx.Delete("a")
		if _, ok := tx.Get("a"); ok {
			t.Error("tx.Get(a) after tx.Delete")
		}
		if _, ok := s.Get("b"); ok {
			t.Error("a write is visible before the commit")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("a"); ok {
		t.Error("a not deleted")
	}
	if v, _ := s.Get("b"); v != "2" {
		t.Error("b not set")
	}
	boom := errors.New("boom")
	before := log.String()
	if err := s.Batch(func(tx *Tx) error { tx.Set("c", "3"); return boom }); !errors.Is(err, boom) {
		t.Errorf("Batch = %v", err)
	}
	if _, ok := s.Get("c"); ok || log.String() != before {
		t.Error("a failed batch changed the store or the log")
	}
	r, err := Replay(strings.NewReader(log.String()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("a"); ok || r.Len() != 1 {
		t.Errorf("replayed batch: Len %d", r.Len())
	}
}
