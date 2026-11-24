package inventory

import (
	"errors"
	"testing"
)

func TestAddAndRemove(t *testing.T) {
	s := NewStore()
	if err := s.Define("A-1", "Widget"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("A-1", "north", 5); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("A-1", "north", 2); err != nil {
		t.Fatal(err)
	}
	if got := s.Quantity("A-1", "north"); got != 3 {
		t.Errorf("quantity %d, want 3", got)
	}
	if err := s.Remove("A-1", "north", 4); !errors.Is(err, ErrNotEnough) {
		t.Errorf("removing too much: %v", err)
	}
	if err := s.Add("B-2", "north", 1); !errors.Is(err, ErrUnknownSKU) {
		t.Errorf("unknown SKU: %v", err)
	}
}

func TestRemoveLastUnit(t *testing.T) {
	s := NewStore()
	_ = s.Define("A-1", "Widget")
	_ = s.Add("A-1", "north", 2)
	_ = s.Add("A-1", "south", 1)
	if err := s.Remove("A-1", "north", 2); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Items()); n != 1 {
		t.Errorf("%d items after the north stock ran out, want 1 (south)", n)
	}
	if ws := s.Warehouses(); len(ws) != 1 || ws[0] != "south" {
		t.Errorf("warehouses %v, want [south]", ws)
	}
}

func TestSeeded(t *testing.T) {
	s, err := Seeded()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Total("BLT-100"); got != 1540 {
		t.Errorf("BLT-100 total %d, want 1540", got)
	}
}
