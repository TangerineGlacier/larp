package inventory

import (
	"fmt"
	"sort"
	"sync"
)

type key struct{ sku, warehouse string }

// Store holds stock levels per SKU and warehouse. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	items map[key]*Item
	names map[string]string // SKU -> name
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{items: map[key]*Item{}, names: map[string]string{}}
}

// Define registers a SKU and its name. Defining a SKU again with the same name is a no-op.
func (s *Store) Define(sku, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.names[sku]; ok {
		if old != name {
			return fmt.Errorf("define %s: %w", sku, ErrDuplicateSKU)
		}
		return nil
	}
	s.names[sku] = name
	return nil
}

// Add puts qty units of sku into warehouse.
func (s *Store) Add(sku, warehouse string, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("add %s: %w", sku, ErrInvalidQuantity)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ok := s.names[sku]
	if !ok {
		return fmt.Errorf("add %s: %w", sku, ErrUnknownSKU)
	}
	k := key{sku, warehouse}
	it := s.items[k]
	if it == nil {
		it = &Item{SKU: sku, Name: name, Warehouse: warehouse}
		s.items[k] = it
	}
	it.Quantity += qty
	return nil
}

// Remove takes qty units of sku out of warehouse. An item whose last unit is removed is
// deleted, so Items never lists empty stock.
func (s *Store) Remove(sku, warehouse string, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("remove %s: %w", sku, ErrInvalidQuantity)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key{sku, warehouse}
	it := s.items[k]
	if it == nil || it.Quantity < qty {
		return fmt.Errorf("remove %d of %s from %s: %w", qty, sku, warehouse, ErrNotEnough)
	}
	it.Quantity -= qty
	if it.Quantity == 0 {
		delete(s.items, k)
	}
	return nil
}

// Quantity returns the units of sku in warehouse, 0 when there are none.
func (s *Store) Quantity(sku, warehouse string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if it := s.items[key{sku, warehouse}]; it != nil {
		return it.Quantity
	}
	return 0
}

// Total returns the units of sku across all warehouses.
func (s *Store) Total(sku string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, it := range s.items {
		if k.sku == sku {
			n += it.Quantity
		}
	}
	return n
}

// Items returns a copy of every item, sorted by SKU and then by warehouse.
func (s *Store) Items() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Item, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SKU != out[j].SKU {
			return out[i].SKU < out[j].SKU
		}
		return out[i].Warehouse < out[j].Warehouse
	})
	return out
}

// Warehouses returns the warehouses that hold any stock, sorted.
func (s *Store) Warehouses() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for k := range s.items {
		seen[k.warehouse] = true
	}
	out := make([]string, 0, len(seen))
	for w := range seen {
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

// Transfer moves qty units of sku from one warehouse to another, all or nothing.
func (s *Store) Transfer(sku, from, to string, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("transfer %s: %w", sku, ErrInvalidQuantity)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.items[key{sku, from}]
	if src == nil || src.Quantity < qty {
		return fmt.Errorf("transfer %d of %s from %s: %w", qty, sku, from, ErrNotEnough)
	}
	src.Quantity -= qty
	if src.Quantity == 0 {
		delete(s.items, key{sku, from})
	}
	dst := s.items[key{sku, to}]
	if dst == nil {
		dst = &Item{SKU: sku, Name: s.names[sku], Warehouse: to}
		s.items[key{sku, to}] = dst
	}
	dst.Quantity += qty
	return nil
}
