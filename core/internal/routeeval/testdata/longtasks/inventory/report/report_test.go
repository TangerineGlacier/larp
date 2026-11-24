package report

import (
	"strings"
	"testing"

	"example.com/inventory/inventory"
)

func TestAcceptLowStock(t *testing.T) {
	s, err := inventory.Seeded()
	if err != nil {
		t.Fatal(err)
	}
	got := LowStock(s, 20)
	want := []string{"ANC-500@north=3", "BRK-610@north=12", "HNG-710@east=4", "NUT-200@south=15", "WSH-310@east=8"}
	if len(got) != len(want) {
		t.Fatalf("LowStock(20) = %v, want %v", got, want)
	}
	for i, l := range got {
		if s := l.SKU + "@" + l.Warehouse + "=" + itoa(l.Quantity); s != want[i] {
			t.Errorf("line %d = %s, want %s", i, s, want[i])
		}
	}
	if n := len(LowStock(s, 0)); n != 0 {
		t.Errorf("LowStock(0) has %d lines", n)
	}
}

func TestAcceptCSV(t *testing.T) {
	var b strings.Builder
	lines := []Line{{SKU: "A-1", Name: "Widget, large", Warehouse: "north", Quantity: 3}, {SKU: "B-2", Name: "Gadget", Warehouse: "south", Quantity: 10}}
	if err := CSV(&b, lines); err != nil {
		t.Fatal(err)
	}
	want := "sku,name,warehouse,quantity\nA-1,\"Widget, large\",north,3\nB-2,Gadget,south,10\n"
	if b.String() != want {
		t.Errorf("CSV:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestAcceptQuantityField(t *testing.T) {
	it := inventory.Item{SKU: "A-1", Quantity: 2}
	if it.Quantity != 2 {
		t.Fatal("Item.Quantity")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}
