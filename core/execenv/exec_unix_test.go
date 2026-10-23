//go:build !windows

package execenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseStat(t *testing.T) {
	cases := []struct {
		in    string
		state byte
		pgrp  int
		ok    bool
	}{
		{"123 (sleep) Z 1 456 456 0 -1", 'Z', 456, true},
		{"7 (my (odd) name) S 1 7 7", 'S', 7, true},
		{"7 (x) S 1", 0, 0, false},
		{"no paren", 0, 0, false},
		{"7 (x) SS 1 2", 0, 0, false},
		{"7 (x) S 1 notanumber", 0, 0, false},
	}
	for _, c := range cases {
		state, pgrp, ok := parseStat([]byte(c.in))
		if state != c.state || pgrp != c.pgrp || ok != c.ok {
			t.Errorf("parseStat(%q) = %c %d %v", c.in, state, pgrp, ok)
		}
	}
}

func TestOnlyZombies(t *testing.T) {
	defer func(d string) { procDir = d }(procDir)
	procDir = t.TempDir()
	proc := func(pid, stat string) {
		if err := os.MkdirAll(filepath.Join(procDir, pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(procDir, pid, "stat"), []byte(stat), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	proc("10", "10 (sh) Z 1 10 10")
	proc("11", "11 (sleep) Z 1 10 10")
	proc("20", "20 (other) S 1 20 20")
	proc("21", "21 (bad")
	if err := os.MkdirAll(filepath.Join(procDir, "self"), 0o755); err != nil { // not a PID
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(procDir, "30"), 0o755); err != nil { // exited: no stat
		t.Fatal(err)
	}
	if !onlyZombies(10) {
		t.Error("group 10 has only zombies")
	}
	if onlyZombies(20) {
		t.Error("group 20 has a running process")
	}
	if onlyZombies(99) {
		t.Error("an empty group is not 'only zombies'")
	}
	proc("12", "12 (child) R 10 10 10")
	if onlyZombies(10) {
		t.Error("group 10 now has a running member")
	}
	procDir = filepath.Join(procDir, "missing")
	if onlyZombies(10) {
		t.Error("no proc filesystem")
	}
}
