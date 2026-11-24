// Package report formats inventory for people.
package report

import (
	"fmt"
	"io"
	"sort"
	"text/tabwriter"

	"example.com/inventory/inventory"
)

// Line is one row of a report.
type Line struct {
	SKU, Name, Warehouse string
	Quantity             int
}

// Lines returns a line per item of s, in the store's order.
func Lines(s *inventory.Store) []Line {
	var out []Line
	for _, it := range s.Items() {
		out = append(out, Line{SKU: it.SKU, Name: it.Name, Warehouse: it.Warehouse, Quantity: it.Qty})
	}
	return out
}

// Table writes lines as an aligned text table with a header.
func Table(w io.Writer, lines []Line) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SKU\tNAME\tWAREHOUSE\tQTY")
	for _, l := range lines {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", l.SKU, l.Name, l.Warehouse, l.Quantity)
	}
	return tw.Flush()
}

// Totals returns the units per SKU across warehouses, as lines with an empty warehouse,
// sorted by SKU.
func Totals(s *inventory.Store) []Line {
	sum := map[string]*Line{}
	for _, it := range s.Items() {
		l := sum[it.SKU]
		if l == nil {
			l = &Line{SKU: it.SKU, Name: it.Name}
			sum[it.SKU] = l
		}
		l.Quantity += it.Qty
	}
	out := make([]Line, 0, len(sum))
	for _, l := range sum {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SKU < out[j].SKU })
	return out
}
