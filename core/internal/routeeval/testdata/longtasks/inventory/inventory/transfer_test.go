package inventory

import (
	"errors"
	"testing"
)

func TestAcceptTransfer(t *testing.T) {
	s := NewStore()
	_ = s.Define("A-1", "Widget")
	_ = s.Add("A-1", "north", 5)
	if err := s.Transfer("A-1", "north", "south", 3); err != nil {
		t.Fatal(err)
	}
	if n, m := s.Quantity("A-1", "north"), s.Quantity("A-1", "south"); n != 2 || m != 3 {
		t.Errorf("after moving 3: north %d, south %d; want 2, 3", n, m)
	}
	if err := s.Transfer("A-1", "north", "south", 3); !errors.Is(err, ErrNotEnough) {
		t.Errorf("moving more than there is: %v", err)
	}
	if n, m := s.Quantity("A-1", "north"), s.Quantity("A-1", "south"); n != 2 || m != 3 {
		t.Errorf("a failed transfer changed the stock: north %d, south %d", n, m)
	}
	if err := s.Transfer("A-1", "east", "south", 1); !errors.Is(err, ErrNotEnough) {
		t.Errorf("moving from an empty warehouse: %v", err)
	}
	if err := s.Transfer("A-1", "north", "south", 0); !errors.Is(err, ErrInvalidQuantity) {
		t.Errorf("moving zero: %v", err)
	}
	if err := s.Transfer("A-1", "north", "east", 2); err != nil {
		t.Fatal(err)
	}
	for _, it := range s.Items() {
		if it.Warehouse == "north" {
			t.Errorf("north is empty but still listed: %+v", it)
		}
		if it.Quantity <= 0 {
			t.Errorf("an empty item is listed: %+v", it)
		}
	}
}
