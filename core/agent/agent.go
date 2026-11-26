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
	"sync/atomic"
	"time"

	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/event"
	"github.com/TangerineGlacier/larp/core/extension"
	"github.com/TangerineGlacier/larp/core/tool"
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
	// SteeringMode and FollowUpMode say how many queued messages are delivered at once. The
	// zero value means pi's default, contract.QueueOneAtATime.
	SteeringMode, FollowUpMode contract.QueueMode
	// SessionEndTimeout bounds the SessionEnd hooks when the agent closes; 0 means 30 seconds.
	SessionEndTimeout time.Duration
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
	// System is the system prompt, as named sections. SystemBuilder, when set, takes
	// precedence. The engine declares the sections to the model in a system message and
	// appends a patch whenever they change (see contract.SystemMessage).
	System []contract.Section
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
	// Approver answers the questions BeforeToolCall hooks ask the user (BeforeDecision.Ask).
	// nil means there is no one to ask, and an ask blocks the call. Agent.SetApprover sets it
	// after New.
	Approver contract.Approver
	// ApprovalTimeout bounds how long one approval request waits for the Approver; when it
	// passes the request is denied. 0 means no limit (an abort still ends the wait).
	ApprovalTimeout time.Duration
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
	// cacheDet finds cache misses across the runs of this agent (CORE-114); a compaction resets it.
	cacheDet cache.Detector
	run      *Run
	system   []contract.Section // the sections the last request declared
	// baseSystem is the last good System/SystemBuilder output, without extension sections.
	baseSystem []contract.Section
	pending    map[string]bool // tool call IDs currently executing
	// hiddenTools are tools with active exposure that a PrepareRequest hook took out of the declared
	// set; syncSystem does not declare them again until a hook puts them back.
	hiddenTools map[string]bool
	closed      bool
	steering    []*contract.UserMessage // injected at the next turn boundary
	followUp    []*contract.UserMessage // injected when the run would otherwise end
	// steeringMode and followUpMode say how many queued messages one delivery takes.
	steeringMode, followUpMode contract.QueueMode
	// pendingBash holds user bash commands recorded during a run; they join the conversation
	// when the run ends, so they cannot split a tool call from its result.
	pendingBash []*contract.BashExecutionMessage
	// maxTurns overrides Options.MaxTurns once SetMaxTurns was called (0: not set).
	maxTurns atomic.Int64
	// autoCompaction overrides Options.Compaction.Enabled once SetAutoCompaction was called.
	autoCompaction atomic.Int32 // 0 not set, 1 on, 2 off
	// autoRetry is the last SetAutoRetry value; nil if never set.
	autoRetry *bool
	endOnce   sync.Once

	// approver is the current Approver (Options.Approver or SetApprover); nil means none.
	approver atomic.Pointer[approverBox]

	// modelMu guards sessionModel, the session's current model as recorded by this agent (nil until
	// first read from the session).
	modelMu      sync.Mutex
	sessionModel *contract.ModelRef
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
	// instructions are the extra summary instructions of a compactOnly run.
	instructions string
	cancel       context.CancelCauseFunc
	done         chan struct{}
	result       RunResult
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
		opts:        opts,
		clock:       opts.Clock,
		newID:       opts.NewID,
		log:         opts.Logger,
		provider:    opts.Provider,
		messages:    append(contract.Messages(nil), opts.Messages...),
		system:      opts.System,
		baseSystem:  opts.System,
		pending:     map[string]bool{},
		hiddenTools: map[string]bool{},
	}
	a.SetApprover(opts.Approver)
	a.steeringMode, a.followUpMode = opts.SteeringMode, opts.FollowUpMode
	if !a.steeringMode.Valid() {
		a.steeringMode = contract.QueueOneAtATime
	}
	if !a.followUpMode.Valid() {
		a.followUpMode = contract.QueueOneAtATime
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
		AppendEntry: a.appendCustomEntry, CustomEntries: a.customEntries, EmitDecision: a.emitDecision,
	})
	if err != nil {
		a.bus.Close()
		return nil, fmt.Errorf("agent: %w", err)
	}
	a.ext = runner
	if err := a.recordModel(context.Background()); err != nil {
		return nil, err
	}
	if err := a.recordThinking(context.Background()); err != nil {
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
	sc, err := s.Context()
	if err != nil {
		return nil, fmt.Errorf("agent: resume session: %w", err)
	}
	msgs, ref := sc.Messages, sc.Model
	if opts.Thinking == "" && sc.ThinkingLevel != string(contract.ThinkingOff) {
		opts.Thinking = contract.ThinkingLevel(sc.ThinkingLevel) // the session's level, unless the caller chose one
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
	return a.recordModelInfo(ctx, a.provider.Info())
}

// recordModelInfo appends a model_change entry when the session's current model differs from info.
// It runs before every request, so a request a PrepareRequest hook routed elsewhere is recorded, and
// so is the return to the agent's model after it: a session resumes on the model of its last request
// (D-065). The session's model is read from the session once and then tracked here.
func (a *Agent) recordModelInfo(ctx context.Context, info contract.ModelInfo) error {
	s := a.opts.Session
	if s == nil {
		return nil
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if a.sessionModel == nil {
		if _, ref, err := s.BuildContext(); err == nil && ref != nil {
			a.sessionModel = ref
		}
	}
	if ref := a.sessionModel; ref != nil && ref.Provider == info.Provider && ref.Model == info.ID {
		return nil
	}
	if _, err := s.Append(ctx, &contract.ModelChangeEntry{Provider: info.Provider, Model: info.ID}); err != nil {
		return fmt.Errorf("agent: record model in session: %w", err)
	}
	a.sessionModel = &contract.ModelRef{Provider: info.Provider, Model: info.ID}
	return nil
}

// recordThinking appends a thinking_level_change entry when the agent's level differs from
// the session's. An agent with no level set leaves the session's alone.
func (a *Agent) recordThinking(ctx context.Context) error {
	s := a.opts.Session
	if s == nil || a.opts.Thinking == "" {
		return nil
	}
	if sc, err := s.Context(); err == nil && contract.ThinkingLevel(sc.ThinkingLevel) == a.opts.Thinking {
		return nil
	}
	if _, err := s.Append(ctx, &contract.ThinkingLevelChangeEntry{ThinkingLevel: string(a.opts.Thinking)}); err != nil {
		return fmt.Errorf("agent: record thinking level in session: %w", err)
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
	st, fu := a.ClearQueue()
	return len(st), len(fu)
}

// ClearQueue drops queued steering and follow-up messages and returns their texts.
func (a *Agent) ClearQueue() (steering, followUp []string) {
	a.mu.Lock()
	texts := func(q []*contract.UserMessage) []string {
		out := make([]string, 0, len(q))
		for _, m := range q {
			out = append(out, m.Content.Text())
		}
		return out
	}
	steering, followUp = texts(a.steering), texts(a.followUp)
	a.steering, a.followUp = nil, nil
	r := a.run
	if r != nil && !r.finishing && len(steering)+len(followUp) > 0 {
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

// SetMaxTurns changes the most turns a run may take, from the next turn on; n <= 0 restores
// Options.MaxTurns.
func (a *Agent) SetMaxTurns(n int) { a.maxTurns.Store(int64(max(n, 0))) }

// MaxTurns is the most turns a run may take.
func (a *Agent) MaxTurns() int {
	if n := a.maxTurns.Load(); n > 0 {
		return int(n)
	}
	return a.opts.MaxTurns
}

// SetSteeringMode and SetFollowUpMode say how many queued messages one delivery takes. They
// may be called at any time; a mode that is not valid is ignored.
func (a *Agent) SetSteeringMode(m contract.QueueMode) {
	if m.Valid() {
		a.mu.Lock()
		a.steeringMode = m
		a.mu.Unlock()
	}
}

// SetFollowUpMode is SetSteeringMode for the follow-up queue.
func (a *Agent) SetFollowUpMode(m contract.QueueMode) {
	if m.Valid() {
		a.mu.Lock()
		a.followUpMode = m
		a.mu.Unlock()
	}
}

// SetAutoCompaction turns automatic (threshold) compaction on or off, whatever
// Options.Compaction says. Overflow and manual compaction are not affected.
func (a *Agent) SetAutoCompaction(enabled bool) {
	if enabled {
		a.autoCompaction.Store(1)
	} else {
		a.autoCompaction.Store(2)
	}
}

// AutoCompaction reports whether threshold compaction is on.
func (a *Agent) AutoCompaction() bool { return a.settings().Enabled }

// SetAutoRetry turns the provider's own retrying on or off, when the provider supports it
// (contract.RetryController; retries are the provider's job). The setting also applies to
// providers set later. It reports whether the current provider took it.
func (a *Agent) SetAutoRetry(enabled bool) bool {
	a.mu.Lock()
	a.autoRetry = &enabled
	p := a.provider
	a.mu.Unlock()
	rc, ok := p.(contract.RetryController)
	if ok {
		rc.SetAutoRetry(enabled)
	}
	return ok
}

// AbortRetry cancels a retry the provider is waiting to make, when the provider supports it.
// It reports whether the provider could be asked.
func (a *Agent) AbortRetry() bool {
	a.mu.Lock()
	p := a.provider
	a.mu.Unlock()
	rc, ok := p.(contract.RetryController)
	if ok {
		rc.AbortRetry()
	}
	return ok
}

// AddBash records a command the user ran with the "!" command as a bashExecution message in
// the conversation and the session. During a run it is held back until the run ends. A zero
// ID or timestamp is filled in.
func (a *Agent) AddBash(m *contract.BashExecutionMessage) error {
	if m.ID == "" {
		m.ID = a.newID("msg")
	}
	if m.Timestamp == 0 {
		m.Timestamp = a.clock().UnixMilli()
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return ErrClosed
	}
	if a.run != nil {
		a.pendingBash = append(a.pendingBash, m)
		a.mu.Unlock()
		return nil
	}
	defer a.mu.Unlock()
	return a.appendBashLocked(m)
}

func (a *Agent) appendBashLocked(m *contract.BashExecutionMessage) error {
	if a.opts.Session != nil {
		if _, err := a.opts.Session.Append(context.Background(), &contract.MessageEntry{Message: m}); err != nil {
			return fmt.Errorf("agent: record bash command in session: %w", err)
		}
	}
	a.messages = append(a.messages, m)
	return nil
}

// flushBash adds the commands held back during a run.
func (a *Agent) flushBash(r *Run) {
	a.mu.Lock()
	pending := a.pendingBash
	a.pendingBash = nil
	var err error
	for _, m := range pending {
		if e := a.appendBashLocked(m); e != nil && err == nil {
			err = e
		}
	}
	a.mu.Unlock()
	if err != nil {
		a.emit(r, &contract.ErrorEvent{Message: err.Error(), Source: contract.SourceSession, Code: "session_write"})
	}
}

// takeQueued splits a queue into what one delivery takes and what stays.
func takeQueued(q []*contract.UserMessage, mode contract.QueueMode) (take, rest []*contract.UserMessage) {
	if mode == contract.QueueAll {
		return q, nil
	}
	return q[:1:1], q[1:]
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
		out, a.steering = takeQueued(a.steering, a.steeringMode)
	case wouldEnd && len(a.followUp) > 0:
		out, a.followUp = takeQueued(a.followUp, a.followUpMode)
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
	if a.autoRetry != nil { // the setting follows the agent, not the provider
		if rc, ok := p.(contract.RetryController); ok {
			rc.SetAutoRetry(*a.autoRetry)
		}
	}
	return nil
}

// Provider returns the current provider.
func (a *Agent) Provider() contract.Provider {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.provider
}

// Messages returns a deep copy of the conversation: the user, assistant and tool-result
// messages. The system messages that declare the prompt and tools are not part of it; they
// are in the session and in every provider request.
func (a *Agent) Messages() contract.Messages {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneMessages(contract.ConversationMessages(a.messages))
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
		MessageCount:     len(contract.ConversationMessages(a.messages)),
		ThinkingLevel:    a.thinkingLocked(),
		SteeringMode:     a.steeringMode,
		FollowUpMode:     a.followUpMode,
		AutoCompaction:   a.settings().Enabled,
		PendingToolCalls: []string{},
		Usage:            a.usage.Add(contract.Usage{}),
	}
	st.PendingMessageCount = st.QueuedSteering + st.QueuedFollowUp
	if a.run != nil {
		st.RunID = a.run.ID
		st.Compacting = a.run.compactOnly
	}
	if a.opts.Session != nil {
		st.SessionID = a.opts.Session.Header().ID
	}
	for id := range a.pending {
		st.PendingToolCalls = append(st.PendingToolCalls, id)
	}
	return st
}

// Thinking returns the thinking level sent with every request ("off" when none is set).
func (a *Agent) Thinking() contract.ThinkingLevel {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.thinkingLocked()
}

func (a *Agent) thinkingLocked() contract.ThinkingLevel {
	if a.opts.Thinking == "" {
		return contract.ThinkingOff
	}
	return a.opts.Thinking
}

// SetThinking sets the thinking level sent with every request. The level is clamped to what the
// model supports (contract.ClampThinkingLevel), and a thinking_level_change entry is recorded
// when the level changes. It returns the level now in effect and fails with ErrBusy during a run.
func (a *Agent) SetThinking(level contract.ThinkingLevel) (contract.ThinkingLevel, error) {
	if !contract.ValidThinkingLevel(level) {
		return "", fmt.Errorf("agent: unknown thinking level %q", level)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return "", ErrClosed
	}
	if a.run != nil {
		return "", ErrBusy
	}
	effective := contract.ClampThinkingLevel(a.provider.Info(), level)
	if effective == a.thinkingLocked() {
		return effective, nil
	}
	prev := a.opts.Thinking
	a.opts.Thinking = effective
	if err := a.recordThinking(context.Background()); err != nil {
		a.opts.Thinking = prev
		return "", err
	}
	return effective, nil
}

// ContextUsage estimates the tokens the next request would carry, against the model's window.
func (a *Agent) ContextUsage() contract.ContextUsage {
	req := a.contextRequest()
	a.mu.Lock()
	info := a.provider.Info()
	a.mu.Unlock()
	// A model that reports no window is measured against the one compaction assumes for it.
	window := a.settings().Window(info)
	u := contract.ContextUsage{Tokens: compaction.Estimate(req), ContextWindow: window}
	if window > 0 {
		u.Percent = float64(u.Tokens) / float64(window) * 100
	}
	return u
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
	a.endSession()
	a.bus.Close()
}

// endSession runs the SessionEnd hooks, once, after the last run has ended.
func (a *Agent) endSession() {
	if !a.ext.HasSessionEnd() {
		return
	}
	a.endOnce.Do(func() {
		timeout := a.opts.SessionEndTimeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		a.mu.Lock()
		info := &contract.SessionEndInfo{CWD: a.opts.CWD, Messages: cloneMessages(contract.ConversationMessages(a.messages)), Usage: a.usage.Add(contract.Usage{})}
		a.mu.Unlock()
		if a.opts.Session != nil {
			info.SessionID = a.opts.Session.Header().ID
		}
		for _, f := range a.ext.SessionEnd(ctx, info) {
			a.log.Warn("extension hook failed", "extension", f.Extension, "hook", f.Hook, "err", f.Err)
		}
	})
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
