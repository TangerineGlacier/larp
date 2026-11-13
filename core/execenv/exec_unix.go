//go:build !windows

package execenv

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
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

// wasKilled is always false on Unix: a process killed by a signal already has exit code -1.
func (t *procTree) wasKilled() bool { return false }

// waitGroupGone polls until no live process is left in the group or d elapses.
func waitGroupGone(pgid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) || onlyZombies(pgid) {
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

// procDir is the proc filesystem (a variable for tests).
var procDir = "/proc"

// onlyZombies reports whether every process in the group has exited but is not yet
// reaped. Orphans are reaped by init; in a container without an init process they stay
// zombies forever, and without this check every aborted command would wait out the full
// grace period. It reads /proc (Linux); elsewhere it reports false.
func onlyZombies(pgid int) bool {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return false
	}
	found := false
	for _, e := range entries {
		if e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		b, err := os.ReadFile(procDir + "/" + e.Name() + "/stat")
		if err != nil {
			continue // the process just exited
		}
		state, group, ok := parseStat(b)
		if !ok || group != pgid {
			continue
		}
		if state != 'Z' {
			return false
		}
		found = true
	}
	return found
}

// parseStat extracts the state and process group from a /proc/<pid>/stat line:
// "pid (comm) state ppid pgrp ...". The command name may contain spaces and parentheses.
func parseStat(b []byte) (state byte, pgrp int, ok bool) {
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, 0, false
	}
	fields := strings.Fields(string(b[i+1:]))
	if len(fields) < 3 || len(fields[0]) != 1 {
		return 0, 0, false
	}
	pgrp, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, 0, false
	}
	return fields[0][0], pgrp, true
}
