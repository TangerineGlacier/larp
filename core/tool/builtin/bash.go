package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// Bash limits.
const (
	bashDefaultTimeout = 120
	bashMaxTimeout     = 600
	bashHeadLines      = 200
	bashTailLines      = 1800
	bashUpdateEvery    = 100 * time.Millisecond // at most 10 ticks/s; ≤ 20 updates/s with two streams
	bashKeepInMemory   = 256 << 10
	bashHeadKeep       = 64 << 10
	bashTailKeep       = 64 << 10
)

const bashDescription = `Run a shell command in the working directory and return its combined stdout and stderr.

- Default timeout 120 seconds, at most 600 (timeoutSec). On timeout the whole process tree is killed.
- Long output is cut to the first 200 and last 1800 lines (50 KB); the full output is saved to a file whose path is reported.
- The result ends with [exit code: N]. A non-zero exit code is reported as an error. The exit code of a pipe is that of its last command ("go test ./... | tail" exits 0 when the tests fail); put "set -o pipefail;" first to see a failure earlier in the pipe.
- Commands run non-interactively (no terminal, no pager). Do not start editors or prompts; pass flags such as --yes or --no-pager instead.
- Prefer read, grep, find, and ls over cat, grep, find, and ls in the shell.`

var bashSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "command": {"type": "string", "minLength": 1, "description": "The shell command to run."},
    "timeoutSec": {"type": "integer", "minimum": 1, "maximum": 600, "description": "Timeout in seconds. Default 120."},
    "timeout": {"type": "integer", "minimum": 1, "maximum": 600, "description": "Same as timeoutSec (pi's name for it)."}
  },
  "required": ["command"],
  "additionalProperties": false
}`)

// bashEnv keeps commands from waiting on a pager or a credential prompt.
var bashEnv = []string{"PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0"}

type bashParams struct {
	Command    string `json:"command"`
	TimeoutSec int    `json:"timeoutSec"`
	Timeout    int    `json:"timeout"` // pi's name for TimeoutSec
}

// BashDetails is the bash tool's Details payload.
type BashDetails struct {
	// ExitCode is nil when the process was killed.
	ExitCode       *int   `json:"exitCode"`
	TimedOut       bool   `json:"timedOut"`
	Aborted        bool   `json:"aborted"`
	Truncated      bool   `json:"truncated"`
	FullOutputPath string `json:"fullOutputPath,omitempty"`
	DurationMs     int64  `json:"durationMs"`
	// PipeMasksFailure is set when the exit code is 0 but a pipe hid what looks like a failure
	// (go test ... | tail): the shell reports the last command of a pipe.
	PipeMasksFailure bool `json:"pipeMasksFailure,omitempty"`
}

// Bash returns the bash tool.
func Bash() contract.Tool {
	spec := contract.ToolSpec{Name: "bash", Description: bashDescription, InputSchema: bashSchema}
	return tool.New(spec, runBash).
		WithConcurrency(func(bashParams, *contract.ToolContext) contract.Concurrency { return tool.Exclusive() })
}

func runBash(ctx context.Context, p bashParams, tc *contract.ToolContext) (contract.ToolResult, error) {
	if tc == nil || tc.Env == nil {
		return tool.Fail(errNoEnv.Error()), nil
	}
	timeout := p.TimeoutSec
	if timeout <= 0 {
		timeout = p.Timeout
	}
	if timeout <= 0 {
		timeout = bashDefaultTimeout
	}
	out := &capture{ctx: ctx, env: tc.Env}
	stream := newStreamer(tc.Update)
	opts := contract.ExecOptions{
		Timeout:  time.Duration(timeout) * time.Second,
		Env:      bashEnv,
		OnStdout: func(b []byte) { out.write(b); stream.add("stdout", b) },
		OnStderr: func(b []byte) { out.write(b); stream.add("stderr", b) },
	}
	start := time.Now()
	res, err := tc.Env.Exec(ctx, contract.ExecSpec{Shell: p.Command}, opts)
	stream.stop()
	if err != nil {
		out.discard()
		return tool.Fail(fmt.Sprintf("Cannot run the command: %v", err)), nil
	}
	details := BashDetails{TimedOut: res.TimedOut, Aborted: res.Aborted, DurationMs: time.Since(start).Milliseconds()}
	if !res.TimedOut && !res.Aborted && res.ExitCode >= 0 {
		code := res.ExitCode
		details.ExitCode = &code
	}
	text, truncated, path := out.render(context.WithoutCancel(ctx))
	details.Truncated, details.FullOutputPath = truncated, path

	var status string
	switch {
	case res.TimedOut:
		status = fmt.Sprintf("Command timed out after %ds and was killed.", timeout)
	case res.Aborted:
		status = "Command aborted."
	case res.ExitCode < 0:
		status = fmt.Sprintf("[killed by signal: %s]", or(res.Signal, "unknown"))
	default:
		status = fmt.Sprintf("[exit code: %d]", res.ExitCode)
		if details.PipeMasksFailure = pipeMasksFailure(p.Command, text, res.ExitCode); details.PipeMasksFailure {
			status += "\n" + pipeNote
		}
	}
	if text == "" {
		text = "(no output)"
	}
	result := tool.Text(text + "\n\n" + status)
	result.IsError = details.ExitCode == nil || *details.ExitCode != 0
	return tool.WithDetails(result, details), nil
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// capture keeps command output with bounded memory. Up to bashKeepInMemory bytes are held
// whole; beyond that everything goes to a temp file and only a head and a rolling tail
// stay in memory.
type capture struct {
	ctx context.Context
	env contract.ExecEnv

	mu       sync.Mutex
	all      []byte // whole output while small
	head     []byte // first bashHeadKeep bytes once spilled
	tail     []byte // last ~bashTailKeep bytes once spilled
	spill    contract.TempFile
	spillErr error
	total    int
	newlines int
	lastByte byte
}

func (c *capture) write(b []byte) {
	if len(b) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total += len(b)
	c.newlines += bytes.Count(b, []byte{'\n'})
	c.lastByte = b[len(b)-1]
	if c.spill == nil && c.spillErr == nil && len(c.all)+len(b) <= bashKeepInMemory {
		c.all = append(c.all, b...)
		return
	}
	if c.spill == nil && c.spillErr == nil {
		c.startSpill()
	}
	if c.spill != nil {
		if _, err := c.spill.Write(b); err != nil {
			c.spillErr = err
		}
	}
	if len(c.head) < bashHeadKeep {
		c.head = append(c.head, b[:min(len(b), bashHeadKeep-len(c.head))]...)
	}
	c.tail = append(c.tail, b...)
	if len(c.tail) > 2*bashTailKeep {
		c.tail = append([]byte(nil), c.tail[len(c.tail)-bashTailKeep:]...)
	}
}

// startSpill moves the in-memory output to a temp file. Called with c.mu held.
func (c *capture) startSpill() {
	f, err := c.env.CreateTemp(c.ctx, "larp-bash-*.log")
	if err != nil {
		c.spillErr = err
	} else {
		c.spill = f
		if _, err := f.Write(c.all); err != nil {
			c.spillErr = err
		}
	}
	c.head = append([]byte(nil), c.all[:min(len(c.all), bashHeadKeep)]...)
	c.tail = append([]byte(nil), c.all[max(0, len(c.all)-bashTailKeep):]...)
	c.all = nil
}

func (c *capture) lines() int {
	if c.total == 0 {
		return 0
	}
	if c.lastByte == '\n' {
		return c.newlines
	}
	return c.newlines + 1
}

// render returns the text to show the model, whether it was truncated, and the path of
// the full output (when truncated and it could be saved).
func (c *capture) render(ctx context.Context) (text string, truncated bool, path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.spill == nil && c.spillErr == nil {
		ht := tool.TruncateHeadTail(string(c.all), bashHeadLines, bashTailLines, tool.DefaultMaxBytes)
		if !ht.Truncated {
			return ht.Head, false, ""
		}
		c.ctx = ctx    // the tool's ctx may already be cancelled (abort)
		c.startSpill() // save the full output so the model can read it
		return c.joinTruncated(ht.Head, ht.Tail, ht.OmittedLines), true, c.closeSpill()
	}
	headBudget := tool.DefaultMaxBytes * bashHeadLines / (bashHeadLines + bashTailLines)
	head := tool.TruncateHead(string(c.head), bashHeadLines, headBudget)
	tailBytes := c.tail
	if i := bytes.IndexByte(tailBytes, '\n'); i >= 0 && c.total > len(tailBytes) {
		tailBytes = tailBytes[i+1:] // the first line of the rolling tail is usually partial
	}
	tail := tool.TruncateTail(string(tailBytes), bashTailLines, tool.DefaultMaxBytes-head.KeptBytes)
	omitted := max(c.lines()-head.KeptLines-tail.KeptLines, 0)
	return c.joinTruncated(head.Text, tail.Text, omitted), true, c.closeSpill()
}

func (c *capture) joinTruncated(head, tail string, omitted int) string {
	note := fmt.Sprintf("[... %d lines omitted (%d lines, %d bytes in total)", omitted, c.lines(), c.total)
	switch {
	case c.spill != nil && c.spillErr == nil:
		note += "; full output saved to " + c.spill.Path()
	case c.spillErr != nil:
		note += fmt.Sprintf("; the full output could not be saved: %v", c.spillErr)
	}
	return strings.TrimRight(head, "\n") + "\n\n" + note + " ...]\n\n" + tail
}

// closeSpill closes the temp file and returns its path ("" if there is none or it failed).
func (c *capture) closeSpill() string {
	if c.spill == nil {
		return ""
	}
	if err := c.spill.Close(); err != nil && c.spillErr == nil {
		c.spillErr = err
	}
	if c.spillErr != nil {
		return ""
	}
	return c.spill.Path()
}

// discard closes and drops any temp file (used when the command never ran).
func (c *capture) discard() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.spill != nil {
		_ = c.spill.Close()
		_ = c.env.Remove(context.WithoutCancel(c.ctx), c.spill.Path())
	}
}

// streamer coalesces output into ToolUpdate events on a fixed tick.
type streamer struct {
	update func(contract.ToolUpdate)
	mu     sync.Mutex
	stdout []byte
	stderr []byte
	done   chan struct{}
	wg     sync.WaitGroup
}

func newStreamer(update func(contract.ToolUpdate)) *streamer {
	s := &streamer{update: update, done: make(chan struct{})}
	if update == nil {
		return s
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(bashUpdateEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.flush()
			case <-s.done:
				s.flush()
				return
			}
		}
	}()
	return s
}

func (s *streamer) add(stream string, b []byte) {
	if s.update == nil {
		return
	}
	s.mu.Lock()
	if stream == "stdout" {
		s.stdout = append(s.stdout, b...)
	} else {
		s.stderr = append(s.stderr, b...)
	}
	s.mu.Unlock()
}

func (s *streamer) flush() {
	s.mu.Lock()
	out, errOut := s.stdout, s.stderr
	s.stdout, s.stderr = nil, nil
	s.mu.Unlock()
	if len(out) > 0 {
		s.update(contract.ToolUpdate{Kind: contract.UpdateOutput, Stream: "stdout", Chunk: strings.ToValidUTF8(string(out), "\ufffd")})
	}
	if len(errOut) > 0 {
		s.update(contract.ToolUpdate{Kind: contract.UpdateOutput, Stream: "stderr", Chunk: strings.ToValidUTF8(string(errOut), "\ufffd")})
	}
}

// stop flushes what is left and ends the ticker.
func (s *streamer) stop() {
	if s.update == nil {
		return
	}
	close(s.done)
	s.wg.Wait()
}

// RunUserBash runs a command the user typed (RPC "bash", the "!" command) with the same
// environment, output limits and spill-to-file as the bash tool. It has no timeout; cancel ctx
// to stop it, and the result then reports Cancelled. An error means the command could not be
// started at all.
func RunUserBash(ctx context.Context, env contract.ExecEnv, command string) (contract.BashResult, error) {
	return RunUserBashStream(ctx, env, command, nil)
}

// RunUserBashStream is RunUserBash that also passes each chunk of output (stdout and stderr, as
// they arrive) to onOutput, for a front end that shows the command running. onOutput may be nil;
// it is called from one goroutine per stream, so it must be safe for concurrent use.
func RunUserBashStream(ctx context.Context, env contract.ExecEnv, command string, onOutput func(chunk []byte)) (contract.BashResult, error) {
	if env == nil {
		return contract.BashResult{}, errNoEnv
	}
	out := &capture{ctx: ctx, env: env}
	write := out.write
	if onOutput != nil {
		write = func(chunk []byte) {
			out.write(chunk)
			onOutput(chunk)
		}
	}
	res, err := env.Exec(ctx, contract.ExecSpec{Shell: command}, contract.ExecOptions{
		Env:      bashEnv,
		OnStdout: write,
		OnStderr: write,
	})
	if err != nil {
		out.discard()
		return contract.BashResult{}, fmt.Errorf("cannot run the command: %w", err)
	}
	text, truncated, path := out.render(context.WithoutCancel(ctx))
	r := contract.BashResult{Output: text, Truncated: truncated, FullOutputPath: path, Cancelled: res.Aborted || res.TimedOut || ctx.Err() != nil}
	if !r.Cancelled && res.ExitCode >= 0 {
		code := res.ExitCode
		r.ExitCode = &code
	}
	return r, nil
}
