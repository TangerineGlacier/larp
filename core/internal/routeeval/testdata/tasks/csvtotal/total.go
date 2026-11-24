package task

// Total sums the column named column in CSV text whose first row is a header. Fields may be
// quoted and contain commas. Blank lines are skipped. A value that is not a number is an error
// naming its line (counting the header as line 1); a missing column is an error.
func Total(csvText, column string) (float64, error) {
	return 0, nil
}
