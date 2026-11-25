// Package background adds tools that run shell commands in the background: bg_start,
// bg_output, bg_list and bg_kill. Jobs belong to one agent: they are killed when it closes,
// so they never survive a session switch or a restart. The model learns about a job only by
// polling bg_output.
package background

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// Tool names.
const (
	ToolStart  = "bg_start"
	ToolOutput = "bg_output"
	ToolList   = "bg_list"
	ToolKill   = "bg_kill"
)

const (
	defaultMaxJobs  = 8
	maxKeptJobs     = 32
	bufferKeep      = 256 << 10
	maxReturnBytes  = 50 << 10
	maxWaitSec      = 60
	startSettle     = 500 * time.Millisecond
	killGrace       = 10 * time.Second
	listCommandMax  = 80
	pollInterval    = 100 * time.Millisecond
	bufferTrimLimit = 2 * bufferKeep
)

// bgEnv keeps commands from waiting on a pager or a credential prompt (as bash does).
var bgEnv = []string{"PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0"}

// Options configures the extension. The zero value is usable.
type Options struct {
	// MaxJobs bounds running jobs; 0 means 8.
	MaxJobs int
}

// Extension registers the background-job tools.
type Extension struct {
	opts Options

	mu      sync.Mutex
	current *manager // the jobs of the agent set up last (the session in use), for Jobs and Kill
}

// New returns the extension.
func New(opts Options) *Extension {
	if opts.MaxJobs <= 0 {
		opts.MaxJobs = defaultMaxJobs
	}
	return &Extension{opts: opts}
}

// Name implements contract.Extension.
func (*Extension) Name() string { return "background" }

// Setup implements contract.Extension. Every agent gets its own jobs, so a session switch
// (which creates a new agent) starts with none.
func (e *Extension) Setup(api contract.ExtensionAPI) error {
	m := newManager(e.opts)
	e.mu.Lock()
	e.current = m
	e.mu.Unlock()
	for _, t := range m.tools() {
		if err := api.Tools().Add(t); err != nil {
			return err
		}
	}
	api.SessionEnd(func(ctx context.Context, _ *contract.SessionEndInfo) error {
		return m.closeAll(ctx)
	})
	return nil
}

// Job describes a background job, for a front end (the TUI's /jobs).
type Job struct {
	ID      int
	Name    string
	Command string
	// State is "running", "exited", "killed", "timed_out" or "failed"; Summary says it in words
	// ("exited with code 0 after 3s").
	State, Summary string
	Elapsed        time.Duration
}

func (e *Extension) jobs() *manager {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.current
}

// Jobs lists the current session's background jobs, oldest first.
func (e *Extension) Jobs() []Job {
	m := e.jobs()
	if m == nil {
		return nil
	}
	var out []Job
	for _, j := range m.list() {
		s := j.snapshot()
		out = append(out, Job{ID: j.id, Name: j.name, Command: j.command, State: s.State, Summary: s.String(), Elapsed: s.Elapsed})
	}
	return out
}

// Output returns the output a job has kept (its tail), without marking it read for bg_output.
func (e *Extension) Output(id int) (string, error) {
	m := e.jobs()
	if m == nil {
		return "", fmt.Errorf("no background job %d", id)
	}
	j, err := m.get(id)
	if err != nil {
		return "", err
	}
	text, lost := j.buf.retained()
	return formatOutput(text, lost), nil
}

// Kill stops a job, as bg_kill does.
func (e *Extension) Kill(ctx context.Context, id int) error {
	m := e.jobs()
	if m == nil {
		return fmt.Errorf("no background job %d", id)
	}
	j, err := m.get(id)
	if err != nil {
		return err
	}
	m.kill(ctx, j)
	return nil
}

// ---- output buffer ----

// buffer keeps the tail of a job's output and remembers how much bg_output has delivered.
type buffer struct {
	mu      sync.Mutex
	data    []byte // retained tail
	dropped int64  // bytes discarded before data[0]
	read    int64  // absolute offset delivered so far
}

func (b *buffer) write(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > bufferTrimLimit {
		over := len(b.data) - bufferKeep
		b.data = append([]byte(nil), b.data[over:]...)
		b.dropped += int64(over)
	}
}

func (b *buffer) pending() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.read < b.dropped+int64(len(b.data))
}

// next returns the output not delivered yet and how many bytes were lost (dropped from the
// buffer or cut to fit the reply) before it. It marks everything as delivered.
func (b *buffer) next() (text string, lost int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	end := b.dropped + int64(len(b.data))
	start := b.read
	if start < b.dropped {
		lost = b.dropped - start
		start = b.dropped
	}
	chunk := b.data[start-b.dropped:]
	if len(chunk) > maxReturnBytes {
		lost += int64(len(chunk) - maxReturnBytes)
		chunk = chunk[len(chunk)-maxReturnBytes:]
	}
	b.read = end
	return strings.ToValidUTF8(string(chunk), "\ufffd"), lost
}

// retained returns everything still held, without marking it delivered.
func (b *buffer) retained() (text string, lost int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	chunk := b.data
	lost = b.dropped
	if len(chunk) > maxReturnBytes {
		lost += int64(len(chunk) - maxReturnBytes)
		chunk = chunk[len(chunk)-maxReturnBytes:]
	}
	return strings.ToValidUTF8(string(chunk), "\ufffd"), lost
}

// ---- jobs ----

type job struct {
	id      int
	name    string
	command string
	started time.Time
	cancel  context.CancelFunc
	done    chan struct{}
	buf     buffer

	mu     sync.Mutex
	killed bool
	res    contract.ExecResult
	err    error
	ended  time.Time
}

// States of a job.
const (
	stateRunning  = "running"
	stateExited   = "exited"
	stateKilled   = "killed"
	stateTimedOut = "timed_out"
	stateFailed   = "failed"
)

type snapshot struct {
	ID       int
	State    string
	ExitCode *int
	Signal   string
	Err      string
	Elapsed  time.Duration
}

func (j *job) finished() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *job) snapshot() snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := snapshot{ID: j.id}
	if !j.finished() {
		s.State, s.Elapsed = stateRunning, time.Since(j.started)
		return s
	}
	s.Elapsed = j.ended.Sub(j.started)
	switch {
	case j.err != nil:
		s.State, s.Err = stateFailed, j.err.Error()
	case j.res.TimedOut:
		s.State = stateTimedOut
	case j.killed || j.res.Aborted:
		s.State = stateKilled
	case j.res.ExitCode < 0:
		s.State, s.Signal = stateKilled, j.res.Signal
	default:
		code := j.res.ExitCode
		s.State, s.ExitCode = stateExited, &code
	}
	return s
}

func (s snapshot) String() string {
	el := s.Elapsed.Round(time.Second)
	switch s.State {
	case stateRunning:
		return fmt.Sprintf("running for %s", el)
	case stateExited:
		return fmt.Sprintf("exited with code %d after %s", *s.ExitCode, el)
	case stateTimedOut:
		return fmt.Sprintf("timed out and was killed after %s", el)
	case stateFailed:
		return "could not start: " + s.Err
	}
	if s.Signal != "" {
		return fmt.Sprintf("killed by signal %s after %s", s.Signal, el)
	}
	return fmt.Sprintf("killed after %s", el)
}

// ---- manager ----

type manager struct {
	opts Options

	mu     sync.Mutex
	jobs   map[int]*job
	order  []int
	nextID int
	closed bool
}

func newManager(opts Options) *manager {
	return &manager{opts: opts, jobs: map[int]*job{}}
}

type startParams struct {
	Command    string `json:"command"`
	Name       string `json:"name,omitempty"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
}

func (m *manager) start(env contract.ExecEnv, cwd string, p startParams) (*job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, fmt.Errorf("the agent is closing; no new jobs can start")
	}
	running := 0
	for _, j := range m.jobs {
		if !j.finished() {
			running++
		}
	}
	if running >= m.opts.MaxJobs {
		return nil, fmt.Errorf("%d jobs are already running (the limit); stop one with %s first", running, ToolKill)
	}
	m.pruneLocked()

	m.nextID++
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{
		id: m.nextID, name: strings.TrimSpace(p.Name), command: p.Command,
		started: time.Now(), cancel: cancel, done: make(chan struct{}),
	}
	m.jobs[j.id] = j
	m.order = append(m.order, j.id)

	opts := contract.ExecOptions{
		Dir: cwd, Env: bgEnv,
		Timeout:  time.Duration(p.TimeoutSec) * time.Second,
		OnStdout: j.buf.write,
		OnStderr: j.buf.write,
	}
	go func() {
		defer close(j.done)
		var res contract.ExecResult
		var err error
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic while running the command: %v", r)
			}
			j.mu.Lock()
			j.res, j.err, j.ended = res, err, time.Now()
			j.mu.Unlock()
			cancel()
		}()
		res, err = env.Exec(ctx, contract.ExecSpec{Shell: p.Command}, opts)
	}()
	return j, nil
}

// pruneLocked drops the oldest finished jobs once too many are kept. m.mu must be held.
func (m *manager) pruneLocked() {
	for len(m.order) >= maxKeptJobs {
		dropped := false
		for i, id := range m.order {
			if m.jobs[id].finished() {
				delete(m.jobs, id)
				m.order = append(m.order[:i], m.order[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped {
			return
		}
	}
}

func (m *manager) get(id int) (*job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, fmt.Errorf("no job with id %d (use %s to see the jobs)", id, ToolList)
	}
	return j, nil
}

func (m *manager) list() []*job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*job, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.jobs[id])
	}
	return out
}

// kill stops a job and waits for its process tree to be gone (or ctx, or a grace period).
func (m *manager) kill(ctx context.Context, j *job) {
	j.mu.Lock()
	if !j.finished() {
		j.killed = true
	}
	j.mu.Unlock()
	j.cancel()
	t := time.NewTimer(killGrace)
	defer t.Stop()
	select {
	case <-j.done:
	case <-ctx.Done():
	case <-t.C:
	}
}

// closeAll kills every job and waits for them, until ctx is done.
func (m *manager) closeAll(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	jobs := make([]*job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()
	for _, j := range jobs {
		j.mu.Lock()
		if !j.finished() {
			j.killed = true
		}
		j.mu.Unlock()
		j.cancel()
	}
	for _, j := range jobs {
		select {
		case <-j.done:
		case <-ctx.Done():
			return fmt.Errorf("background jobs still running at shutdown: %w", context.Cause(ctx))
		}
	}
	return nil
}

// ---- tools ----

// Details is the structured data attached to the tools' results, for UIs.
type Details struct {
	ID       int    `json:"id"`
	State    string `json:"state"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

func details(r contract.ToolResult, s snapshot) contract.ToolResult {
	return tool.WithDetails(r, Details{ID: s.ID, State: s.State, ExitCode: s.ExitCode})
}

func (m *manager) tools() []contract.Tool {
	return []contract.Tool{m.startTool(), m.outputTool(), m.listTool(), m.killTool()}
}

const startDescription = `Start a shell command in the background and return at once with a job id. Use it for long-running commands: dev servers, watchers, long builds or test suites.

- Read the output with bg_output (it returns only what is new since the last read; waitSec waits for output or exit).
- Stop it with bg_kill. Jobs are also killed when the session ends. Always stop jobs you no longer need.
- No timeout by default; pass timeoutSec to set one. At most 8 jobs run at a time.
- Commands run non-interactively (no terminal, no pager), like bash. For commands that finish quickly, use bash instead.`

var startSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "command": {"type": "string", "minLength": 1, "description": "The shell command to run."},
    "name": {"type": "string", "description": "Optional short label, shown by bg_list."},
    "timeoutSec": {"type": "integer", "minimum": 1, "description": "Optional: kill the job after this many seconds."}
  },
  "required": ["command"],
  "additionalProperties": false
}`)

func (m *manager) startTool() contract.Tool {
	spec := contract.ToolSpec{Name: ToolStart, Description: startDescription, InputSchema: startSchema}
	return tool.New(spec, func(ctx context.Context, p startParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		if tc == nil || tc.Env == nil {
			return tool.Fail("no execution environment"), nil
		}
		j, err := m.start(tc.Env, tc.CWD, p)
		if err != nil {
			return tool.Fail(err.Error()), nil
		}
		// Give a command that fails at once a moment to say so.
		t := time.NewTimer(startSettle)
		defer t.Stop()
		select {
		case <-j.done:
		case <-t.C:
		case <-ctx.Done():
		}
		s := j.snapshot()
		var sb strings.Builder
		fmt.Fprintf(&sb, "Started job %d: %s\n", j.id, shorten(p.Command, listCommandMax))
		if s.State == stateRunning {
			fmt.Fprintf(&sb, "It runs in the background. Use %s to read its output and %s to stop it.", ToolOutput, ToolKill)
		} else {
			out, lost := j.buf.next()
			fmt.Fprintf(&sb, "It already ended: %s.", s)
			sb.WriteString(formatOutput(out, lost))
		}
		res := tool.Text(sb.String())
		res.IsError = s.State == stateFailed
		return details(res, s), nil
	})
}

type outputParams struct {
	ID      int  `json:"id"`
	WaitSec int  `json:"waitSec,omitempty"`
	All     bool `json:"all,omitempty"`
}

const outputDescription = `Read the output of a background job: the output produced since the last read, plus the job's state (running, exited with a code, killed).

- waitSec (up to 60) waits until the job prints something or ends, instead of returning at once.
- all=true returns the retained output from the start (the last 256 KB) and does not mark it as read.`

var outputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "id": {"type": "integer", "minimum": 1, "description": "The job id from bg_start."},
    "waitSec": {"type": "integer", "minimum": 0, "maximum": 60, "description": "Wait up to this long for new output or the job's end."},
    "all": {"type": "boolean", "description": "Return all retained output, not only the new part."}
  },
  "required": ["id"],
  "additionalProperties": false
}`)

func (m *manager) outputTool() contract.Tool {
	spec := contract.ToolSpec{Name: ToolOutput, Description: outputDescription, InputSchema: outputSchema}
	return tool.New(spec, func(ctx context.Context, p outputParams, _ *contract.ToolContext) (contract.ToolResult, error) {
		j, err := m.get(p.ID)
		if err != nil {
			return tool.Fail(err.Error()), nil
		}
		if wait := min(p.WaitSec, maxWaitSec); wait > 0 && !p.All {
			deadline := time.NewTimer(time.Duration(wait) * time.Second)
			defer deadline.Stop()
			tick := time.NewTicker(pollInterval)
			defer tick.Stop()
		loop:
			for !j.finished() && !j.buf.pending() {
				select {
				case <-ctx.Done():
					return tool.Fail("aborted while waiting for the job"), nil
				case <-deadline.C:
					break loop
				case <-j.done:
					break loop
				case <-tick.C:
				}
			}
		}
		var out string
		var lost int64
		if p.All {
			out, lost = j.buf.retained()
		} else {
			out, lost = j.buf.next()
		}
		s := j.snapshot()
		text := formatOutput(out, lost)
		if text == "" {
			text = "(no new output)"
		}
		return details(tool.Text(strings.TrimLeft(text, "\n")+fmt.Sprintf("\n\n[job %d: %s]", j.id, s)), s), nil
	})
}

func formatOutput(out string, lost int64) string {
	var sb strings.Builder
	if lost > 0 {
		fmt.Fprintf(&sb, "\n[%d bytes of earlier output are not shown]", lost)
	}
	if out != "" {
		sb.WriteString("\n")
		sb.WriteString(out)
	}
	return sb.String()
}

var emptySchema = json.RawMessage(`{"type": "object", "properties": {}, "additionalProperties": false}`)

type noParams struct{}

func (m *manager) listTool() contract.Tool {
	spec := contract.ToolSpec{
		Name: ToolList, Description: "List the background jobs of this session with their state.",
		InputSchema: emptySchema,
	}
	return tool.New(spec, func(context.Context, noParams, *contract.ToolContext) (contract.ToolResult, error) {
		jobs := m.list()
		if len(jobs) == 0 {
			return tool.Text("No background jobs."), nil
		}
		var sb strings.Builder
		for i, j := range jobs {
			if i > 0 {
				sb.WriteString("\n")
			}
			label := shorten(j.command, listCommandMax)
			if j.name != "" {
				label = j.name + ": " + label
			}
			fmt.Fprintf(&sb, "job %d [%s] %s", j.id, j.snapshot(), label)
		}
		return tool.Text(sb.String()), nil
	}).WithConcurrency(func(noParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

type killParams struct {
	ID int `json:"id"`
}

var killSchema = json.RawMessage(`{
  "type": "object",
  "properties": {"id": {"type": "integer", "minimum": 1, "description": "The job id from bg_start."}},
  "required": ["id"],
  "additionalProperties": false
}`)

func (m *manager) killTool() contract.Tool {
	spec := contract.ToolSpec{
		Name:        ToolKill,
		Description: "Stop a background job, including every process it started, and return its last output. Harmless for a job that already ended.",
		InputSchema: killSchema,
	}
	return tool.New(spec, func(ctx context.Context, p killParams, _ *contract.ToolContext) (contract.ToolResult, error) {
		j, err := m.get(p.ID)
		if err != nil {
			return tool.Fail(err.Error()), nil
		}
		m.kill(ctx, j)
		out, lost := j.buf.next()
		s := j.snapshot()
		text := strings.TrimLeft(formatOutput(out, lost), "\n")
		if text != "" {
			text += "\n\n"
		}
		if s.State == stateRunning {
			text += fmt.Sprintf("[job %d: still running; the process tree has not exited yet]", j.id)
		} else {
			text += fmt.Sprintf("[job %d: %s]", j.id, s)
		}
		return details(tool.Text(text), s), nil
	})
}

func shorten(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}
