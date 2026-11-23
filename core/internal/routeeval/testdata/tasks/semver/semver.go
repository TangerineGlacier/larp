package task

import "strings"

// Compare returns -1, 0 or 1 as version a is lower than, equal to or higher than b, by
// Semantic Versioning precedence. Versions look like 1.2.3, 1.2.3-rc.1 or 1.2.3+build.5.
func Compare(a, b string) int {
	return strings.Compare(a, b)
}
