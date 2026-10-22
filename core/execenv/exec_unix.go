//go:build !windows

package execenv

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// procTree tracks a command's process group so the whole tree can be killed.
type procTree struct {
	pgid int
}

func prepareTree(cmd *exec.Cmd, _ contract.ExecSpec) *procTree {
	// A new process group: the child and everything it spawns can be signalled at once.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return &procTree{}
}

func (t *procTree) attach(p *os.Process) error {
	t.pgid = p.Pid // with Setpgid the group ID is the leader's PID
	return nil
}

// terminate asks every process in the group to exit.
func (t *procTree) terminate() {
	if t.pgid > 0 {
		_ = syscall.Kill(-t.pgid, syscall.SIGTERM)
	}
}

// kill kills every process in the group immediately.
func (t *procTree) kill() {
	if t.pgid > 0 {
		_ = syscall.Kill(-t.pgid, syscall.SIGKILL)
	}
}

// reap waits up to grace for the group to disappear, then kills what is left and waits
// for that to take effect, so no process of the tree survives Exec.
func (t *procTree) reap(grace time.Duration) {
	if t.pgid <= 0 {
		return
	}
	if waitGroupGone(t.pgid, grace) {
		return
	}
	t.kill()
	waitGroupGone(t.pgid, time.Second)
}

func (t *procTree) release() {}

// waitGroupGone polls until no process is left in the group or d elapses.
func waitGroupGone(pgid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func signalName(ps *os.ProcessState) string {
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return ws.Signal().String()
	}
	return ""
}

// shellCommand runs cmd with the user's shell if it is bash, zsh, or sh, else /bin/sh.
func shellCommand(cmd string) (string, []string) {
	sh := "/bin/sh"
	if user := os.Getenv("SHELL"); user != "" {
		switch filepath.Base(user) {
		case "bash", "zsh", "sh":
			if fi, err := os.Stat(user); err == nil && !fi.IsDir() {
				sh = user
			}
		}
	}
	return sh, []string{"-c", cmd}
}
