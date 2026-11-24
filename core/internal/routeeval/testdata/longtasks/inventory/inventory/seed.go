package inventory

// Seed is a sample catalogue and its stock, for demos and tests: SKU, name, warehouse, units.
var Seed = []struct {
	SKU, Name, Warehouse string
	Units                int
}{
	{"BLT-100", "Hex bolt M6x20", "north", 1200},
	{"BLT-100", "Hex bolt M6x20", "south", 340},
	{"BLT-110", "Hex bolt M8x30", "north", 860},
	{"BLT-110", "Hex bolt M8x30", "east", 75},
	{"NUT-200", "Hex nut M6", "north", 2400},
	{"NUT-200", "Hex nut M6", "south", 15},
	{"NUT-210", "Hex nut M8", "east", 990},
	{"WSH-300", "Flat washer 6mm", "north", 5000},
	{"WSH-300", "Flat washer 6mm", "south", 4200},
	{"WSH-310", "Spring washer 8mm", "east", 8},
	{"SCR-400", "Wood screw 4x40", "north", 310},
	{"SCR-400", "Wood screw 4x40", "east", 42},
	{"SCR-410", "Drywall screw 3.5x25", "south", 6100},
	{"ANC-500", "Wall anchor 6mm", "north", 3},
	{"ANC-500", "Wall anchor 6mm", "south", 270},
	{"BRK-600", "Shelf bracket 150mm", "east", 64},
	{"BRK-610", "Corner bracket 40mm", "north", 12},
	{"HNG-700", "Butt hinge 75mm", "south", 140},
	{"HNG-710", "Piano hinge 1m", "east", 4},
	{"GLU-800", "Wood glue 250ml", "north", 55},
}

// Seeded returns a store holding Seed.
func Seeded() (*Store, error) {
	s := NewStore()
	for _, r := range Seed {
		if err := s.Define(r.SKU, r.Name); err != nil {
			return nil, err
		}
		if err := s.Add(r.SKU, r.Warehouse, r.Units); err != nil {
			return nil, err
		}
	}
	return s, nil
}
