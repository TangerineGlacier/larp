// Package docker is a contract.ExecEnv that runs tools inside a container (CORE-053).
package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
)

// Tunables, variables so tests can shorten them.
var (
	// killGrace is how long a cancelled process tree gets after SIGTERM before SIGKILL.
	killGrace = 2 * time.Second
	// pipeDrainDelay bounds how long Exec waits for output after the docker client exits.
	pipeDrainDelay = 500 * time.Millisecond
)

// Env is a contract.ExecEnv that runs everything inside a running container through
// the docker CLI (`docker exec`), so the built-in tools work unchanged against a sandbox.
// It is a reference implementation of the ExecEnv seam.
//
// The container needs a POSIX sh, GNU coreutils and findutils (stat, readlink, mktemp,
// find -printf), and /proc: the golang and debian images qualify; busybox images do not.
// Paths are container paths.
//
// Differences from execenv.Local: a command killed by a signal is recognized from its exit
// status (129–159 means signal status-128, as docker reports it), so a command that
// exits with such a status itself is reported as killed.
type Env struct {
	docker    string // the docker binary
	container string
	cwd       string
	home      string
	tmp       string
}

var _ contract.ExecEnv = (*Env)(nil)

// New returns an env for a running container with cwd (a container path) as the working
// directory.
func New(ctx context.Context, container, cwd string) (*Env, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return nil, fmt.Errorf("docker: docker CLI: %w", err)
	}
	d := &Env{docker: bin, container: container}
	out, code, stderr, err := d.sh(ctx, nil, `cd -P -- "$1" && pwd && printf '%s\n%s\n' "$HOME" "${TMPDIR:-/tmp}"`, cwd)
	if err != nil {
		return nil, fmt.Errorf("docker: docker exec in %s: %w", container, err)
	}
	if code != 0 {
		return nil, fmt.Errorf("docker: working directory %s in container %s: %s", cwd, container, strings.TrimSpace(stderr))
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 3 {
		return nil, fmt.Errorf("docker: unexpected container response %q", out)
	}
	d.cwd, d.home, d.tmp = path.Clean(cwd), lines[1], lines[2]
	return d, nil
}

// sh runs a sh script in the container with args as $1, $2, … and returns stdout, the
// exit code, and stderr. err is set only if docker itself could not run.
func (d *Env) sh(ctx context.Context, stdin io.Reader, script string, args ...string) ([]byte, int, string, error) {
	argv := append([]string{"exec", "-i", d.container, "sh", "-c", script, "sh"}, args...)
	cmd := exec.CommandContext(ctx, d.docker, argv...)
	if stdin == nil {
		stdin = bytes.NewReader(nil)
	}
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stdout.Bytes(), 0, stderr.String(), nil
	case ctx.Err() != nil:
		return nil, -1, "", ctx.Err()
	case errors.As(err, &exitErr):
		if c := exitErr.ExitCode(); c >= 125 && c <= 127 { // docker failed, or sh is missing; scripts never use these
			return nil, -1, "", fmt.Errorf("docker: %s", strings.TrimSpace(stderr.String()))
		}
		return stdout.Bytes(), exitErr.ExitCode(), stderr.String(), nil
	default:
		return nil, -1, "", err
	}
}

// Exit codes the helper scripts use to report errors.
const (
	codeNotExist = 2
	codePerm     = 3
	codeIsDir    = 4
	codeNotDir   = 5
)

// fsError turns a helper script's failure into an error wrapping the fs sentinels.
func fsError(op, p string, code int, stderr string) error {
	msg := strings.TrimSpace(stderr)
	var err error
	switch {
	case code == codeNotExist || strings.Contains(msg, "No such file"):
		err = fs.ErrNotExist
	case code == codePerm || strings.Contains(msg, "Permission denied"):
		err = fs.ErrPermission
	case code == codeIsDir:
		err = errors.New("is a directory")
	case code == codeNotDir || strings.Contains(msg, "Not a directory"):
		err = errors.New("not a directory")
	default:
		err = fmt.Errorf("exit status %d: %s", code, msg)
	}
	return &fs.PathError{Op: op, Path: p, Err: err}
}

// checkRead is a script prefix that reports a missing, unreadable or directory $1.
const checkRead = `[ -e "$1" ] || exit 2; [ -d "$1" ] && exit 4; [ -r "$1" ] || exit 3; `

// CWD implements contract.ExecEnv.
func (d *Env) CWD() string { return d.cwd }

// OS implements contract.ExecEnv.
func (d *Env) OS() string { return "linux" }

// ResolvePath implements contract.ExecEnv, with container (POSIX) path rules.
func (d *Env) ResolvePath(p string) (string, error) {
	switch {
	case strings.TrimSpace(p) == "":
		return "", errors.New("path is empty")
	case strings.ContainsRune(p, 0):
		return "", errors.New("path contains a NUL byte")
	case p == "~" || strings.HasPrefix(p, "~/"):
		if d.home == "" {
			return "", errors.New("cannot expand ~: home directory unknown")
		}
		return path.Join(d.home, p[1:]), nil
	case path.IsAbs(p):
		return path.Clean(p), nil
	}
	return path.Join(d.cwd, p), nil
}

// Realpath implements contract.ExecEnv.
func (d *Env) Realpath(ctx context.Context, p string) (string, error) {
	const script = `p=$1; rest=
while [ ! -e "$p" ] && [ "$p" != / ]; do rest="/${p##*/}$rest"; p=${p%/*}; [ -z "$p" ] && p=/; done
r=$(readlink -f -- "$p") || exit 1
printf '%s%s' "$r" "$rest"`
	out, code, stderr, err := d.sh(ctx, nil, script, path.Clean(p))
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fsError("realpath", p, code, stderr)
	}
	return path.Clean(string(out)), nil
}

// ReadFile implements contract.ExecEnv.
func (d *Env) ReadFile(ctx context.Context, p string) ([]byte, error) {
	out, code, stderr, err := d.sh(ctx, nil, checkRead+`exec cat -- "$1"`, p)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fsError("read", p, code, stderr)
	}
	return out, nil
}

// OpenFile implements contract.ExecEnv. The file is streamed from the container.
func (d *Env) OpenFile(ctx context.Context, p string) (io.ReadCloser, error) {
	if _, code, stderr, err := d.sh(ctx, nil, checkRead, p); err != nil {
		return nil, err
	} else if code != 0 {
		return nil, fsError("open", p, code, stderr)
	}
	cmd := exec.CommandContext(ctx, d.docker, "exec", d.container, "cat", "--", p)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cmdReader{ReadCloser: out, cmd: cmd}, nil
}

// cmdReader closes the pipe and reaps the process.
type cmdReader struct {
	io.ReadCloser
	cmd *exec.Cmd
}

// Close implements io.Closer.
func (r *cmdReader) Close() error {
	_ = r.ReadCloser.Close()
	_ = r.cmd.Process.Kill() // stops a cat that is still writing
	_ = r.cmd.Wait()
	return nil
}

// WriteFile implements contract.ExecEnv with Local's semantics: writes go through
// symlinks to their targets, an existing file keeps its mode, and atomic writes rename
// a temporary file into place.
func (d *Env) WriteFile(ctx context.Context, p string, data []byte, opts contract.WriteOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := opts.Mode
	if mode == 0 {
		mode = 0o644
	}
	const script = `f=$1; mode=$2; mk=$3; atomic=$4
if [ -L "$f" ] && [ -e "$f" ]; then f=$(readlink -f -- "$f"); fi
d=$(dirname -- "$f")
if [ "$mk" = 1 ]; then mkdir -p -- "$d" || exit 3; fi
[ -e "$d" ] || exit 2
[ -d "$d" ] || exit 5
[ -d "$f" ] && exit 4
[ -e "$f" ] && mode=$(stat -c %a -- "$f")
if [ "$atomic" = 1 ]; then
  t=$(mktemp "$d/.$(basename -- "$f").larp-XXXXXX.tmp") || exit 3
  cat > "$t" || { rm -f -- "$t"; exit 3; }
  chmod "$mode" "$t" && mv -f -- "$t" "$f" || { rm -f -- "$t"; exit 3; }
else
  new=0; [ -e "$f" ] || new=1
  cat > "$f" || exit 3
  [ $new = 1 ] && chmod "$mode" "$f"
fi
exit 0`
	_, code, stderr, err := d.sh(ctx, bytes.NewReader(data), script, p, strconv.FormatUint(uint64(mode.Perm()), 8), flag(opts.MkdirAll), flag(opts.Atomic))
	if err != nil {
		return err
	}
	if code != 0 {
		return fsError("write", p, code, stderr)
	}
	return nil
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// Stat implements contract.ExecEnv.
func (d *Env) Stat(ctx context.Context, p string) (*contract.FileStat, error) {
	out, code, stderr, err := d.sh(ctx, nil, `[ -e "$1" ] || exit 2; exec stat -L -c '%F|%s|%Y|%a' -- "$1"`, p)
	if err != nil {
		return nil, err
	}
	if code == codeNotExist {
		return nil, nil
	}
	if code != 0 {
		return nil, fsError("stat", p, code, stderr)
	}
	return parseStatLine(strings.TrimSpace(string(out)))
}

// parseStatLine parses "type|size|mtime|octal perms" from stat -c '%F|%s|%Y|%a'.
func parseStatLine(line string) (*contract.FileStat, error) {
	f := strings.Split(line, "|")
	if len(f) != 4 {
		return nil, fmt.Errorf("unexpected stat output %q", line)
	}
	size, err1 := strconv.ParseInt(f[1], 10, 64)
	mtime, err2 := strconv.ParseInt(f[2], 10, 64)
	perm, err3 := strconv.ParseUint(f[3], 8, 32)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, fmt.Errorf("unexpected stat output %q: %w", line, err)
	}
	st := &contract.FileStat{Size: size, ModTime: time.Unix(mtime, 0), Mode: fs.FileMode(perm)}
	switch f[0] {
	case "regular file", "regular empty file":
		st.Type = contract.TypeFile
	case "directory":
		st.Type, st.Mode = contract.TypeDir, st.Mode|fs.ModeDir
	default:
		st.Type = contract.TypeOther
	}
	return st, nil
}

// ReadDir implements contract.ExecEnv.
func (d *Env) ReadDir(ctx context.Context, p string) ([]contract.DirEntry, error) {
	out, code, stderr, err := d.sh(ctx, nil,
		`[ -e "$1" ] || exit 2; [ -d "$1" ] || exit 5; [ -r "$1" ] || exit 3; exec find "$1" -mindepth 1 -maxdepth 1 -printf '%y|%s|%f\0'`, p)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fsError("readdir", p, code, stderr)
	}
	return parseDirEntries(out), nil
}

// parseDirEntries parses NUL-terminated "type|size|name" records from find -printf,
// sorted by name.
func parseDirEntries(out []byte) []contract.DirEntry {
	entries := []contract.DirEntry{}
	for _, rec := range bytes.Split(out, []byte{0}) {
		parts := strings.SplitN(string(rec), "|", 3)
		if len(parts) != 3 {
			continue
		}
		e := contract.DirEntry{Name: parts[2]}
		switch parts[0] {
		case "f":
			e.Type = contract.TypeFile
			e.Size, _ = strconv.ParseInt(parts[1], 10, 64)
		case "d":
			e.Type = contract.TypeDir
		case "l":
			e.Type = contract.TypeSymlink
		default:
			e.Type = contract.TypeOther
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries
}

// MkdirAll implements contract.ExecEnv.
func (d *Env) MkdirAll(ctx context.Context, p string) error {
	_, code, stderr, err := d.sh(ctx, nil, `[ -e "$1" ] && { [ -d "$1" ] && exit 0; exit 5; }; exec mkdir -p -- "$1"`, p)
	if err != nil {
		return err
	}
	if code != 0 {
		return fsError("mkdir", p, code, stderr)
	}
	return nil
}

// Remove implements contract.ExecEnv.
func (d *Env) Remove(ctx context.Context, p string) error {
	_, code, stderr, err := d.sh(ctx, nil,
		`[ -e "$1" ] || [ -L "$1" ] || exit 2; if [ -d "$1" ] && [ ! -L "$1" ]; then exec rmdir -- "$1"; fi; exec rm -f -- "$1"`, p)
	if err != nil {
		return err
	}
	if code != 0 {
		return fsError("remove", p, code, stderr)
	}
	return nil
}

// LookPath implements contract.ExecEnv, searching the container's PATH.
func (d *Env) LookPath(name string) (string, error) {
	out, code, _, err := d.sh(context.Background(), nil, `command -v -- "$1"`, name)
	if err != nil {
		return "", err
	}
	if code != 0 || len(bytes.TrimSpace(out)) == 0 {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return string(bytes.TrimSpace(out)), nil
}

// CreateTemp implements contract.ExecEnv: the file is created in the container's temp
// directory, and writes stream into it.
func (d *Env) CreateTemp(ctx context.Context, pattern string) (contract.TempFile, error) {
	prefix, suffix, _ := strings.Cut(pattern, "*")
	if strings.Contains(pattern, "/") {
		return nil, errors.New("pattern contains a path separator")
	}
	for range 10 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		p := path.Join(d.tmp, prefix+hex.EncodeToString(b[:])+suffix)
		_, code, stderr, err := d.sh(ctx, nil, `set -C; : > "$1"`, p) // noclobber: exclusive create
		if err != nil {
			return nil, err
		}
		if code == 0 {
			return d.openAppend(p)
		}
		if !strings.Contains(stderr, "exist") {
			return nil, fsError("createtemp", p, code, stderr)
		}
	}
	return nil, errors.New("createtemp: no unused name found")
}

func (d *Env) openAppend(p string) (contract.TempFile, error) {
	cmd := exec.Command(d.docker, "exec", "-i", d.container, "sh", "-c", `exec cat >> "$1"`, "sh", p)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &dockerTemp{WriteCloser: in, cmd: cmd, path: p, stderr: &stderr}, nil
}

type dockerTemp struct {
	io.WriteCloser
	cmd    *exec.Cmd
	path   string
	stderr *bytes.Buffer
}

// Path implements contract.TempFile.
func (t *dockerTemp) Path() string { return t.path }

// Close finishes the write and reports any error from the container.
func (t *dockerTemp) Close() error {
	cerr := t.WriteCloser.Close()
	if err := t.cmd.Wait(); err != nil {
		return fmt.Errorf("write %s: %w: %s", t.path, err, strings.TrimSpace(t.stderr.String()))
	}
	return cerr
}

// Exec implements contract.ExecEnv. Each command is tagged with a unique LARP_EXEC_ID
// environment variable; on cancellation or timeout every container process carrying it
// is sent SIGTERM, then SIGKILL after a grace period, because killing the docker client
// does not stop the process inside the container.
func (d *Env) Exec(ctx context.Context, spec contract.ExecSpec, opts contract.ExecOptions) (contract.ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return contract.ExecResult{}, err
	}
	var argv []string
	switch {
	case spec.Shell != "" && spec.File != "":
		return contract.ExecResult{}, errors.New("exec: set either Shell or File, not both")
	case spec.Shell != "":
		argv = []string{"sh", "-c", spec.Shell}
	case spec.File != "":
		argv = append([]string{spec.File}, spec.Args...)
	default:
		return contract.ExecResult{}, errors.New("exec: nothing to run (Shell and File are empty)")
	}
	var idb [8]byte
	_, _ = rand.Read(idb[:])
	id := hex.EncodeToString(idb[:])
	dir := opts.Dir
	if dir == "" {
		dir = d.cwd
	}
	args := []string{"exec", "-i", "-w", dir, "-e", "LARP_EXEC_ID=" + id}
	for _, kv := range opts.Env {
		args = append(args, "-e", kv)
	}
	args = append(append(args, d.container), argv...)

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	var timedOut atomic.Bool
	if opts.Timeout > 0 {
		t := time.AfterFunc(opts.Timeout, func() { timedOut.Store(true); cancelRun() })
		defer t.Stop()
	}
	cmd := exec.Command(d.docker, args...)
	cmd.Stdin = bytes.NewReader(opts.Stdin)
	stdout, stderr := execenv.NewChunkWriter(opts.OnStdout), execenv.NewChunkWriter(opts.OnStderr)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = pipeDrainDelay
	if err := cmd.Start(); err != nil {
		return contract.ExecResult{}, fmt.Errorf("start docker exec: %w", err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	var waitErr error
	cancelled := false
	select {
	case waitErr = <-waitDone:
	case <-runCtx.Done():
		cancelled = true
		d.signalTagged(id, "TERM")
		grace := time.NewTimer(killGrace)
		select {
		case waitErr = <-waitDone:
		case <-grace.C:
			d.signalTagged(id, "KILL")
			select {
			case waitErr = <-waitDone:
			case <-time.After(killGrace):
				_ = cmd.Process.Kill() // the docker client itself is stuck
				waitErr = <-waitDone
			}
		}
		grace.Stop()
		d.signalTagged(id, "KILL") // anything the tree left behind
	}
	stdout.Flush()
	stderr.Flush()

	res := contract.ExecResult{ExitCode: 0}
	var exitErr *exec.ExitError
	switch {
	case errors.As(waitErr, &exitErr):
		res.ExitCode = exitErr.ExitCode()
	case waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay):
		if !cancelled {
			return res, waitErr
		}
		res.ExitCode = -1
	}
	if res.ExitCode >= 129 && res.ExitCode <= 159 {
		res.Signal = syscall.Signal(res.ExitCode - 128).String()
		res.ExitCode = -1
	}
	if cancelled {
		if ctx.Err() != nil {
			res.Aborted = true
		} else {
			res.TimedOut = timedOut.Load()
		}
		if res.ExitCode >= 0 && res.Signal == "" && (res.Aborted || res.TimedOut) {
			res.ExitCode = -1
		}
	}
	return res, nil
}

// signalTagged sends sig to every container process whose environment has the tag.
func (d *Env) signalTagged(id, sig string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, _ = d.sh(ctx, nil, `for f in /proc/[0-9]*/environ; do
  if grep -qz "^LARP_EXEC_ID=$1\$" "$f" 2>/dev/null; then p=${f#/proc/}; kill -s "$2" "${p%/environ}" 2>/dev/null; fi
done; exit 0`, id, sig)
}
