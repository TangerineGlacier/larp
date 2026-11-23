package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/prompt"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// maxLine bounds one command line (prompts may carry images).
const maxLine = 64 << 20

// Options configures Serve.
type Options struct {
	// Provider is the initial model. Required.
	Provider contract.Provider
	// CWD is the working directory for tools. Required unless Env is set.
	CWD string
	// Env is the execution backend; nil means the local machine rooted at CWD.
	Env contract.ExecEnv
	// Store keeps sessions; nil means an in-memory store (nothing persists).
	Store contract.SessionStore
	// Tools are the available tools; nil means all built-in tools.
	Tools []contract.Tool
	// System is a fixed system prompt. When nil, the prompt is built (prompt.Cache) from
	// the base instructions, the tools, the AGENTS.md files and the environment.
	System []contract.Section
	// Models are the models get_available_models lists and cycle_model cycles through, each
	// openable with contract.OpenProvider. Empty means only the current model.
	Models []contract.ModelInfo
	// GlobalDir holds the global AGENTS.md (normally $LARP_HOME); "" means none.
	GlobalDir string
	// Thinking is the thinking level of new sessions, clamped to the model; resumed sessions keep
	// their own. Empty means the engine default (off).
	Thinking contract.ThinkingLevel
	// MaxTurns caps each run; 0 means the agent default.
	MaxTurns int
	// MaxOutputTokens caps each response's output tokens below the model's limit; 0 means the
	// model's limit.
	MaxOutputTokens int
	// Extensions are set up for every agent the server creates (one per session switch).
	Extensions []contract.Extension
	// ApprovalTimeout is how long a client has to answer a question about a tool call (an
	// extension_ui_request) before the call is denied. 0 means DefaultApprovalTimeout and a
	// negative value means no limit.
	ApprovalTimeout time.Duration
	// Permissions, when set, serves set_permission_mode; the permission layer is its
	// implementation (permission.Layer). Without it the command is unsupported.
	Permissions PermissionControl
	// Compactor and Compaction configure context compaction (see agent.Options); nil
	// means the digest compactor with the default settings.
	Compactor  contract.Compactor
	Compaction *compaction.Settings
	// Logger receives diagnostics (never stdout); nil discards them.
	Logger *slog.Logger
}

// PermissionControl is the permission mode of the process, which RPC clients can change.
type PermissionControl interface {
	// PermissionMode is the current mode: "ask", "auto" or "off".
	PermissionMode() string
	// SetPermissionMode changes it, or reports a mode that does not exist.
	SetPermissionMode(mode string) error
}

// capabilities lists the commands this server implements.
var capabilities = []string{
	contract.RPCPrompt, contract.RPCSteer, contract.RPCFollowUp, contract.RPCAbort, contract.RPCGetState,
	contract.RPCGetMessages, contract.RPCNewSession, contract.RPCSwitchSession, contract.RPCListSessions,
	contract.RPCBranch, contract.RPCFork, contract.RPCCompact, contract.RPCSetModel, contract.RPCShutdown,
	contract.RPCGetAvailableModels, contract.RPCCycleModel, contract.RPCSetThinkingLevel, contract.RPCCycleThinkingLevel,
	contract.RPCGetAvailableThinkingLevels, contract.RPCGetSessionStats, contract.RPCClone, contract.RPCGetForkMessages,
	contract.RPCGetEntries, contract.RPCGetTree, contract.RPCGetLastAssistantText, contract.RPCSetSessionName, contract.RPCGetCommands,
	contract.RPCClearQueue, contract.RPCSetSteeringMode, contract.RPCSetFollowUpMode, contract.RPCSetAutoCompaction, contract.RPCSetAutoRetry,
	contract.RPCAbortRetry, contract.RPCBash, contract.RPCAbortBash, contract.RPCCmdExtensionUIResponse,
}

// fileOpener is implemented by stores that keep sessions in files (session.JSONL).
type fileOpener interface {
	OpenFile(ctx context.Context, path string) (contract.Session, error)
}

type server struct {
	ctx  context.Context
	opts Options
	env  contract.ExecEnv
	log  *slog.Logger

	out  *bufio.Writer
	outM sync.Mutex // one line at a time
	// gate is write-locked while a command runs and read-locked while an event line is
	// written, so a command's response always precedes the events it causes.
	gate sync.RWMutex

	prompts *prompt.Cache // shared by the agents of this server

	// Bash commands run on goroutines so that abort_bash can reach them.
	bashMu      sync.Mutex
	bashSeq     int
	bashCancels map[int]context.CancelFunc
	bashWG      sync.WaitGroup

	// uiPending holds the questions waiting for the client's extension_ui_response, by ID.
	uiMu      sync.Mutex
	uiSeq     int
	uiPending map[string]chan contract.RPCExtensionUIResponse

	mu    sync.Mutex // guards the fields below
	agent *agent.Agent
	// Settings that outlive the agent, which the server replaces on every session switch.
	steeringMode, followUpMode contract.QueueMode
	autoCompaction, autoRetry  *bool
	session                    contract.Session
	fwdDone                    chan struct{}
}

// Serve runs the JSON-lines protocol (docs/rpc.md) until the input ends, a shutdown
// command arrives, or ctx is cancelled. In every case an active run is aborted and has
// ended before Serve returns. A goroutine reading in may outlive Serve while it is
// blocked in in.Read (Go cannot interrupt a read); close in to release it.
func Serve(ctx context.Context, in io.Reader, out io.Writer, opts Options) error {
	if opts.Provider == nil {
		return errors.New("rpc: Options.Provider is required")
	}
	s := &server{ctx: ctx, opts: opts, out: bufio.NewWriter(out), log: opts.Logger}
	if s.log == nil {
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.opts.Store == nil {
		s.opts.Store = session.NewMemory(session.Options{})
	}
	s.prompts = prompt.NewCache(prompt.Options{Warn: func(msg string) { s.log.Warn(msg) }})
	s.env = opts.Env
	if s.env == nil {
		env, err := execenv.NewLocal(opts.CWD)
		if err != nil {
			return fmt.Errorf("rpc: %w", err)
		}
		s.env = env
	}
	if err := s.newSession(opts.Provider); err != nil {
		return err
	}
	defer s.stop(false)
	defer s.stopBash() // runs first: running commands end before the agent closes
	caps := capabilities
	if opts.Permissions != nil {
		caps = append(slices.Clone(caps), contract.RPCSetPermissionMode)
	}
	s.write(contract.RPCReady{Type: contract.RPCLineReady, ContractVersion: contract.ContractVersion, Capabilities: caps})

	lines := make(chan []byte)
	readErr := make(chan error, 1)
	done := make(chan struct{}) // closed when Serve returns, so the reader stops handing over lines
	defer close(done)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 0, 64<<10), maxLine)
		for sc.Scan() {
			line := append([]byte(nil), sc.Bytes()...)
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			case <-done:
				return
			}
		}
		readErr <- sc.Err()
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readErr:
			if err != nil {
				s.log.Error("reading commands", "err", err)
			}
			return nil
		case line := <-lines:
			if s.handle(line) {
				return nil
			}
		}
	}
}

// handle runs one command line and reports whether the server should stop.
func (s *server) handle(line []byte) (stop bool) {
	line = []byte(strings.TrimRight(string(line), "\r"))
	if len(strings.TrimSpace(string(line))) == 0 {
		return false
	}
	// An answer to a question is not a command: it needs no gate (the run that asked may be
	// inside a command's wait) and gets no response line.
	var probe struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(line, &probe) == nil && probe.Type == contract.RPCCmdExtensionUIResponse {
		s.uiResponse(line)
		return false
	}
	s.gate.Lock()
	defer s.gate.Unlock()
	var cmd contract.RPCCommand
	if err := json.Unmarshal(line, &cmd); err != nil {
		s.fail("", contract.RPCCommandParse, contract.RPCErrParse, "Failed to parse command: "+err.Error())
		return false
	}
	data, err := s.run(cmd)
	if _, later := data.(responseLater); later {
		return false // the command answers itself when it finishes (bash)
	}
	if err != nil {
		var re *rpcErr
		if !errors.As(err, &re) {
			re = &rpcErr{code: contract.RPCErrInternal, msg: err.Error()}
		}
		s.fail(cmd.ID, cmd.Type, re.code, re.msg)
		return false
	}
	s.ok(cmd.ID, cmd.Type, data)
	return cmd.Type == contract.RPCShutdown
}

// responseLater is returned by a command that sends its own response after it has finished.
type responseLater struct{}

type rpcErr struct{ code, msg string }

func (e *rpcErr) Error() string { return e.msg }

func errf(code, format string, args ...any) error {
	return &rpcErr{code: code, msg: fmt.Sprintf(format, args...)}
}

// disposition is the data of prompt, steer and follow_up responses: pi's disposition, and
// the run the input started or joined (a larp extra).
func disposition(d string, r *agent.Run) map[string]string {
	out := map[string]string{"disposition": d}
	if r != nil {
		out["runId"] = r.ID
	}
	return out
}

func (s *server) run(cmd contract.RPCCommand) (any, error) {
	switch cmd.Type {
	case contract.RPCPrompt:
		return s.prompt(cmd)
	case contract.RPCSteer, contract.RPCFollowUp:
		blocks, err := cmd.ContentBlocks()
		if err != nil {
			return nil, errf(contract.RPCErrInvalidParams, "%v", err)
		}
		if blocks, err = s.expandSkill(blocks); err != nil {
			return nil, err
		}
		return s.queue(blocks, cmd.Type == contract.RPCFollowUp)
	case contract.RPCAbort:
		return map[string]bool{"aborted": s.current().Abort()}, nil
	case contract.RPCGetState:
		return s.state(), nil
	case contract.RPCGetMessages:
		return map[string]contract.Messages{"messages": s.current().Messages()}, nil
	case contract.RPCListSessions:
		list, err := s.opts.Store.List(s.ctx, contract.ListFilter{CWD: s.env.CWD(), Limit: cmd.Limit})
		if err != nil {
			return nil, err
		}
		return map[string][]contract.SessionSummary{"sessions": list}, nil
	case contract.RPCNewSession:
		return s.whenIdle(func() (any, error) {
			sess, err := s.opts.Store.Create(s.ctx, contract.CreateOptions{CWD: s.env.CWD(), ParentSession: cmd.ParentSession})
			if err != nil {
				return nil, fmt.Errorf("new session: %w", err)
			}
			if err := s.attach(sess, s.provider(), false); err != nil {
				return nil, err
			}
			return map[string]any{"cancelled": false, "sessionId": sess.Header().ID}, nil
		})
	case contract.RPCSwitchSession:
		if cmd.SessionPath == "" {
			return nil, errf(contract.RPCErrInvalidParams, "sessionPath is required")
		}
		return s.whenIdle(func() (any, error) {
			sess, err := s.open(cmd.SessionPath)
			if err != nil {
				return nil, notFound(err)
			}
			if err := s.switchTo(sess); err != nil {
				return nil, err
			}
			return map[string]any{"cancelled": false, "sessionId": sess.Header().ID, "messageCount": len(s.current().Messages())}, nil
		})
	case contract.RPCBranch:
		if cmd.EntryID == "" {
			return nil, errf(contract.RPCErrInvalidParams, "entryId is required")
		}
		return s.whenIdle(func() (any, error) {
			sess := s.currentSession()
			if err := sess.BranchFrom(s.ctx, cmd.EntryID); err != nil {
				return nil, notFound(err)
			}
			if err := s.switchTo(sess); err != nil {
				return nil, err
			}
			return map[string]string{"leafId": sess.LeafID()}, nil
		})
	case contract.RPCFork:
		if cmd.EntryID == "" {
			return nil, errf(contract.RPCErrInvalidParams, "entryId is required")
		}
		return s.whenIdle(func() (any, error) { return s.fork(cmd.EntryID) })
	case contract.RPCCompact:
		r, err := s.current().CompactWith(s.ctx, cmd.CustomInstructions)
		if errors.Is(err, agent.ErrBusy) {
			return nil, errf(contract.RPCErrBusy, "a run is active; abort it or wait for it to finish")
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"runId": r.ID}, nil
	case contract.RPCSetModel:
		if cmd.Provider == "" || cmd.ModelID == "" {
			return nil, errf(contract.RPCErrInvalidParams, "provider and modelId are required")
		}
		return s.whenIdle(func() (any, error) {
			p, err := contract.OpenProvider(cmd.Provider, cmd.ModelID)
			if err != nil {
				return nil, errf(contract.RPCErrUnsupported, "Model not found: %s/%s (%v)", cmd.Provider, cmd.ModelID, err)
			}
			a := s.current()
			if err := a.SetProvider(p); err != nil {
				return nil, err
			}
			if _, err := a.SetThinking(a.Thinking()); err != nil { // clamp to the new model
				return nil, err
			}
			return p.Info(), nil
		})
	case contract.RPCShutdown:
		return map[string]string{}, nil
	}
	if data, handled, err := s.runPi(cmd); handled {
		return data, err
	}
	return nil, errf(contract.RPCErrUnknownCommand, "Unknown command: %s", cmd.Type)
}

// prompt starts a run. While one is active it queues the prompt when the command says how
// (streamingBehavior) and fails with the busy code otherwise.
func (s *server) prompt(cmd contract.RPCCommand) (any, error) {
	blocks, err := cmd.ContentBlocks()
	if err != nil {
		return nil, errf(contract.RPCErrInvalidParams, "%v", err)
	}
	switch cmd.StreamingBehavior {
	case "", contract.StreamingSteer, contract.StreamingFollowUp:
	default:
		return nil, errf(contract.RPCErrInvalidParams, `streamingBehavior must be "steer" or "followUp"`)
	}
	if blocks, err = s.expandSkill(blocks); err != nil {
		return nil, err
	}
	r, err := s.current().Prompt(s.ctx, blocks)
	if errors.Is(err, agent.ErrBusy) {
		if cmd.StreamingBehavior == "" {
			return nil, errf(contract.RPCErrBusy, "Agent is already processing. Specify streamingBehavior ('steer' or 'followUp') to queue the message.")
		}
		return s.queue(blocks, cmd.StreamingBehavior == contract.StreamingFollowUp)
	}
	if err != nil {
		return nil, err
	}
	return disposition(contract.DispositionStarted, r), nil
}

// skills discovers the skills for this server's working directory and home (CORE-086).
func (s *server) skills() []prompt.Skill {
	pc := contract.PromptContext{Env: s.env, CWD: s.env.CWD(), GlobalDir: s.opts.GlobalDir}
	return prompt.DiscoverSkills(s.ctx, pc, func(msg string) { s.log.Warn(msg) })
}

// expandSkill replaces a message that starts with "/skill:<name>" by the skill's instructions and
// the rest of the text, as pi does; other messages, and unknown skills, pass through.
func (s *server) expandSkill(blocks contract.Blocks) (contract.Blocks, error) {
	if len(blocks) == 0 {
		return blocks, nil
	}
	tb, ok := blocks[0].(*contract.TextBlock)
	if !ok || !strings.HasPrefix(tb.Text, prompt.SkillCommandPrefix) {
		return blocks, nil
	}
	text, expanded, err := prompt.ExpandSkillCommand(s.ctx, tb.Text, s.skills(), s.env)
	if err != nil {
		return nil, errf(contract.RPCErrInvalidParams, "%v", err)
	}
	if !expanded {
		return blocks, nil
	}
	out := append(contract.Blocks{&contract.TextBlock{Text: text}}, blocks[1:]...)
	return out, nil
}

// queue adds a steering or follow-up message; when no run is active it starts one.
func (s *server) queue(blocks contract.Blocks, followUp bool) (any, error) {
	a := s.current()
	enqueue := a.Steer
	if followUp {
		enqueue = a.FollowUp
	}
	r, started, err := enqueue(s.ctx, blocks)
	if err != nil {
		return nil, err
	}
	if started {
		return disposition(contract.DispositionStarted, r), nil
	}
	return disposition(contract.DispositionQueued, r), nil
}

// state is pi's session state: the agent's snapshot plus what only the session knows.
func (s *server) state() contract.AgentState {
	st := s.current().State()
	sess := s.currentSession()
	st.SessionFile = session.Path(sess)
	for _, e := range sess.Entries() {
		if info, ok := e.(*contract.SessionInfoEntry); ok {
			st.SessionName = strings.TrimSpace(info.Name) // the latest wins; an empty name clears it
		}
	}
	return st
}

// open finds a session by file path or, for stores without files, by ID.
func (s *server) open(ref string) (contract.Session, error) {
	if fo, ok := s.opts.Store.(fileOpener); ok && (strings.ContainsAny(ref, `/\`) || strings.HasSuffix(ref, ".jsonl")) {
		return fo.OpenFile(s.ctx, ref)
	}
	return s.opts.Store.Open(s.ctx, ref)
}

// parentRef names a session the way a child session's header records it: the file path, or
// the ID when it has none.
func parentRef(sess contract.Session) string {
	if p := session.Path(sess); p != "" {
		return p
	}
	return sess.Header().ID
}

// fork is pi's fork: the new session holds the conversation before the user message at
// entryID, and the response carries that message's text so the client can edit and resend it.
func (s *server) fork(entryID string) (any, error) {
	cur := s.currentSession()
	var target contract.SessionEntry
	for _, e := range cur.Entries() {
		if e.Base().ID == entryID {
			target = e
			break
		}
	}
	if target == nil {
		return nil, errf(contract.RPCErrNotFound, "entry %s not found", entryID)
	}
	me, ok := target.(*contract.MessageEntry)
	var user *contract.UserMessage
	if ok {
		user, ok = me.Message.(*contract.UserMessage)
	}
	if !ok {
		return nil, errf(contract.RPCErrInvalidParams, "Invalid entry ID for forking: it must be a user message")
	}
	var forked contract.Session
	if parent := target.Base().ParentID; parent == nil || *parent == "" {
		sess, err := s.opts.Store.Create(s.ctx, contract.CreateOptions{CWD: s.env.CWD(), ParentSession: parentRef(cur)})
		if err != nil {
			return nil, fmt.Errorf("fork: %w", err)
		}
		forked = sess
	} else {
		sess, err := s.opts.Store.Fork(s.ctx, cur.Header().ID, *parent)
		if err != nil {
			return nil, notFound(err)
		}
		forked = sess
	}
	if err := s.switchTo(forked); err != nil {
		return nil, err
	}
	return map[string]any{"text": user.Content.Text(), "cancelled": false, "sessionId": forked.Header().ID}, nil
}

func notFound(err error) error {
	if errors.Is(err, session.ErrNotFound) {
		return errf(contract.RPCErrNotFound, "%v", err)
	}
	return errf(contract.RPCErrInvalidParams, "%v", err)
}

// whenIdle runs fn only if no run is active.
func (s *server) whenIdle(fn func() (any, error)) (any, error) {
	if s.current().Running() != nil {
		return nil, errf(contract.RPCErrBusy, "a run is active; abort it or wait for it to finish")
	}
	return fn()
}

func (s *server) current() *agent.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agent
}

func (s *server) currentSession() contract.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
}

func (s *server) provider() contract.Provider {
	return s.current().Provider()
}

func (s *server) newSession(p contract.Provider) error {
	sess, err := s.opts.Store.Create(s.ctx, contract.CreateOptions{CWD: s.env.CWD()})
	if err != nil {
		return fmt.Errorf("rpc: new session: %w", err)
	}
	return s.attach(sess, p, false)
}

// switchTo replaces the agent with one resumed from sess, keeping the current model.
func (s *server) switchTo(sess contract.Session) error {
	return s.attach(sess, s.provider(), true)
}

func (s *server) attach(sess contract.Session, p contract.Provider, resume bool) error {
	tools := s.opts.Tools
	if tools == nil {
		tools = builtin.All(builtin.Options{})
	}
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		return fmt.Errorf("rpc: tools: %w", err)
	}
	opts := agent.Options{
		Provider: p, Tools: reg, Env: s.env, Files: execenv.NewTracker(), CWD: s.env.CWD(),
		System: s.opts.System, MaxTurns: s.opts.MaxTurns, MaxOutputTokens: s.opts.MaxOutputTokens, Logger: s.opts.Logger, Session: sess,
		Compactor: s.opts.Compactor, Compaction: s.opts.Compaction, Extensions: s.opts.Extensions,
		Approver: uiApprover{s}, ApprovalTimeout: s.approvalTimeout(),
	}
	if opts.System == nil {
		opts.SystemBuilder = func(ctx context.Context, pc contract.PromptContext) ([]contract.Section, error) {
			pc.GlobalDir = s.opts.GlobalDir
			return s.prompts.Build(ctx, pc)
		}
	}
	if prev := s.current(); prev != nil {
		opts.SeqStart = prev.LastSeq() // keep seq increasing on this connection
	}
	var a *agent.Agent
	if !resume && s.opts.Thinking != "" {
		opts.Thinking = contract.ClampThinkingLevel(p.Info(), s.opts.Thinking)
	}
	if resume {
		a, err = agent.FromSession(s.ctx, sess, opts)
	} else {
		a, err = agent.New(opts)
	}
	if err != nil {
		return err
	}
	s.applySettings(a)
	s.stop(true) // the previous agent is idle (whenIdle); close it and its event forwarder
	done := make(chan struct{})
	ch := a.Chan(context.Background()) // closed when the agent closes
	go func() {
		defer close(done)
		for e := range ch {
			s.gate.RLock() // waits while a command is in progress
			s.write(e)
			s.gate.RUnlock()
		}
	}()
	s.mu.Lock()
	s.agent, s.session, s.fwdDone = a, sess, done
	s.mu.Unlock()
	return nil
}

// stop aborts and closes the current agent and waits until its remaining events are
// written. holdingGate says whether the caller holds the command gate (a command in
// progress); the forwarder needs the gate to write, so it is released while waiting.
func (s *server) stop(holdingGate bool) {
	s.mu.Lock()
	a, done := s.agent, s.fwdDone
	s.agent, s.fwdDone = nil, nil
	s.mu.Unlock()
	if a == nil {
		return
	}
	a.Close()
	if holdingGate {
		s.gate.Unlock()
		defer s.gate.Lock()
	}
	<-done
}

// nullData is the data of a response that is a JSON null, as opposed to no data at all
// (cycle_model answers null when there is nothing to cycle to).
var nullData = json.RawMessage("null")

func (s *server) ok(id, command string, data any) {
	var raw json.RawMessage
	if data != nil {
		var err error
		if raw, err = json.Marshal(data); err != nil {
			s.fail(id, command, contract.RPCErrInternal, "encode response: "+err.Error())
			return
		}
	}
	s.write(contract.RPCResponse{Type: contract.RPCLineResponse, ID: id, Command: command, Success: true, Data: raw})
}

func (s *server) fail(id, command, code, msg string) {
	s.write(contract.RPCResponse{Type: contract.RPCLineResponse, ID: id, Command: command, Error: msg, Code: code})
}

func (s *server) write(v any) {
	line, err := json.Marshal(v)
	if err != nil {
		s.log.Error("encode line", "err", err)
		return
	}
	s.outM.Lock()
	defer s.outM.Unlock()
	_, _ = s.out.Write(append(line, '\n'))
	if err := s.out.Flush(); err != nil {
		s.log.Error("write line", "err", err)
	}
}
