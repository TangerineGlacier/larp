//go:build windows

package execenv

import "golang.org/x/sys/windows"

const stillActive = 259

func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h) //nolint:errcheck
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

func killPID(pid int) {
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
		_ = windows.TerminateProcess(h, 1)
		_ = windows.CloseHandle(h)
	}
}

// osPID turns a shell PID variable ("$!", "$$") into an expression that yields the
// Windows PID. Git Bash (MSYS) numbers processes itself, and those numbers mean nothing to
// OpenProcess; /proc/<pid>/winpid holds the real one.
func osPID(v string) string { return "$(cat /proc/" + v + "/winpid)" }
