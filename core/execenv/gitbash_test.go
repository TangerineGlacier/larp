package execenv

import "runtime"

// gitBashForTests reports the POSIX shell available on Windows ("" if none); on other
// platforms it is always the system shell.
func gitBashForTests() string {
	if runtime.GOOS != "windows" {
		return "/bin/sh"
	}
	sh, _ := shellCommand("")
	if sh == "cmd.exe" {
		return ""
	}
	return sh
}
