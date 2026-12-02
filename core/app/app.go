// Package app assembles a ready-to-use agent for the larp binary's front ends (print mode and the
// interactive TUI): the L.A.R.P. home and settings, stored credentials, the working directory's
// ExecEnv, the session (new, continued or resumed), the built-in tools, the cached system prompt,
// compaction, skills, the model, and the permission and decision layers that judge every tool call
// (D-081, D-082, D-088, D-089).
//
// It is the composition root that cmd/larp used to inline. It imports no UI library, so a front
// end only renders events and forwards input: everything it can change at runtime (the model,
// API keys, the permission mode) goes through Runtime.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/auth"
	"github.com/TangerineGlacier/larp/core/background"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/prompt"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/subagent"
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
	// MaxOutputTokens caps each response's output tokens below the model's limit; 0 means
	// settings.json's maxOutputTokens, else the model's limit.
	MaxOutputTokens int
	// Compactor is "digest" (the default) or "summary".
	Compactor string
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger

	// Interactive means a missing model is not fatal: the runtime starts without one and
	// Runtime.Notice says how to choose one.
	Interactive bool
	// FetchModels refreshes the model catalog from models.dev in the background when the cached
	// copy is over an hour old (D-101), unless LARP_NO_MODELS_FETCH is set. The cached copy is
	// read either way. Close stops the fetch.
	FetchModels bool
	// PermissionMode is the starting permission mode ("ask", "auto" or "off"); "" means the
	// settings' permissions.mode, else ask. The permission layer judges every tool call in every
	// front end; a call it asks about goes to Approver.
	PermissionMode string
	// Approver answers the questions the permission layer and the decision hooks ask. Nil means
	// no one can answer, and such calls are refused (print mode without --approve-tty). The TUI
	// sets its own on the agent once its program exists (agent.SetApprover).
	Approver contract.Approver
	// RunTask runs a subagent's task; pass headless.RunTask. Nil means the agent has no subagent
	// tool. The app cannot import the headless runner itself.
	RunTask contract.TaskRunner
}

// Runtime is an assembled agent and what its front end may change while it runs. It is safe for
// concurrent use.
type Runtime struct {
	home     string
	settings settings.Settings
	warmer   *cache.Warmer // nil when cache warming is off
	creds    *auth.Store
	env      *execenv.Local
	sess     contract.Session
	agent    *agent.Agent
	skills   []prompt.Skill
	perms    *permission.Layer
	decide   *decide.Layer
	tiers    route.Set
	logger   *slog.Logger
	notice   string

	store contract.SessionStore
	opts  agent.Options // the agent options of the first session, reused by later ones

	stopFetch func()                 // stops the models.dev refreshes and waits for them; nil when none run
	bg        *background.Extension  // the background-job tools, for Jobs and KillJob
	mu        sync.Mutex             // guards agent, sess and thinking
	thinking  contract.ThinkingLevel // the level asked for, re-applied (and clamped) on every model switch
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
	// An absolute home keeps its auth.json a credential path for the permission layer (D-089).
	if r.home, err = filepath.Abs(r.home); err != nil {
		return nil, err
	}
	if r.settings, err = settings.Load(r.home); err != nil {
		return nil, err
	}
	if err := UseCustomProviders(r.settings); err != nil {
		return nil, err
	}
	if cfg.Provider == nil && cfg.Mock == "" { // a test's or script's model needs no local servers
		UseLocalProviders(ctx, r.settings, r.logger)
	}
	if r.creds, err = UseCredentials(r.home); err != nil {
		return nil, err
	}
	r.useCatalog()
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
	// The TUI attaches its approver to the agent after Open returns, so in an interactive runtime
	// the extensions ask whichever approver the agent has when they ask (agentApprover).
	extApprover := cfg.Approver
	if extApprover == nil && cfg.Interactive {
		extApprover = agentApprover{r}
	}
	x, err := BuildExtensions(ExtensionConfig{
		Home: r.home, CWD: cwd, Settings: r.settings, CurrentSettings: r.Settings, PermissionMode: cfg.PermissionMode, HasKey: r.hasKey,
		RunTask: cfg.RunTask, ParentProvider: func() contract.Provider { return r.Agent().Provider() },
		NewSession: func(ctx context.Context, cwd, name string) (contract.Session, error) {
			s, err := r.store.Create(ctx, contract.CreateOptions{CWD: cwd, ParentSession: r.parentRef(ctx, r.Session())})
			if err != nil {
				return nil, err
			}
			if _, err := s.Append(ctx, &contract.SessionInfoEntry{Name: name}); err != nil {
				return nil, err
			}
			return s, nil
		},
		Approver: extApprover, Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	r.tiers, r.perms, r.bg, r.decide = x.Tiers, x.Perms, x.Background, x.Decide
	opts.Extensions = append(opts.Extensions, x.List...)
	if r.warmer = r.settings.CacheWarmer(); r.warmer != nil {
		opts.Extensions = append(opts.Extensions, r.warmer) // after the breakpoints: it repeats the hinted request
	}
	opts.Approver = cfg.Approver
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
	if cfg.FetchModels {
		r.fetchCatalog(ctx) // last: nothing below can fail and leave it running
	}
	return r, nil
}

// Close ends the agent's session, removing its file when nothing was said in it.
func (r *Runtime) Close() {
	if r.stopFetch != nil {
		r.stopFetch()
	}
	r.Agent().Close()
	discardIfEmpty(r.Session(), r.logger)
}

// catalogOptions are where the models.dev copy is cached and which providers it keeps.
func (r *Runtime) catalogOptions() catalog.Options {
	return catalog.Options{CacheDir: filepath.Join(r.home, "cache"), Providers: bifrostx.BuiltinProviders()}
}

// useCatalog overlays the cached models.dev copy on the model catalog (D-101). A copy that cannot
// be read is ignored: the embedded catalog stays.
func (r *Runtime) useCatalog() { UseCatalog(r.home, r.logger) }

// UseCatalog overlays the models.dev copy cached in home (by larp's TUI) on the model catalog,
// without touching the network, for front ends that do not build their agent through Open
// (larp-rpc). A copy that cannot be read is logged at debug level and ignored: the embedded
// catalog stays. logger may be nil.
func UseCatalog(home string, logger *slog.Logger) {
	// Custom and local providers list their own models (settings.json, or what the server serves).
	err := catalog.Use(catalog.Options{CacheDir: filepath.Join(home, "cache"), Providers: bifrostx.BuiltinProviders()})
	if err != nil && logger != nil {
		logger.Debug("model catalog: cached models.dev copy ignored", "err", err)
	}
}

// catalogCheckEvery is how often a long-running front end checks whether the cached models.dev
// copy has gone stale (catalog.Stale: 8 hours, or a new day); a variable for tests.
var catalogCheckEvery = 30 * time.Minute

// fetchCatalog refreshes the cached models.dev copy in the background: now if it is stale, then
// whenever it goes stale while the runtime is open. A failure (offline, an error reply) keeps the
// cached or embedded copy and is tried again at the next check. Close stops it.
func (r *Runtime) fetchCatalog(ctx context.Context) {
	if catalog.FetchDisabled() {
		return
	}
	opts := r.catalogOptions()
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(catalogCheckEvery)
		defer tick.Stop()
		for {
			if catalog.Stale(opts) {
				changed, err := catalog.Refresh(ctx, opts)
				switch {
				case err != nil && ctx.Err() == nil:
					r.logger.Debug("model catalog: models.dev refresh failed; using the cached or embedded copy", "err", err)
				case changed:
					r.logger.Debug("model catalog: refreshed from models.dev", "source", catalog.DevSource())
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	r.stopFetch = func() { cancel(); <-done }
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

// Settings returns the settings as read from $LARP_HOME/settings.json (Open, then each SaveSetting).
func (r *Runtime) Settings() settings.Settings {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings
}

// SaveSetting writes value (JSON; nil removes the key) at path in $LARP_HOME/settings.json (see
// settings.Set) and reloads the
// settings. Most take effect for new sessions; the caller applies what it can to this one.
func (r *Runtime) SaveSetting(path []string, value json.RawMessage) error {
	if err := settings.Set(r.home, path, value); err != nil {
		return err
	}
	st, err := settings.Load(r.home)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.settings = st
	r.mu.Unlock()
	return nil
}

// UserActive tells the cache warmer the user is typing, so another request is likely (CORE-115).
// It does nothing when warming is off.
func (r *Runtime) UserActive() {
	if r.warmer != nil {
		r.warmer.Active()
	}
}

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

// Tiers returns the model tiers settings.json names (models.tiers), as passed to the decision
// layer. A tier left out uses the session's model.
func (r *Runtime) Tiers() route.Set { return r.tiers }

// PermissionMode returns the current permission mode.
func (r *Runtime) PermissionMode() permission.Mode { return r.perms.Mode() }

// AutoModeReady reports whether auto mode has a classifier: the permission hook is on in
// hooks.json with a backend. Without one, auto mode asks as ask mode does.
func (r *Runtime) AutoModeReady() bool { return r.perms.AutoReady() }

// ClassifierStatus is the state of the classifier behind auto mode (the permission hook): whether it
// is on, its tiers, and why a backend it names cannot be opened.
func (r *Runtime) ClassifierStatus() decide.Status {
	if r.decide == nil {
		return decide.Status{}
	}
	return r.decide.Status(policy.HookPermission)
}

// SetPermissionMode changes the permission mode for this session; it applies from the next tool
// call.
func (r *Runtime) SetPermissionMode(m permission.Mode) error { return r.perms.SetMode(m) }

// SavePermissionMode makes the current permission mode the default for new sessions
// (permissions.mode in settings.json).
func (r *Runtime) SavePermissionMode() error {
	return settings.SavePermissionMode(r.home, r.perms.Mode())
}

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
		id, err := findSession(ctx, jsonl, cwd, cfg.Resume)
		if err != nil {
			return nil, nil, false, err
		}
		s, err = jsonl.Open(ctx, id)
		return jsonl, s, true, err
	case cfg.Continue:
		list, err := jsonl.List(ctx, contract.ListFilter{CWD: cwd})
		if err != nil {
			return nil, nil, false, err
		}
		// The newest session with something in it: one opened and left without a word is no
		// conversation to continue.
		for _, sum := range list {
			if !emptySummary(sum) && !subagent.IsChildSession(sum.Name) {
				s, err = jsonl.Open(ctx, sum.ID)
				return jsonl, s, true, err
			}
		}
		return nil, nil, false, fmt.Errorf("no session to continue in %s", cwd)
	}
	s, err = jsonl.Create(ctx, contract.CreateOptions{CWD: cwd})
	return jsonl, s, false, err
}

// newToolRegistry returns a registry of the built-in tools. Every agent has its own, since the
// extensions that add tools (subagent, background jobs) do so in each agent's setup.
func (r *Runtime) newToolRegistry() (*tool.Registry, error) {
	return tool.NewRegistry(builtin.All(builtin.Options{AllowWritesOutsideCWD: r.settings.PermissionConfig().AllowWritesOutsideCWD})...)
}

func (r *Runtime) agentOptions(cfg Config) (agent.Options, error) {
	reg, err := r.newToolRegistry()
	if err != nil {
		return agent.Options{}, err
	}
	prompts := prompt.NewCache(prompt.Options{Warn: func(msg string) { r.logger.Warn(msg) }})
	cs := r.settings.CompactionSettings()
	home := r.home
	opts := agent.Options{
		Tools: reg, Env: r.env, Files: execenv.NewTracker(), CWD: r.env.CWD(), MaxTurns: cmp.Or(cfg.MaxTurns, r.settings.MaxTurns), MaxOutputTokens: cmp.Or(cfg.MaxOutputTokens, r.settings.MaxOutputTokens),
		Logger: r.logger, Compaction: &cs,
		SystemBuilder: func(ctx context.Context, pc contract.PromptContext) ([]contract.Section, error) {
			pc.GlobalDir = home
			return prompts.Build(ctx, pc)
		},
	}
	c, err := NewCompactor(cfg.Compactor, cs)
	if err != nil {
		return agent.Options{}, err
	}
	opts.Compactor = c
	return opts, nil
}

// NewCompactor returns the compactor --compactor names, set up from settings.json's compaction
// settings: nil for "digest" (or ""), which the agent builds itself from the same settings, and a
// summary compactor that keeps the same recent tail (keepRecentTokens) for "summary". The larp
// command defaults to "summary" (D-114); an embedder that names none gets the digest.
func NewCompactor(name string, cs compaction.Settings) (contract.Compactor, error) {
	switch name {
	case "", "digest":
		return nil, nil
	case "summary":
		return &compaction.Summary{KeepRecentTokens: cs.KeepRecent()}, nil
	}
	return nil, fmt.Errorf(`--compactor must be "digest" or "summary", not %q`, name)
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
// added to the store later are used from the next request on. The rest of the current default
// client's configuration (base URLs, keys given in code) is kept.
func UseCredentials(home string) (*auth.Store, error) {
	creds, err := auth.Open(home)
	if err != nil {
		return nil, err
	}
	credsClient.Lock()
	defer credsClient.Unlock()
	cur := bifrostx.Default()
	cfg := cur.Config()
	if cfg.Models == nil {
		cfg.Models = catalog.Lookup
	}
	// When the default client is one made here, wrap what it wrapped, not it: otherwise each call
	// adds a layer, and a later home falls back to an earlier home's keys.
	getenv := cfg.Getenv
	if cur == credsClient.made {
		getenv = credsClient.base
	}
	cfg.Getenv = func(name string) string {
		// Looked up at each request: a provider added later (/providers) gets its stored key too.
		for _, p := range bifrostx.Providers() {
			if bifrostx.EnvVar(p) == name {
				if k := creds.Key(p); k != "" {
					return k
				}
				break
			}
		}
		return getenv(name)
	}
	// The replaced client is not closed: providers opened from it keep using it (SetDefault).
	c := bifrostx.New(cfg)
	credsClient.made, credsClient.base = c, getenv
	bifrostx.SetDefault(c)
	return creds, nil
}

// credsClient is the client UseCredentials last made the default, and the Getenv it wrapped.
var credsClient struct {
	sync.Mutex
	made *bifrostx.Client
	base func(string) string
}
