//go:build !windows

package agent

import (
	"bytes"
	"os"
	"strconv"
	"syscall"
)

// processExists reports whether pid is a running process; a zombie (exited, not yet
// reaped, as in a container without an init process) counts as gone.
func processExists(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true // no /proc (macOS): the signal check is all there is
	}
	i := bytes.LastIndexByte(b, ')')
	return i < 0 || i+2 >= len(b) || b[i+2] != 'Z'
}

// osPID turns a shell PID variable ("$!") into an expression that yields the operating
// system's PID for it. On Unix they are the same.
func osPID(v string) string { return v }
