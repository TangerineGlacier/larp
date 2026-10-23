//go:build race

package builtin

// raceEnabled relaxes timing budgets: the race detector slows code down 2-10x.
const raceEnabled = true
