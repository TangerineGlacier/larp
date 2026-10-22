package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"sync"
	"time"

	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/event"
	"github.com/sreevatsansridhar/larp/core/extension"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// DefaultMaxTurns is used when Options.MaxTurns is 0.
const DefaultMaxTurns = 50

var (
	// ErrBusy is returned when a run is requested while another run is active. Use Steer or
	// FollowUp to add input to an active run.
	ErrBusy = errors.New("agent is busy with another run")
	// ErrAborted is the cancellation cause of a run stopped with Agent.Abort.
	ErrAborted = errors.New("run aborted")
	// ErrClosed is returned after Close.
	ErrClosed = errors.New("agent is closed")
)

// Options configures an Agent.
type Options struct {
	// Provider streams model responses. Required.
	Provider contract.Provider
	// Tools are the callable tools; nil means none. The registry may change between runs.
	Tools contract.ToolRegistry
	// Env is the execution backend passed to tools in their ToolContext.
	Env contract.ExecEnv
	// Files tracks file state for stale-write protection; passed to tools.
	Files contract.FileTracker
	// CWD is the working directory passed to tools.
	CWD string
	// System is the system prompt. SystemBuilder, when set, takes precedence.
	System []contract.SystemPart
	// SystemBuilder, when set, builds the system prompt before every request from the
	// current tools and model (see prompt.Cache, which rebuilds only when an input
	// changed). If it fails, a non-fatal error is emitted and the last good prompt (or
	// System) is used.
	SystemBuilder contract.PromptContributor
	// Messages seeds the conversation (e.g. when resuming).
	Messages contract.Messages
	// Session, when set, receives every message and model change as it happens. Use
	// FromSession to resume a stored session.
	Session contract.Session
	// MaxTurns caps each run; 0 means DefaultMaxTurns.
	MaxTurns int
	// MaxOutputTokens and Thinking are sent with every request.
	MaxOutputTokens int
	Thinking        contract.ThinkingLevel
	// TransformContext rewrites each request before it is sent (see
	// contract.TransformContextHook). It runs after extension hooks.
	TransformContext contract.TransformContextHook
	// Extensions are set up in order by New, with access to Tools (which they may
	// change), CWD, Env, and the event stream. A Setup error fails New. Hooks run in
	// registration order and fail safe (see contract.ExtensionAPI); AfterToolCall hooks
	// of parallel tool calls may run concurrently.
	Extensions []contract.Extension
	// Compactor summarizes older context when it grows too large; nil means a
	// compaction.Digest keeping Compaction.KeepRecent() tokens.
	Compactor contract.Compactor
	// Compaction controls automatic compaction; nil means compaction.DefaultSettings.
	// Compaction after a provider context_overflow and Agent.Compact work regardless of
	// Enabled.
	Compaction *compaction.Settings
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
	// SeqStart makes the first event's Seq SeqStart+1, for consumers that replace one agent
	// with another and need Seq to keep increasing (see event.WithSeqStart).
	SeqStart int64
	// Clock and NewID make runs deterministic in tests; nil means time.Now and random IDs.
	Clock func() time.Time
	NewID func(prefix string) string
}

// Agent runs conversations with a model and its tools. It runs one run at a time; all
// methods are safe for concurrent use.
type Agent struct {
	opts  Options
	bus   *event.Bus
	ext   *extension.Runner
	clock func() time.Time
	newID func(prefix string) string
	log   *slog.Logger

	mu       sync.Mutex
	provider contract.Provider
	messages contract.Messages
	usage    contract.Usage
	run      *Run
	system   []contract.SystemPart // the last system prompt sent
	// baseSystem is the last good System/SystemBuilder output, without extension parts.
	baseSystem []contract.SystemPart
	pending    map[string]bool // tool call IDs currently executing
	closed     bool
	steering   []*contract.UserMessage // injected at the next turn boundary
	followUp   []*contract.UserMessage // injected when the run would otherwise end
}

// Run is one Prompt or Continue call.
type Run struct {
	// ID identifies the run in events (EventMeta.RunID).
	ID     string
	model  contract.ModelInfo
	stream *event.Stream
	// finishing is set (under Agent.mu) once the run will not accept queued input any
	// more; enqueues already in flight finish their QueueUpdate emit first (emits).
	finishing bool
	emits     sync.WaitGroup
	// persistErr is set (by the run goroutine only) when writing to the session failed.
	persistErr error
	// compactOnly marks a run started by Agent.Compact: it has no turns.
	compactOnly bool
	cancel      context.CancelCauseFunc
	done        chan struct{}
	result      RunResult
}

// RunResult summarizes a finished run.
type RunResult struct {
	Reason contract.EndReason
	Turns  int
	// Usage is the run's cumulative usage.
	Usage        contract.Usage
	FinalMessage *contract.AssistantMessage
	// Err describes a failure when Reason is EndError, and the cancellation cause
	// (ErrAborted, ErrClosed, or the caller's context cause) when Reason is EndAborted.
	Err error
	// Compacted reports whether the run compacted the context.
	Compacted bool
}

// Events returns the run's events from its agent_start to its agent_end. It may be
// consumed once, before or after the run finishes.
func (r *Run) Events() iter.Seq[contract.Event] { return r.stream.All(context.Background()) }

// Wait blocks until the run ends and returns its result. It never fails: problems are
// reported in RunResult.
func (r *Run) Wait() RunResult {
	<-r.done
	return r.result
}

// Done is closed when the run has ended.
func (r *Run) Done() <-chan struct{} { return r.done }

// New returns an idle Agent.
func New(opts Options) (*Agent, error) {
	if opts.Provider == nil {
		return nil, errors.New("agent: Options.Provider is required")
	}
	if opts.Tools == nil {
		reg, _ := tool.NewRegistry() // cannot fail without tools
		opts.Tools = reg
	}
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = DefaultMaxTurns
	}
	a := &Agent{
		opts:       opts,
		clock:      opts.Clock,
		newID:      opts.NewID,
		log:        opts.Logger,
		provider:   opts.Provider,
		messages:   append(contract.Messages(nil), opts.Messages...),
		system:     opts.System,
		baseSystem: opts.System,
		pending:    map[string]bool{},
	}
	if a.clock == nil {
		a.clock = time.Now
	}
	if a.newID == nil {
		a.newID = randomID
	}
	if a.log == nil {
		a.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	a.bus = event.New(event.WithClock(a.clock), event.WithSeqStart(opts.SeqStart))
	runner, err := extension.Setup(opts.Extensions, extension.Host{
		Tools: opts.Tools, CWD: opts.CWD, Env: opts.Env, Subscribe: a.bus.Subscribe,
	})
	if err != nil {
		a.bus.Close()
		return nil, fmt.Errorf("agent: %w", err)
	}
	a.ext = runner
	if err := a.recordModel(context.Background()); err != nil {
		return nil, err
	}
	return a, nil
}

// FromSession resumes a stored session: the agent starts with the session's in-context
// messages and appends to it from then on. If opts.Provider is nil, the session's last
// model is opened through the provider registry (contract.OpenProvider).
func FromSession(ctx context.Context, s contract.Session, opts Options) (*Agent, error) {
	if s == nil {
		return nil, errors.New("agent: nil session")
	}
	msgs, ref, err := s.BuildContext()
	if err != nil {
		return nil, fmt.Errorf("agent: resume session: %w", err)
	}
	if opts.Provider == nil {
		if ref == nil {
			return nil, errors.New("agent: the session records no model; set Options.Provider")
		}
		p, err := contract.OpenProvider(ref.Provider, ref.Model)
		if err != nil {
			return nil, fmt.Errorf("agent: resume session: %w", err)
		}
		opts.Provider = p
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts.Messages, opts.Session = msgs, s
	return New(opts)
}

// recordModel appends a model_change entry when the session's current model differs
// from the provider's.
func (a *Agent) recordModel(ctx context.Context) error {
	s := a.opts.Session
	if s == nil {
		return nil
	}
	info := a.provider.Info()
	if _, ref, err := s.BuildContext(); err == nil && ref != nil && ref.Provider == info.Provider && ref.Model == info.ID {
		return nil
	}
	if _, err := s.Append(ctx, &contract.ModelChangeEntry{Provider: info.Provider, Model: info.ID}); err != nil {
		return fmt.Errorf("agent: record model in session: %w", err)
	}
	return nil
}

func randomID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on supported platforms
	return prefix + "_" + hex.EncodeToString(b[:])
}

// Subscribe calls fn for every event (see event.Bus.Subscribe). Callbacks must be fast.
func (a *Agent) Subscribe(fn func(contract.Event)) (unsubscribe func()) { return a.bus.Subscribe(fn) }

// LastSeq returns the Seq of the last event the agent emitted (Options.SeqStart before
// the first).
func (a *Agent) LastSeq() int64 { return a.bus.Seq() }

// Events returns every event emitted after the call, until ctx ends or the agent closes.
func (a *Agent) Events(ctx context.Context) iter.Seq[contract.Event] { return a.bus.Events(ctx) }

// Chan returns a channel of every event emitted after the call (see event.Bus.Chan).
func (a *Agent) Chan(ctx context.Context) <-chan contract.Event { return a.bus.Chan(ctx) }

// Prompt starts a run that answers content (text and image blocks). ctx bounds the run:
// cancelling it aborts the run, like Abort.
func (a *Agent) Prompt(ctx context.Context, content contract.Blocks) (*Run, error) {
	if err := checkPrompt(content); err != nil {
		return nil, err
	}
	return a.start(ctx, []*contract.UserMessage{a.userMessage(content, contract.OriginPrompt)})
}

func checkPrompt(content contract.Blocks) error {
	if len(content) == 0 {
		return errors.New("agent: empty prompt")
	}
	for _, b := range content {
		switch b.(type) {
		case *contract.TextBlock, *contract.ImageBlock:
		default:
			return fmt.Errorf("agent: prompt may contain only text and image blocks, not %s", b.BlockType())
		}
	}
	return nil
}

// PromptText is Prompt with a single text block.
func (a *Agent) PromptText(ctx context.Context, text string) (*Run, error) {
	return a.Prompt(ctx, contract.Blocks{&contract.TextBlock{Text: text}})
}

// Continue starts a run without new input, for example after an aborted run.
func (a *Agent) Continue(ctx context.Context) (*Run, error) { return a.start(ctx, nil) }

func (a *Agent) userMessage(content contract.Blocks, origin contract.Origin) *contract.UserMessage {
	return &contract.UserMessage{ID: a.newID("msg"), Timestamp: a.clock().UnixMilli(), Content: content, Origin: origin}
}

func (a *Agent) start(ctx context.Context, input []*contract.UserMessage) (*Run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, ErrClosed
	}
	if a.run != nil {
		return nil, ErrBusy
	}
	return a.startLocked(ctx, input), nil
}

// startLocked starts a run with any input left queued from an earlier run first. a.mu
// must be held and no run may be active.
func (a *Agent) startLocked(ctx context.Context, input []*contract.UserMessage) *Run {
	leftover := append(append([]*contract.UserMessage(nil), a.steering...), a.followUp...)
	a.steering, a.followUp = nil, nil
	r, runCtx := a.newRunLocked(ctx)
	go a.runLoop(runCtx, r, append(leftover, input...), len(leftover) > 0)
	return r
}

// newRunLocked registers a new active run. a.mu must be held and no run may be active.
func (a *Agent) newRunLocked(ctx context.Context) (*Run, context.Context) {
	runCtx, cancel := context.WithCancelCause(ctx)
	r := &Run{ID: a.newID("run"), model: a.provider.Info(), cancel: cancel, done: make(chan struct{})}
	r.stream = a.bus.RunEvents(r.ID) // before the first event of the run
	a.run = r
	return r, runCtx
}

// Steer adds a user message to the active run, injected at the next turn boundary: after
// the current batch of tool calls, before the next model request. Tool calls already
// requested still run. If no run is active, Steer starts one. It returns the run the
// message went to and whether it started that run.
func (a *Agent) Steer(ctx context.Context, content contract.Blocks) (*Run, bool, error) {
	return a.enqueue(ctx, content, contract.OriginSteer)
}

// FollowUp queues a user message that is processed only when the active run would
// otherwise end (no tool calls and no steering left). If no run is active, it starts one.
func (a *Agent) FollowUp(ctx context.Context, content contract.Blocks) (*Run, bool, error) {
	return a.enqueue(ctx, content, contract.OriginFollowUp)
}

func (a *Agent) enqueue(ctx context.Context, content contract.Blocks, origin contract.Origin) (*Run, bool, error) {
	if err := checkPrompt(content); err != nil {
		return nil, false, err
	}
	msg := a.userMessage(content, origin)
	for {
		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return nil, false, ErrClosed
		}
		r := a.run
		switch {
		case r == nil:
			run := a.startLocked(ctx, []*contract.UserMessage{msg})
			a.mu.Unlock()
			return run, true, nil
		case r.finishing:
			// The run is ending and will not pick the message up: wait, then start anew.
			a.mu.Unlock()
			<-r.done
			continue
		}
		if origin == contract.OriginSteer {
			a.steering = append(a.steering, msg)
		} else {
			a.followUp = append(a.followUp, msg)
		}
		steering, followUp := len(a.steering), len(a.followUp)
		r.emits.Add(1)
		a.mu.Unlock()
		a.emit(r, &contract.QueueUpdate{Steering: steering, FollowUp: followUp})
		r.emits.Done()
		return r, false, nil
	}
}

// ClearQueues drops queued steering and follow-up messages and returns how many there were.
func (a *Agent) ClearQueues() (steering, followUp int) {
	a.mu.Lock()
	steering, followUp = len(a.steering), len(a.followUp)
	a.steering, a.followUp = nil, nil
	r := a.run
	if r != nil && !r.finishing && steering+followUp > 0 {
		r.emits.Add(1)
	} else {
		r = nil
	}
	a.mu.Unlock()
	if r != nil {
		a.emit(r, &contract.QueueUpdate{})
		r.emits.Done()
	}
	return steering, followUp
}

// drainQueue takes queued messages for the next turn: steering first; follow-ups only
// when the run would otherwise end. If nothing is queued and the run would end, the run
// is marked finishing under the same lock, so no message can slip in unseen.
func (a *Agent) drainQueue(r *Run, wouldEnd bool) []*contract.UserMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*contract.UserMessage
	switch {
	case len(a.steering) > 0:
		out, a.steering = a.steering, nil
	case wouldEnd && len(a.followUp) > 0:
		out, a.followUp = a.followUp, nil
	case wouldEnd:
		r.finishing = true
	}
	return out
}

// Abort cancels the active run, if any, and reports whether there was one. The run ends
// with reason aborted and the conversation stays consistent; Abort does not wait.
func (a *Agent) Abort() bool {
	a.mu.Lock()
	r := a.run
	a.mu.Unlock()
	if r == nil {
		return false
	}
	r.cancel(ErrAborted)
	return true
}

// Running returns the active run, or nil.
func (a *Agent) Running() *Run {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.run
}

// SetProvider switches the model for later runs. It fails with ErrBusy during a run.
func (a *Agent) SetProvider(p contract.Provider) error {
	if p == nil {
		return errors.New("agent: nil provider")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run != nil {
		return ErrBusy
	}
	prev := a.provider
	a.provider = p
	if err := a.recordModel(context.Background()); err != nil {
		a.provider = prev
		return err
	}
	return nil
}

// Provider returns the current provider.
func (a *Agent) Provider() contract.Provider {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.provider
}

// Messages returns a deep copy of the conversation.
func (a *Agent) Messages() contract.Messages {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneMessages(a.messages)
}

// State returns a snapshot of the agent.
func (a *Agent) State() contract.AgentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := contract.AgentState{
		Running:          a.run != nil,
		QueuedSteering:   len(a.steering),
		QueuedFollowUp:   len(a.followUp),
		Model:            a.provider.Info(),
		MessageCount:     len(a.messages),
		PendingToolCalls: []string{},
		Usage:            a.usage.Add(contract.Usage{}),
	}
	if a.run != nil {
		st.RunID = a.run.ID
	}
	if a.opts.Session != nil {
		st.SessionID = a.opts.Session.Header().ID
	}
	for id := range a.pending {
		st.PendingToolCalls = append(st.PendingToolCalls, id)
	}
	return st
}

// Close aborts any active run, waits for it to end, and closes all event streams.
func (a *Agent) Close() {
	a.mu.Lock()
	a.closed = true
	r := a.run
	a.mu.Unlock()
	if r != nil {
		r.cancel(ErrClosed)
		<-r.done
	}
	a.bus.Close()
}

func cloneMessages(ms contract.Messages) contract.Messages {
	if ms == nil {
		return contract.Messages{}
	}
	data, err := json.Marshal(ms)
	if err != nil {
		return append(contract.Messages(nil), ms...) // unreachable for engine-built messages
	}
	var out contract.Messages
	if err := json.Unmarshal(data, &out); err != nil {
		return append(contract.Messages(nil), ms...)
	}
	return out
}
