package task

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Total sums the column named column in CSV text whose first row is a header. Fields may be
// quoted and contain commas. Blank lines are skipped. A value that is not a number is an error
// naming its line (counting the header as line 1); a missing column is an error.
func Total(csvText, column string) (float64, error) {
	r := csv.NewReader(strings.NewReader(csvText))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return 0, err
	}
	col := -1
	for i, h := range header {
		if strings.TrimSpace(h) == column {
			col = i
		}
	}
	if col < 0 {
		return 0, fmt.Errorf("no column %q", column)
	}
	total := 0.0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return 0, err
		}
		line, _ := r.FieldPos(0)
		if col >= len(rec) {
			return 0, fmt.Errorf("line %d: no %s", line, column)
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(rec[col]), 64)
		if err != nil {
			return 0, fmt.Errorf("line %d: %w", line, err)
		}
		total += v
	}
}
