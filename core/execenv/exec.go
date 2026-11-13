package execenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Tunables, variables so tests can shorten them.
var (
	// killGrace is how long a cancelled process tree gets to exit after SIGTERM before it
	// is killed outright.
	killGrace = 2 * time.Second
	// pipeDrainDelay bounds how long Exec waits for output pipes after the process exits.
	// A background grandchild can hold them open forever; it is left running.
	pipeDrainDelay = 500 * time.Millisecond
)

// Exec implements contract.ExecEnv. Cancelling ctx or hitting opts.Timeout kills the whole
// process tree before Exec returns. Background processes that outlive a normally exiting
// command are left running.
func (l *Local) Exec(ctx context.Context, spec contract.ExecSpec, opts contract.ExecOptions) (contract.ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return contract.ExecResult{}, err
	}
	name, args, err := l.command(spec)
	if err != nil {
		return contract.ExecResult{}, err
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	var timedOut atomic.Bool
	if opts.Timeout > 0 {
		t := time.AfterFunc(opts.Timeout, func() {
			timedOut.Store(true)
			cancelRun()
		})
		defer t.Stop()
	}

	cmd := exec.Command(name, args...)
	cmd.Dir = opts.Dir
	if cmd.Dir == "" {
		cmd.Dir = l.cwd
	}
	cmd.Env = append(os.Environ(), opts.Env...)
	if opts.Stdin != nil {
		cmd.Stdin = &bytesReader{b: opts.Stdin}
	} // nil Stdin reads from the null device, never the terminal
	stdout, stderr := NewChunkWriter(opts.OnStdout), NewChunkWriter(opts.OnStderr)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = pipeDrainDelay
	tree := prepareTree(cmd, spec)

	if err := cmd.Start(); err != nil {
		tree.release()
		return contract.ExecResult{}, fmt.Errorf("start %s: %w", name, err)
	}
	if err := tree.attach(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		tree.release()
		return contract.ExecResult{}, fmt.Errorf("track process tree: %w", err)
	}

	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	var waitErr error
	cancelled := false
	select {
	case waitErr = <-waitDone:
	case <-runCtx.Done():
		cancelled = true
		tree.terminate()
		grace := time.NewTimer(killGrace)
		select {
		case waitErr = <-waitDone:
		case <-grace.C: // the process ignored the polite request
			tree.kill()
			waitErr = <-waitDone
		}
		grace.Stop()
	}
	if cancelled {
		tree.reap(killGrace)
	}
	tree.release()
	stdout.Flush()
	stderr.Flush()

	res := contract.ExecResult{ExitCode: -1}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
		res.Signal = signalName(cmd.ProcessState)
	}
	if tree.wasKilled() {
		res.ExitCode = -1
	}
	if cancelled {
		if ctx.Err() != nil {
			res.Aborted = true
		} else {
			res.TimedOut = timedOut.Load()
		}
	}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) && !errors.Is(waitErr, exec.ErrWaitDelay) && !cancelled {
		return res, waitErr
	}
	return res, nil
}

// command turns an ExecSpec into an executable and arguments.
func (l *Local) command(spec contract.ExecSpec) (string, []string, error) {
	switch {
	case spec.Shell != "" && spec.File != "":
		return "", nil, errors.New("exec: set either Shell or File, not both")
	case spec.Shell != "":
		sh, args := shellCommand(spec.Shell)
		return sh, args, nil
	case spec.File != "":
		return spec.File, spec.Args, nil
	default:
		return "", nil, errors.New("exec: nothing to run (Shell and File are empty)")
	}
}

// Shell returns the shell Exec uses for ExecSpec.Shell commands on this machine.
func Shell() string {
	sh, _ := shellCommand("")
	return sh
}

type bytesReader struct{ b []byte }

func (r *bytesReader) Read(p []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.b)
	r.b = r.b[n:]
	return n, nil
}

// ChunkWriter forwards output to fn in chunks that never split a UTF-8 sequence, as
// contract.ExecOptions.OnStdout/OnStderr require. An incomplete trailing sequence is held
// until more bytes arrive or Flush is called. Other ExecEnv implementations can use it.
type ChunkWriter struct {
	mu   sync.Mutex
	fn   func([]byte)
	tail []byte
}

// NewChunkWriter returns a ChunkWriter that calls fn; a nil fn discards output.
func NewChunkWriter(fn func([]byte)) *ChunkWriter { return &ChunkWriter{fn: fn} }

// Write implements io.Writer. It never fails.
func (w *ChunkWriter) Write(p []byte) (int, error) {
	if w.fn == nil {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	buf := append(append(make([]byte, 0, len(w.tail)+len(p)), w.tail...), p...)
	cut := completePrefix(buf)
	if cut > 0 {
		chunk := make([]byte, cut)
		copy(chunk, buf[:cut])
		w.fn(chunk)
	}
	w.tail = append(w.tail[:0:0], buf[cut:]...)
	return len(p), nil
}

// Flush delivers any held bytes (an invalid or truncated sequence at end of output).
func (w *ChunkWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fn != nil && len(w.tail) > 0 {
		w.fn(w.tail)
		w.tail = nil
	}
}

// completePrefix returns the length of the longest prefix of b that does not end inside
// a UTF-8 sequence. Invalid bytes count as complete (they are passed through).
func completePrefix(b []byte) int {
	// Look back at most utf8.UTFMax-1 bytes for the start of the last rune.
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		c := b[i]
		if c < utf8.RuneSelf {
			return len(b) // ASCII: everything up to here is complete
		}
		if utf8.RuneStart(c) {
			need := 0
			switch {
			case c&0xE0 == 0xC0:
				need = 2
			case c&0xF0 == 0xE0:
				need = 3
			case c&0xF8 == 0xF0:
				need = 4
			default:
				return len(b) // invalid lead byte: pass through
			}
			if len(b)-i < need {
				return i // the last rune is incomplete: hold it back
			}
			return len(b)
		}
	}
	return len(b)
}
