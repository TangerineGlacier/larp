package task

import (
	"strconv"
	"strings"
)

// Compare returns -1, 0 or 1 as version a is lower than, equal to or higher than b, by
// Semantic Versioning precedence. Versions look like 1.2.3, 1.2.3-rc.1 or 1.2.3+build.5.
func Compare(a, b string) int {
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ac, apre, ahas := strings.Cut(a, "-")
	bc, bpre, bhas := strings.Cut(b, "-")
	if c := fields(strings.Split(ac, "."), strings.Split(bc, ".")); c != 0 {
		return c
	}
	switch {
	case !ahas && !bhas:
		return 0
	case !ahas:
		return 1
	case !bhas:
		return -1
	}
	return fields(strings.Split(apre, "."), strings.Split(bpre, "."))
}

func fields(a, b []string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		x, xerr := strconv.Atoi(a[i])
		y, yerr := strconv.Atoi(b[i])
		switch {
		case xerr == nil && yerr == nil:
			if x != y {
				return cmp(x, y)
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			if c := strings.Compare(a[i], b[i]); c != 0 {
				return c
			}
		}
	}
	return cmp(len(a), len(b))
}

func cmp(x, y int) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}
