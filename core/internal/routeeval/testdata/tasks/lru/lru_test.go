package task

import "testing"

func TestLRU(t *testing.T) {
	c := New(2)
	c.Put("a", 1)
	c.Put("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("Get(a) = %d, %v", v, ok)
	}
	c.Put("c", 3) // b is the least recently used
	if _, ok := c.Get("b"); ok {
		t.Error("b was not evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Error("a was evicted")
	}
	c.Put("a", 10) // an update is a use
	c.Put("d", 4)  // c is the least recently used
	if _, ok := c.Get("c"); ok {
		t.Error("c was not evicted")
	}
	if v, _ := c.Get("a"); v != 10 || c.Len() != 2 {
		t.Errorf("a = %d, len %d", v, c.Len())
	}
	one := New(0)
	one.Put("x", 1)
	one.Put("y", 2)
	if _, ok := one.Get("x"); ok || one.Len() != 1 {
		t.Error("capacity 1")
	}
}
