package app

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/TangerineGlacier/larp/core/auth"
	"github.com/TangerineGlacier/larp/core/background"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/mcp"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/subagent"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
	"github.com/TangerineGlacier/larp/core/toolsearch"
)

// ExtensionConfig says how to build the extensions every front end puts around its agents
// (TUI-012): the TUI's Runtime and larp-rpc share BuildExtensions, so both judge tool calls, run
// the decision hooks, and offer background jobs and subagents the same way.
type ExtensionConfig struct {
	// Home is the L.A.R.P. home (absolute); CWD the project directory (absolute).
	Home, CWD string
	Settings  settings.Settings
	// CurrentSettings, when set, returns the settings as they are now (after /settings saves),
	// for what can change while larp runs (the subagents' turn limit).
	CurrentSettings func() settings.Settings
	// PermissionMode is the starting mode; "" means the settings' permissions.mode, else ask.
	PermissionMode string
	// HasKey reports whether a provider can be used, for the model tiers and subagent models.
	HasKey func(provider string) bool
	// RunTask runs a subagent's task; nil leaves the subagent tool out.
	RunTask contract.TaskRunner
	// ParentProvider is the model a subagent runs on when its agent names none; nil means the
	// model of the tool call's agent.
	ParentProvider func() contract.Provider
	// NewSession creates a subagent's own session; nil runs children unsaved.
	NewSession func(ctx context.Context, cwd, name string) (contract.Session, error)
	// Approver asks the person to approve the project's MCP servers (.larp/mcp.json) once; nil
	// starts only the global ones ($LARP_HOME/mcp.json), as larp-rpc does (CORE-120).
	Approver contract.Approver
	Logger   *slog.Logger
}

// Extensions are the built extensions, in the order an agent takes them, and the layers a front
// end talks to.
type Extensions struct {
	List       []contract.Extension
	Tiers      route.Set
	Decide     *decide.Layer
	Perms      *permission.Layer
	Background *background.Extension
}

// BuildExtensions builds the permission layer (first: a call it refuses never reaches the decision
// hooks), the MCP client, the decision layer, the background-job tools, tool_search, the subagent
// tool (with RunTask) and the cache breakpoints (last: they mark the request that is sent). The MCP
// client comes before the decision layer and tool_search, so the MCP tools it registers for the
// first request can be shortlisted (decide's tools hook) and searched in it.
func BuildExtensions(cfg ExtensionConfig) (*Extensions, error) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	hasKey := cfg.HasKey
	if hasKey == nil {
		hasKey = func(string) bool { return true }
	}
	resolver := settings.NewResolver(contract.Providers(), hasKey)
	resolver.Providers = contract.Providers()
	tiers, warnings, err := resolver.Tiers(cfg.Settings)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		logger.Warn(w)
	}
	cs := cfg.Settings.CompactionSettings()
	layer, err := decide.Load(decide.LoadOptions{
		Home: cfg.Home, Project: cfg.CWD, Backends: cfg.Settings.DecideBackends(), Tiers: tiers,
		Evict: cfg.Settings.EvictionSettings(), Compaction: cs, Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	perms, err := permission.Load(permission.LoadOptions{
		Config: cfg.Settings.PermissionConfig(), Mode: cfg.PermissionMode, Project: cfg.CWD, Auto: layer.PermissionDecider(),
		Secrets: []string{filepath.Join(cfg.Home, auth.FileName)}, Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	x := &Extensions{Tiers: tiers, Decide: layer, Perms: perms, Background: background.New(background.Options{})}
	x.List = append(x.List, perms,
		mcp.New(mcp.Options{Home: cfg.Home, Project: cfg.CWD, Approver: cfg.Approver, Logger: logger}),
		layer, x.Background, toolsearch.New())
	if cfg.RunTask != nil {
		x.List = append(x.List, subagent.New(subagentOptions(cfg, resolver, hasKey, layer, perms, logger)))
	}
	if b := cfg.Settings.CacheBreakpoints(); b != nil {
		x.List = append(x.List, b)
	}
	return x, nil
}

// subagentOptions wires the subagent tool: children run on the parent's model, or the model their
// agent names (a tier included), under the parent's permission layer, the decision layer and the
// cache breakpoints.
func subagentOptions(cfg ExtensionConfig, resolver settings.Resolver, hasKey func(string) bool, layer *decide.Layer, perms *permission.Layer, logger *slog.Logger) subagent.Options {
	return subagent.Options{
		Run:      cfg.RunTask,
		Home:     cfg.Home,
		Provider: cfg.ParentProvider,
		Resolve: func(ref string) (contract.Provider, error) {
			c, err := resolver.Pick(ref, cfg.Settings)
			if err != nil {
				return nil, err
			}
			if !hasKey(c.Model.Provider) {
				return nil, &NeedKeyError{Provider: c.Model.Provider, EnvVar: bifrostx.EnvVar(c.Model.Provider)}
			}
			return contract.OpenProvider(c.Model.Provider, c.Model.ID)
		},
		Inherit: func(p subagent.Parent) []contract.Extension {
			exts := []contract.Extension{perms.ForChild(p.CustomEntries(permission.GrantEntryType), permission.UserMessages(p.Messages)), layer}
			if b := cfg.Settings.CacheBreakpoints(); b != nil {
				exts = append(exts, b)
			}
			return exts
		},
		NewSession: cfg.NewSession,
		MaxTurns:   cfg.Settings.SubagentMaxTurns,
		CurrentMaxTurns: func() int {
			if cfg.CurrentSettings != nil {
				return cfg.CurrentSettings().SubagentMaxTurns
			}
			return 0
		},
		Builtin: builtin.Options{AllowWritesOutsideCWD: cfg.Settings.PermissionConfig().AllowWritesOutsideCWD},
		Logger:  logger,
	}
}
