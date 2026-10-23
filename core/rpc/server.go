package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/prompt"
	"github.com/sreevatsansridhar/larp/core/session"
	"github.com/sreevatsansridhar/larp/core/tool"
	"github.com/sreevatsansridhar/larp/core/tool/builtin"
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
	System []contract.SystemPart
	// GlobalDir holds the global AGENTS.md (normally $LARP_HOME); "" means none.
	GlobalDir string
	// MaxTurns caps each run; 0 means the agent default.
	MaxTurns int
	// Extensions are set up for every agent the server creates (one per session switch).
	Extensions []contract.Extension
	// Compactor and Compaction configure context compaction (see agent.Options); nil
	// means the digest compactor with the default settings.
	Compactor  contract.Compactor
	Compaction *compaction.Settings
	// Logger receives diagnostics (never stdout); nil discards them.
	Logger *slog.Logger
}

// capabilities lists the commands this server implements.
var capabilities = []string{
	contract.RPCPrompt, contract.RPCSteer, contract.RPCFollowUp, contract.RPCAbort, contract.RPCGetState,
	contract.RPCGetMessages, contract.RPCNewSession, contract.RPCResumeSession, contract.RPCListSessions,
	contract.RPCBranch, contract.RPCFork, contract.RPCCompact, contract.RPCSetModel, contract.RPCShutdown,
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

	mu      sync.Mutex // guards the fields below
	agent   *agent.Agent
	session contract.Session
	fwdDone chan struct{}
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
	s.write(contract.RPCReady{Type: contract.RPCLineReady, ContractVersion: contract.ContractVersion, Capabilities: capabilities})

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
	s.gate.Lock()
	defer s.gate.Unlock()
	var cmd contract.RPCCommand
	if err := json.Unmarshal(line, &cmd); err != nil {
		s.fail("", "", contract.RPCErrParse, "invalid JSON: "+err.Error())
		return false
	}
	if cmd.ID == "" {
		s.fail("", cmd.Type, contract.RPCErrInvalidParams, `every command needs an "id"`)
		return false
	}
	data, err := s.run(cmd)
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

type rpcErr struct{ code, msg string }

func (e *rpcErr) Error() string { return e.msg }

func errf(code, format string, args ...any) error {
	return &rpcErr{code: code, msg: fmt.Sprintf(format, args...)}
}

func (s *server) run(cmd contract.RPCCommand) (any, error) {
	switch cmd.Type {
	case contract.RPCPrompt:
		blocks, err := cmd.ContentBlocks()
		if err != nil {
			return nil, errf(contract.RPCErrInvalidParams, "%v", err)
		}
		r, err := s.current().Prompt(s.ctx, blocks)
		if errors.Is(err, agent.ErrBusy) {
			return nil, errf(contract.RPCErrBusy, "a run is active; use steer or follow_up, or abort it first")
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"runId": r.ID}, nil
	case contract.RPCSteer, contract.RPCFollowUp:
		blocks, err := cmd.ContentBlocks()
		if err != nil {
			return nil, errf(contract.RPCErrInvalidParams, "%v", err)
		}
		a := s.current()
		enqueue := a.Steer
		if cmd.Type == contract.RPCFollowUp {
			enqueue = a.FollowUp
		}
		r, started, err := enqueue(s.ctx, blocks)
		if err != nil {
			return nil, err
		}
		if started {
			return map[string]string{"disposition": "started", "runId": r.ID}, nil
		}
		return map[string]string{"disposition": "queued", "runId": r.ID}, nil
	case contract.RPCAbort:
		return map[string]bool{"aborted": s.current().Abort()}, nil
	case contract.RPCGetState:
		return s.current().State(), nil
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
			if err := s.newSession(s.provider()); err != nil {
				return nil, err
			}
			return map[string]string{"sessionId": s.currentSession().Header().ID}, nil
		})
	case contract.RPCResumeSession:
		if cmd.SessionID == "" {
			return nil, errf(contract.RPCErrInvalidParams, "sessionId is required")
		}
		return s.whenIdle(func() (any, error) {
			sess, err := s.opts.Store.Open(s.ctx, cmd.SessionID)
			if err != nil {
				return nil, notFound(err)
			}
			if err := s.switchTo(sess); err != nil {
				return nil, err
			}
			return map[string]any{"sessionId": cmd.SessionID, "messageCount": len(s.current().Messages())}, nil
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
		return s.whenIdle(func() (any, error) {
			forked, err := s.opts.Store.Fork(s.ctx, s.currentSession().Header().ID, cmd.EntryID)
			if err != nil {
				return nil, notFound(err)
			}
			if err := s.switchTo(forked); err != nil {
				return nil, err
			}
			return map[string]string{"sessionId": forked.Header().ID}, nil
		})
	case contract.RPCCompact:
		r, err := s.current().Compact(s.ctx)
		if errors.Is(err, agent.ErrBusy) {
			return nil, errf(contract.RPCErrBusy, "a run is active; abort it or wait for it to finish")
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"runId": r.ID}, nil
	case contract.RPCSetModel:
		provider, model, ok := strings.Cut(cmd.Model, "/")
		if !ok || provider == "" || model == "" {
			return nil, errf(contract.RPCErrInvalidParams, `model must be "provider/model"`)
		}
		return s.whenIdle(func() (any, error) {
			p, err := contract.OpenProvider(provider, model)
			if err != nil {
				return nil, errf(contract.RPCErrUnsupported, "%v", err)
			}
			if err := s.current().SetProvider(p); err != nil {
				return nil, err
			}
			return map[string]contract.ModelInfo{"model": p.Info()}, nil
		})
	case contract.RPCShutdown:
		return map[string]string{}, nil
	}
	return nil, errf(contract.RPCErrUnknownCommand, "unknown command %q", cmd.Type)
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
		System: s.opts.System, MaxTurns: s.opts.MaxTurns, Logger: s.opts.Logger, Session: sess,
		Compactor: s.opts.Compactor, Compaction: s.opts.Compaction, Extensions: s.opts.Extensions,
	}
	if opts.System == nil {
		opts.SystemBuilder = func(ctx context.Context, pc contract.PromptContext) ([]contract.SystemPart, error) {
			pc.GlobalDir = s.opts.GlobalDir
			return s.prompts.Build(ctx, pc)
		}
	}
	if prev := s.current(); prev != nil {
		opts.SeqStart = prev.LastSeq() // keep seq increasing on this connection
	}
	var a *agent.Agent
	if resume {
		a, err = agent.FromSession(s.ctx, sess, opts)
	} else {
		a, err = agent.New(opts)
	}
	if err != nil {
		return err
	}
	s.stop(true) // the previous agent is idle (whenIdle); close it and its event forwarder
	done := make(chan struct{})
	ch := a.Chan(context.Background()) // closed when the agent closes
	go func() {
		defer close(done)
		for e := range ch {
			s.gate.RLock() // waits while a command is in progress
			s.write(contract.RPCEventLine{Type: contract.RPCLineEvent, Event: e})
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

func (s *server) ok(id, command string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		s.fail(id, command, contract.RPCErrInternal, "encode response: "+err.Error())
		return
	}
	s.write(contract.RPCResponse{Type: contract.RPCLineResponse, ID: id, Command: command, OK: true, Data: raw})
}

func (s *server) fail(id, command, code, msg string) {
	s.write(contract.RPCResponse{
		Type: contract.RPCLineResponse, ID: id, Command: command, OK: false,
		Error: &contract.RPCError{Code: code, Message: msg},
	})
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
