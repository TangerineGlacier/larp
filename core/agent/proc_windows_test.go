//go:build windows

package agent

import "golang.org/x/sys/windows"

func processExists(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h) //nolint:errcheck
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

// osPID turns a shell PID variable ("$!") into an expression that yields the Windows PID.
// Git Bash (MSYS) numbers processes itself, and those numbers mean nothing to OpenProcess;
// /proc/<pid>/winpid holds the real one.
func osPID(v string) string { return "$(cat /proc/" + v + "/winpid)" }
