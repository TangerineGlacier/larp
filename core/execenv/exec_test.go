package execenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// output collects Exec output safely.
type output struct {
	mu             sync.Mutex
	stdout, stderr bytes.Buffer
	chunks         [][]byte
}

func (o *output) opts() contract.ExecOptions {
	return contract.ExecOptions{
		OnStdout: func(b []byte) { o.mu.Lock(); o.stdout.Write(b); o.chunks = append(o.chunks, b); o.mu.Unlock() },
		OnStderr: func(b []byte) { o.mu.Lock(); o.stderr.Write(b); o.mu.Unlock() },
	}
}

func (o *output) out() string { o.mu.Lock(); defer o.mu.Unlock(); return o.stdout.String() }
func (o *output) err() string { o.mu.Lock(); defer o.mu.Unlock(); return o.stderr.String() }

func sh(cmd string) contract.ExecSpec { return contract.ExecSpec{Shell: cmd} }

func needPOSIXShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" && gitBashForTests() == "" {
		larptest.SkipMissing(t, "needs a POSIX shell (Git Bash) on Windows")
	}
}

// waitFor polls cond until it holds or d elapses.
func waitFor(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	var pid int
	if !waitFor(10*time.Second, func() bool {
		b, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil && pid > 0
	}) {
		t.Fatalf("pid file %s never appeared", path)
	}
	return pid
}

func TestExecOutputAndExitCode(t *testing.T) {
	needPOSIXShell(t)
	l, _ := newLocal(t)
	var o output
	res, err := l.Exec(bg, sh("echo out; echo err >&2; exit 3"), o.opts())
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 3 || res.TimedOut || res.Aborted || res.Signal != "" {
		t.Errorf("result %+v", res)
	}
	if o.out() != "out\n" || o.err() != "err\n" {
		t.Errorf("stdout %q stderr %q", o.out(), o.err())
	}
}

func TestExecFileArgsEnvDir(t *testing.T) {
	needPOSIXShell(t)
	l, dir := newLocal(t)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var o output
	opts := o.opts()
	opts.Dir, opts.Env = sub, []string{"LARP_TEST_VAR=hello world"}
	shell, _ := shellCommand("")
	res, err := l.Exec(bg, contract.ExecSpec{File: shell, Args: []string{"-c", `printf '%s|' "$LARP_TEST_VAR"; pwd`}}, opts)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	got := strings.TrimSpace(o.out())
	parts := strings.SplitN(got, "|", 2)
	if parts[0] != "hello world" {
		t.Errorf("env: %q", got)
	}
	if real, _ := filepath.EvalSymlinks(strings.TrimSpace(parts[1])); runtime.GOOS != "windows" && real != sub {
		t.Errorf("dir %q, want %q", parts[1], sub)
	}
	// Default directory is the CWD.
	var o2 output
	if _, err := l.Exec(bg, sh("pwd"), o2.opts()); err != nil {
		t.Fatal(err)
	}
	if real, _ := filepath.EvalSymlinks(strings.TrimSpace(o2.out())); runtime.GOOS != "windows" && real != dir {
		t.Errorf("default dir %q", o2.out())
	}
}

func TestExecStdin(t *testing.T) {
	needPOSIXShell(t)
	l, _ := newLocal(t)
	var o output
	opts := o.opts()
	opts.Stdin = []byte("piped input")
	if _, err := l.Exec(bg, sh("cat"), opts); err != nil || o.out() != "piped input" {
		t.Errorf("stdin: %q %v", o.out(), err)
	}
	// Without Stdin, a reading command sees EOF instead of hanging on the terminal.
	var o2 output
	start := time.Now()
	res, err := l.Exec(bg, sh("cat; echo done"), o2.opts())
	if err != nil || res.ExitCode != 0 || o2.out() != "done\n" || time.Since(start) > 5*time.Second {
		t.Errorf("no stdin: %+v %q %v", res, o2.out(), err)
	}
}

func TestExecSpecErrors(t *testing.T) {
	l, _ := newLocal(t)
	for name, spec := range map[string]contract.ExecSpec{
		"both":    {Shell: "true", File: "true"},
		"neither": {},
		"missing": {File: "/definitely/not/a/binary"},
	} {
		if _, err := l.Exec(bg, spec, contract.ExecOptions{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := l.Exec(ctx, sh("true"), contract.ExecOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled ctx: %v", err)
	}
	if Shell() == "" {
		t.Error("Shell() is empty")
	}
}

func TestExecTimeoutKills(t *testing.T) {
	needPOSIXShell(t)
	l, _ := newLocal(t)
	start := time.Now()
	res, err := l.Exec(bg, sh("sleep 30"), contract.ExecOptions{Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || res.Aborted || res.ExitCode != -1 || time.Since(start) > 5*time.Second {
		t.Errorf("result %+v after %s", res, time.Since(start))
	}
	if runtime.GOOS != "windows" && res.Signal == "" {
		t.Error("no signal reported for a killed process")
	}
}

// startTree runs a shell that starts a background grandchild, records both PIDs, and
// waits. It returns the PIDs and a function that waits for Exec's result.
func startTree(t *testing.T, ctx context.Context, l *Local, dir, prelude string) (shellPID, childPID int, wait func() contract.ExecResult) {
	t.Helper()
	ppid, cpid := filepath.Join(dir, "shell.pid"), filepath.Join(dir, "child.pid")
	script := prelude + `sleep 60 & echo ` + osPID("$!") + ` > "` + filepath.ToSlash(cpid) + `"; echo ` + osPID("$$") + ` > "` + filepath.ToSlash(ppid) + `"; wait`
	type result struct {
		res contract.ExecResult
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := l.Exec(ctx, sh(script), contract.ExecOptions{})
		done <- result{res, err}
	}()
	shellPID, childPID = readPID(t, ppid), readPID(t, cpid)
	t.Cleanup(func() { killPID(childPID); killPID(shellPID) })
	return shellPID, childPID, func() contract.ExecResult {
		select {
		case r := <-done:
			if r.err != nil {
				t.Fatalf("Exec: %v", r.err)
			}
			return r.res
		case <-time.After(15 * time.Second):
			t.Fatal("Exec did not return after cancellation")
			return contract.ExecResult{}
		}
	}
}

func TestExecAbortKillsWholeTree(t *testing.T) {
	needPOSIXShell(t)
	larptest.CheckNoLeaks(t)
	l, dir := newLocal(t)
	ctx, cancel := context.WithCancel(bg)
	shellPID, childPID, wait := startTree(t, ctx, l, dir, "")
	if !processAlive(childPID) {
		t.Fatal("grandchild not running before cancel")
	}
	cancel()
	res := wait()
	if !res.Aborted || res.TimedOut {
		t.Errorf("result %+v", res)
	}
	for name, pid := range map[string]int{"shell": shellPID, "grandchild": childPID} {
		if !waitFor(2*time.Second, func() bool { return !processAlive(pid) }) {
			t.Errorf("%s (pid %d) still alive after abort", name, pid)
		}
	}
}

// TestExecEscalatesToSIGKILL checks both escalation points with a helper process that
// really ignores SIGTERM: a command that does not exit (Exec's grace timer) and a
// process left in the group after the shell exits (reap).
func TestExecEscalatesToSIGKILL(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals are a POSIX concept; Windows terminates job objects outright")
	}
	needPOSIXShell(t)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	defer func(g time.Duration) { killGrace = g }(killGrace)
	killGrace = 200 * time.Millisecond
	cases := map[string]string{
		"foreground": `%[1]s exec "%[2]s"`,
		"background": `trap '' TERM; %[1]s "%[2]s" & wait`,
		// The shell dies on SIGTERM and the helper, holding no pipes, is left behind in
		// the group: reap kills it.
		"orphan": `%[1]s "%[2]s" >/dev/null 2>&1 & wait`,
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			l, dir := newLocal(t)
			pidFile := filepath.Join(dir, "helper.pid")
			env := fmt.Sprintf(`LARP_EXECENV_HELPER=ignore-term LARP_HELPER_PIDFILE="%s"`, filepath.ToSlash(pidFile))
			cmd := fmt.Sprintf(script, env, filepath.ToSlash(bin))
			ctx, cancel := context.WithCancel(bg)
			done := make(chan contract.ExecResult, 1)
			go func() {
				res, _ := l.Exec(ctx, sh(cmd), contract.ExecOptions{})
				done <- res
			}()
			pid := readPID(t, pidFile)
			t.Cleanup(func() { killPID(pid) })
			start := time.Now()
			cancel()
			select {
			case res := <-done:
				if !res.Aborted {
					t.Errorf("result %+v", res)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Exec did not return")
			}
			if d := time.Since(start); d < killGrace {
				t.Errorf("returned after %s, before the grace period: SIGTERM was not ignored, so escalation was not tested", d)
			}
			if !waitFor(2*time.Second, func() bool { return !processAlive(pid) }) {
				t.Errorf("helper %d survived SIGKILL escalation", pid)
			}
		})
	}
}

func TestExecReturnsWhileBackgroundChildHoldsPipe(t *testing.T) {
	needPOSIXShell(t)
	l, _ := newLocal(t)
	var o output
	start := time.Now()
	res, err := l.Exec(bg, sh("sleep 5 & echo $!"), o.opts())
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Exec waited %s for a background child's pipe", d)
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(o.out())); err == nil {
		killPID(pid)
	}
}

func TestExecManySpawnsLeakNothing(t *testing.T) {
	needPOSIXShell(t)
	larptest.CheckNoLeaks(t)
	l, _ := newLocal(t)
	before := openFDs()
	for range 200 {
		var o output
		if res, err := l.Exec(bg, sh("echo x"), o.opts()); err != nil || res.ExitCode != 0 {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if after := openFDs(); before >= 0 && after > before+5 {
		t.Errorf("open file descriptors grew from %d to %d", before, after)
	}
}

// openFDs counts this process's open file descriptors (-1 where unsupported).
func openFDs() int {
	for _, dir := range []string{"/dev/fd", "/proc/self/fd"} {
		if entries, err := os.ReadDir(dir); err == nil {
			return len(entries)
		}
	}
	return -1
}

func TestExecOutputChunksAreValidUTF8(t *testing.T) {
	needPOSIXShell(t)
	l, _ := newLocal(t)
	var o output
	// Emit a multi-byte character one byte at a time, with pauses so the bytes arrive in
	// separate reads.
	// Octal escapes: POSIX printf (e.g. dash) does not support \x escapes.
	script := `printf '\346'; sleep 0.05; printf '\227'; sleep 0.05; printf '\245'; printf '\360\237'; sleep 0.05; printf '\232\200\n'`
	if _, err := l.Exec(bg, sh(script), o.opts()); err != nil {
		t.Fatal(err)
	}
	if o.out() != "日🚀\n" {
		t.Errorf("output %q", o.out())
	}
	for _, c := range o.chunks {
		if !utf8.Valid(c) {
			t.Errorf("chunk %q splits a character", c)
		}
	}
}

func TestRuneWriter(t *testing.T) {
	var chunks []string
	w := NewChunkWriter(func(b []byte) { chunks = append(chunks, string(b)) })
	full := "a日本🚀b"
	for i := range len(full) { // one byte at a time
		_, _ = w.Write([]byte{full[i]})
	}
	w.Flush()
	if strings.Join(chunks, "") != full {
		t.Fatalf("reassembled %q", strings.Join(chunks, ""))
	}
	for _, c := range chunks {
		if !utf8.ValidString(c) {
			t.Errorf("chunk %q", c)
		}
	}
	chunks = nil
	_, _ = w.Write([]byte("ok\xe6\x97")) // ends inside a character
	w.Flush()                            // truncated tail is still delivered
	if strings.Join(chunks, "") != "ok\xe6\x97" || chunks[0] != "ok" {
		t.Errorf("flush: %q", chunks)
	}
	chunks = nil
	_, _ = w.Write([]byte("bad\xff\xfe"))
	if strings.Join(chunks, "") != "bad\xff\xfe" {
		t.Errorf("invalid bytes held back: %q", chunks)
	}
	n, err := NewChunkWriter(nil).Write([]byte("discarded"))
	if n != 9 || err != nil {
		t.Errorf("nil callback: %d %v", n, err)
	}
	NewChunkWriter(nil).Flush()
}

func TestCompletePrefix(t *testing.T) {
	cases := map[string]int{
		"":                 0,
		"abc":              3,
		"a\xe6":            1,
		"a\xe6\x97":        1,
		"a\xe6\x97\xa5":    4,
		"\xf0\x9f\x9a":     0,
		"\xf0\x9f\x9a\x80": 4,
		"\xc3":             0,
		"\xc3\xa9":         2,
		"\x80\x80\x80\x80": 4, // only continuation bytes: invalid, pass through
		"x\xff":            2,
	}
	for in, want := range cases {
		if got := completePrefix([]byte(in)); got != want {
			t.Errorf("completePrefix(%q) = %d, want %d", in, got, want)
		}
	}
}
