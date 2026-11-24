// Package inventory keeps stock levels of products (SKUs) across warehouses.
package inventory

import "errors"

// Item is the stock of one SKU in one warehouse.
type Item struct {
	// SKU identifies the product, Name is its display name.
	SKU  string
	Name string
	// Warehouse is where the stock is.
	Warehouse string
	// Quantity is how many units there are. A stored item always has at least one.
	Quantity int
}

// Errors returned by the store; match them with errors.Is.
var (
	// ErrUnknownSKU is returned for a SKU that was never defined.
	ErrUnknownSKU = errors.New("unknown SKU")
	// ErrInvalidQuantity is returned for a quantity of zero or less.
	ErrInvalidQuantity = errors.New("quantity must be positive")
	// ErrNotEnough is returned when a warehouse holds fewer units than asked for.
	ErrNotEnough = errors.New("not enough stock")
	// ErrDuplicateSKU is returned when a SKU is defined twice with different names.
	ErrDuplicateSKU = errors.New("SKU already defined with another name")
)
