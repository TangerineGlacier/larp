//go:build !windows

package execenv

import (
	"bytes"
	"os"
	"strconv"
	"syscall"
)

// processAlive reports whether pid is a running process. A zombie (exited but not yet
// reaped, as happens to orphans in a container without an init process) counts as dead.
func processAlive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	return !isZombie(pid)
}

// isZombie reads the process state from /proc (Linux); elsewhere it reports false.
func isZombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	i := bytes.LastIndexByte(b, ')') // the command name may contain spaces
	return i >= 0 && i+2 < len(b) && b[i+2] == 'Z'
}

func killPID(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }

// osPID turns a shell PID variable ("$!", "$$") into an expression that yields the
// operating system's PID for it. On Unix they are the same.
func osPID(v string) string { return v }
