// Package app assembles a ready-to-use agent for the larp binary's front ends (print mode and the
// interactive TUI): the L.A.R.P. home and settings, stored credentials, the working directory's
// ExecEnv, the session (new, continued or resumed), the built-in tools, the cached system prompt,
// compaction, skills, the model, and the tool-call approval gate (D-074).
//
// It is the composition root that cmd/larp used to inline. It imports no UI library, so a front
// end only renders events and forwards input: everything it can change at runtime (the model,
// API keys, the approval mode) goes through Runtime.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/auth"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/prompt"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// Config says how to assemble a Runtime. The zero value is a new, saved session in the current
// directory with the model from the settings.
type Config struct {
	// Home is the L.A.R.P. home; "" means $LARP_HOME or ~/.larp.
	Home string
	// CWD is the working directory for the agent's tools; "" means the current directory.
	CWD string
	// Model is a model reference ("provider/id", a bare id or part of one, optional ":level").
	Model string
	// Thinking is a thinking level that overrides the model reference's and the settings'.
	Thinking contract.ThinkingLevel
	// Mock replays a larptest script instead of a real model. Provider, when set, is used as is.
	// Neither can be combined with Model.
	Mock     string
	Provider contract.Provider
	// Continue opens the newest session in CWD; Resume opens one by ID or .jsonl path; NoSession
	// keeps the session in memory.
	Continue  bool
	Resume    string
	NoSession bool
	// MaxTurns caps each run; 0 means the engine default.
	MaxTurns int
	// Compactor is "digest" (the default) or "summary".
	Compactor string
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger

	// Interactive means a person can answer approval questions (see Runtime.Approvals) and that a
	// missing model is not fatal: the runtime starts without one and Runtime.Notice says how to
	// choose one.
	Interactive bool
	// Approval is the starting approval mode; "" means the settings' approvalMode, else
	// approval.ModeAsk. It applies only when Interactive is set: nobody can answer otherwise.
	Approval approval.Mode
}

// Runtime is an assembled agent and what its front end may change while it runs. It is safe for
// concurrent use.
type Runtime struct {
	home     string
	settings settings.Settings
	creds    *auth.Store
	env      *execenv.Local
	sess     contract.Session
	agent    *agent.Agent
	skills   []prompt.Skill
	gate     *approval.Gate
	prompter *approval.Prompter
	logger   *slog.Logger
	notice   string

	store contract.SessionStore
	opts  agent.Options // the agent options of the first session, reused by later ones

	mu       sync.Mutex             // guards agent, sess and thinking
	thinking contract.ThinkingLevel // the level asked for, re-applied (and clamped) on every model switch
}

// Open assembles a Runtime.
func Open(ctx context.Context, cfg Config) (*Runtime, error) {
	switch {
	case cfg.Continue && cfg.Resume != "":
		return nil, errors.New("use either --continue or --resume, not both")
	case cfg.NoSession && (cfg.Continue || cfg.Resume != ""):
		return nil, errors.New("--no-session cannot continue or resume a session")
	case cfg.Thinking != "" && !contract.ValidThinkingLevel(cfg.Thinking):
		return nil, fmt.Errorf("unknown --thinking level %q", cfg.Thinking)
	case (cfg.Mock != "" || cfg.Provider != nil) && cfg.Model != "":
		return nil, errors.New("use either --mock or --model, not both")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	r := &Runtime{logger: logger}
	var err error
	if r.home = cfg.Home; r.home == "" {
		if r.home, err = session.DefaultHome(); err != nil {
			return nil, err
		}
	}
	if r.settings, err = settings.Load(r.home); err != nil {
		return nil, err
	}
	if r.creds, err = UseCredentials(r.home); err != nil {
		return nil, err
	}
	cwd := cfg.CWD
	if cwd == "" {
		cwd = "."
	}
	if cwd, err = filepath.Abs(cwd); err != nil {
		return nil, err
	}
	if r.env, err = execenv.NewLocal(cwd); err != nil {
		return nil, err
	}
	store, sess, resumed, err := openSession(ctx, cfg, r.home, cwd)
	if err != nil {
		return nil, err
	}
	r.store, r.sess = store, sess

	opts, err := r.agentOptions(cfg)
	if err != nil {
		return nil, err
	}
	opts.Session = sess
	if err := r.chooseModel(cfg, &opts, resumed); err != nil {
		return nil, err
	}
	if cfg.Interactive {
		mode := cfg.Approval
		if mode == "" && r.settings.ApprovalMode != "" {
			if mode, err = approval.ParseMode(r.settings.ApprovalMode); err != nil {
				return nil, fmt.Errorf("settings: approvalMode: %w", err)
			}
		}
		if mode == "" {
			mode = approval.ModeAsk
		}
		r.prompter = approval.NewPrompter()
		r.gate = approval.New(approval.Options{Mode: mode, Ask: r.prompter.Ask, Env: r.env})
	} else {
		r.gate = approval.New(approval.Options{Mode: approval.ModeOff})
	}
	opts.Extensions = append(opts.Extensions, r.gate)
	r.opts = opts // the template for the agents of later sessions (see sessions.go)

	if resumed {
		r.agent, err = agent.FromSession(ctx, sess, opts)
	} else {
		r.agent, err = agent.New(opts)
	}
	if err != nil {
		return nil, err
	}
	r.skills = prompt.DiscoverSkills(ctx, contract.PromptContext{Env: r.env, CWD: r.env.CWD(), GlobalDir: r.home},
		func(msg string) { logger.Warn(msg) })
	return r, nil
}

// Close ends the agent's session, removing its file when nothing was said in it.
func (r *Runtime) Close() {
	r.Agent().Close()
	discardIfEmpty(r.Session(), r.logger)
}

// Agent returns the agent. Front ends drive it directly (Prompt, Steer, Abort, …).
// It changes when the session does (NewSession, ResumeSession, Fork): front ends read it again
// after a switch.
func (r *Runtime) Agent() *agent.Agent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.agent
}

// Session returns the session the agent writes to.
func (r *Runtime) Session() contract.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sess
}

// Env returns the working directory's execution environment.
func (r *Runtime) Env() contract.ExecEnv { return r.env }

// Home returns the L.A.R.P. home directory.
func (r *Runtime) Home() string { return r.home }

// Skills returns the skills found for the working directory.
func (r *Runtime) Skills() []prompt.Skill { return r.skills }

// Notice is a message for the person at startup, e.g. that no model is configured; "" if none.
func (r *Runtime) Notice() string { return r.notice }

// Expand expands a "/skill:<name> args" message into the skill's instructions; other text is
// returned unchanged.
func (r *Runtime) Expand(ctx context.Context, text string) (string, error) {
	out, _, err := prompt.ExpandSkillCommand(ctx, text, r.skills, r.env)
	return out, err
}

// Approvals returns the questions the approval gate asks, or nil for a runtime that is not
// Interactive.
func (r *Runtime) Approvals() *approval.Prompter { return r.prompter }

// ApprovalMode returns the current approval mode.
func (r *Runtime) ApprovalMode() approval.Mode { return r.gate.Mode() }

// SetApprovalMode changes the approval mode for this session; it applies from the next tool call.
// It does nothing for a runtime that is not Interactive.
func (r *Runtime) SetApprovalMode(m approval.Mode) {
	if r.prompter != nil {
		r.gate.SetMode(m)
	}
}

// SaveApprovalMode makes the current approval mode the default for new sessions.
func (r *Runtime) SaveApprovalMode() error {
	return settings.SaveApprovalMode(r.home, string(r.gate.Mode()))
}

// ResetApprovals forgets the tools allowed for the rest of the session.
func (r *Runtime) ResetApprovals() { r.gate.ResetAllowed() }

// openSession returns the session store and the session to write to: a resumed one (resumed=true),
// a new one in home, or a new in-memory one with NoSession.
func openSession(ctx context.Context, cfg Config, home, cwd string) (store contract.SessionStore, s contract.Session, resumed bool, err error) {
	if cfg.NoSession {
		mem := session.NewMemory(session.Options{})
		s, err = mem.Create(ctx, contract.CreateOptions{CWD: cwd})
		return mem, s, false, err
	}
	jsonl := session.NewJSONL(home, session.Options{})
	switch {
	case cfg.Resume != "" && strings.HasSuffix(cfg.Resume, ".jsonl"):
		s, err = jsonl.OpenFile(ctx, cfg.Resume)
		return jsonl, s, true, err
	case cfg.Resume != "":
		s, err = jsonl.Open(ctx, cfg.Resume)
		return jsonl, s, true, err
	case cfg.Continue:
		list, err := jsonl.List(ctx, contract.ListFilter{CWD: cwd})
		if err != nil {
			return nil, nil, false, err
		}
		// The newest session with something in it: one opened and left without a word is no
		// conversation to continue.
		for _, sum := range list {
			if !emptySummary(sum) {
				s, err = jsonl.Open(ctx, sum.ID)
				return jsonl, s, true, err
			}
		}
		return nil, nil, false, fmt.Errorf("no session to continue in %s", cwd)
	}
	s, err = jsonl.Create(ctx, contract.CreateOptions{CWD: cwd})
	return jsonl, s, false, err
}

func (r *Runtime) agentOptions(cfg Config) (agent.Options, error) {
	reg, err := tool.NewRegistry(builtin.All(builtin.Options{})...)
	if err != nil {
		return agent.Options{}, err
	}
	prompts := prompt.NewCache(prompt.Options{Warn: func(msg string) { r.logger.Warn(msg) }})
	cs := r.settings.CompactionSettings()
	home := r.home
	opts := agent.Options{
		Tools: reg, Env: r.env, Files: execenv.NewTracker(), CWD: r.env.CWD(), MaxTurns: cfg.MaxTurns,
		Logger: r.logger, Compaction: &cs,
		SystemBuilder: func(ctx context.Context, pc contract.PromptContext) ([]contract.Section, error) {
			pc.GlobalDir = home
			return prompts.Build(ctx, pc)
		},
	}
	switch cfg.Compactor {
	case "", "digest":
	case "summary":
		opts.Compactor = &compaction.Summary{}
	default:
		return agent.Options{}, fmt.Errorf(`--compactor must be "digest" or "summary", not %q`, cfg.Compactor)
	}
	return opts, nil
}

// chooseModel sets the provider and thinking level. A resumed session keeps its own model and level
// unless the configuration names others. An interactive runtime without a usable model starts on
// a placeholder that tells the person to pick one.
func (r *Runtime) chooseModel(cfg Config, opts *agent.Options, resumed bool) error {
	var level contract.ThinkingLevel
	switch {
	case cfg.Provider != nil:
		opts.Provider = cfg.Provider
	case cfg.Mock != "":
		p, err := larptest.LoadScript(cfg.Mock)
		if err != nil {
			return err
		}
		opts.Provider = p
	case resumed && cfg.Model == "" && !sessionHasNoModel(r.sess):
		// agent.FromSession opens the session's model.
	default:
		c, err := r.resolver().Pick(cfg.Model, r.settings)
		if err != nil {
			if !cfg.Interactive || cfg.Model != "" {
				return err
			}
			opts.Provider = unconfigured{}
			r.notice = "No model is set up yet. Use /login to add an API key, or /model to pick a model."
			r.thinking = r.settings.DefaultThinkingLevel
			return nil
		}
		if c.Warning != "" {
			r.logger.Warn(c.Warning)
		}
		p, err := contract.OpenProvider(c.Model.Provider, c.Model.ID)
		if err != nil {
			return err
		}
		opts.Provider = p
		if !resumed || strings.Contains(cfg.Model, ":") {
			level = c.Thinking
		}
	}
	if cfg.Thinking != "" {
		level = cfg.Thinking
	}
	r.thinking = level
	if r.thinking == "" {
		r.thinking = r.settings.DefaultThinkingLevel
	}
	if level != "" && opts.Provider != nil {
		level = contract.ClampThinkingLevel(opts.Provider.Info(), level)
	}
	opts.Thinking = level
	return nil
}

// UseCredentials makes the providers registered by bifrostx read API keys from home's auth.json
// first and from their environment variables second (pi's order), and returns the store. Keys
// added to the store later are used from the next request on.
func UseCredentials(home string) (*auth.Store, error) {
	creds, err := auth.Open(home)
	if err != nil {
		return nil, err
	}
	byEnv := map[string]string{}
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			byEnv[env] = p
		}
	}
	bifrostx.SetDefault(bifrostx.New(bifrostx.Config{
		MaxRetries: 2, Models: catalog.Lookup,
		Getenv: func(name string) string {
			if p, ok := byEnv[name]; ok {
				if k := creds.Key(p); k != "" {
					return k
				}
			}
			return os.Getenv(name)
		},
	}))
	return creds, nil
}
