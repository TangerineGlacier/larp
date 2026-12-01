package decide

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/decide/route"
)

// Deps is what a hook's Builder gets.
type Deps struct {
	// Hook names the hook, and Policy is its resolved policy (mode, tiers, floors, thresholds,
	// actions). The hook acts only when Policy.Acts() is true; in shadow mode it decides and
	// logs and returns the zero verdict.
	Hook   policy.Hook
	Policy policy.HookPolicy
	// Classifier asks the hook's questions: its tiers as a classify.Tiered, with the policy's
	// timeout. It is never nil. Calls fail rather than panic when a backend is down.
	Classifier contract.Classifier
	// Tiers are the model tiers (Options.Tiers), for the hooks that switch models.
	Tiers route.Set
	// Evict is Options.Evict with its defaults filled in.
	Evict compaction.EvictionSettings
	// Compaction is Options.Compaction.
	Compaction compaction.Settings
	// Log records the hook's decisions and outcomes in the session and reports each decision
	// as a decision event.
	Log *decisionlog.Log
	// Logger receives diagnostics.
	Logger *slog.Logger
}

// Builder registers one decision hook on api. It runs once per agent, for each hook whose mode
// is not off and that has a backend to ask.
type Builder func(api contract.ExtensionAPI, d Deps) error

// builders are the hook implementations that ship with larp, keyed by hook. Each decision-layer
// ticket adds its own, from an init function in its file (escalate: CORE-106, route: CORE-107,
// …; the permission hook is not a builder, see PermissionDecider). A hook that is configured but
// has no builder yet is reported once and skipped.
var builders = map[policy.Hook]Builder{}

// Options is what the binaries pass in.
type Options struct {
	// Policy is the resolved policy (policy.Load).
	Policy policy.Policy
	// Backends are the classifier backends the policy's tiers name (settings decide.backends).
	Backends map[string]classify.BackendConfig
	// Tiers are the model tiers the routing hooks choose between (settings models.tiers,
	// resolved by the binary). A tier left out falls back to the session's model.
	Tiers route.Set
	// Evict tunes the evict hook (settings.json eviction); zero fields take the defaults.
	Evict compaction.EvictionSettings
	// Compaction is the agent's compaction settings, so the compact hook keeps the same recent tail
	// the compactor it stands in for would.
	Compaction compaction.Settings
	// Builders add to or replace the hook implementations that ship with larp, by hook.
	// Tests use it, and so can a program that embeds the engine.
	Builders map[policy.Hook]Builder
	// OpenBackend opens a backend; nil means classify.Open. Tests use it to inject a mock.
	OpenBackend func(classify.BackendConfig) (contract.Classifier, error)
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
}

// Layer is the decision layer for a set of agents. It opens each classifier backend once and
// shares it between the agents it is set up on. Use it as an extension (Extension), or call
// Setup directly.
type Layer struct {
	opts Options
	log  *slog.Logger

	mu     sync.Mutex
	opened map[string]contract.Classifier // by backend name; failures are kept as failing classifiers
	warned map[policy.Hook]bool
}

var _ contract.Extension = (*Layer)(nil)

// Extension returns the decision layer as an extension for agent.Options.Extensions or
// rpc.Options.Extensions. With no hook active it registers nothing, so it costs nothing and
// changes nothing.
func Extension(opts Options) *Layer {
	l := &Layer{opts: opts, log: opts.Logger, opened: map[string]contract.Classifier{}, warned: map[policy.Hook]bool{}}
	if l.log == nil {
		l.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return l
}

// Setup is Extension(opts).Setup(api): it registers every decision hook whose mode is not off.
func Setup(api contract.ExtensionAPI, opts Options) error { return Extension(opts).Setup(api) }

// Tiers returns the model tiers the layer routes between.
func (l *Layer) Tiers() route.Set { return l.opts.Tiers }

// routingHooks are the hooks that switch between model tiers.
var routingHooks = []policy.Hook{policy.HookEscalate, policy.HookRoute}

// tierWarnings names each tier that falls back to the session's model, when a routing hook is
// active: with routing off, unset tiers are expected and not worth a warning on every start.
func tierWarnings(p policy.Policy, tiers route.Set) []string {
	var active []string
	for _, h := range routingHooks {
		if p.Hook(h).Active() {
			active = append(active, string(h))
		}
	}
	if len(active) == 0 {
		return nil
	}
	var out []string
	for _, t := range tiers.Missing() {
		out = append(out, fmt.Sprintf("model tier %q is not set (settings.json models.tiers.%s); the %s hook uses the session's model for it",
			t, t, strings.Join(active, " and ")))
	}
	return out
}

// Name implements contract.Extension.
func (*Layer) Name() string { return "decide" }

// Setup implements contract.Extension: it builds each active hook, in the order of
// policy.Hooks. A hook whose builder fails fails the setup, as any extension does.
func (l *Layer) Setup(api contract.ExtensionAPI) error {
	var log *decisionlog.Log
	for _, h := range policy.Hooks {
		hp := l.opts.Policy.Hook(h)
		if !hp.Active() {
			continue
		}
		build := builders[h]
		if b, ok := l.opts.Builders[h]; ok {
			build = b
		}
		if h == policy.HookPermission && build == nil {
			continue // run by the permission layer, through PermissionDecider (CORE-102)
		}
		if build == nil {
			l.warnOnce(h)
			continue
		}
		if log == nil {
			log = decisionlog.New(appender{api}, decisionlog.WithEvents(api.EmitDecision))
		}
		d := Deps{Hook: h, Policy: hp, Classifier: l.classifier(hp), Tiers: l.opts.Tiers, Evict: l.opts.Evict.Resolved(), Compaction: l.opts.Compaction, Log: log, Logger: l.log.With("hook", string(h))}
		if err := build(api, d); err != nil {
			return fmt.Errorf("decision hook %s: %w", h, err)
		}
	}
	return nil
}

func (l *Layer) warnOnce(h policy.Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.warned[h] {
		l.warned[h] = true
		l.log.Warn("decision hook is configured but not implemented yet; it does nothing", "hook", string(h))
	}
}

// classifier builds a hook's classifier: its tiers, tried in order with the policy's floors,
// under the policy's timeout.
func (l *Layer) classifier(hp policy.HookPolicy) contract.Classifier {
	tiers := make([]contract.Classifier, len(hp.Tiers))
	for i, name := range hp.Tiers {
		tiers[i] = l.backend(name)
	}
	timeout := time.Duration(hp.Timeout)
	if timeout <= 0 {
		timeout = policy.DefaultTimeout
	}
	return classify.WithTimeout(&classify.Tiered{Tiers: tiers, Floors: hp.Floors, QuestionFloors: hp.QuestionFloors()}, timeout)
}

// backend opens a named backend once. A backend that cannot be opened is kept as a classifier
// that fails every call with the reason, so a hook sees it as a down backend, not as a startup
// error that stops the run.
func (l *Layer) backend(name string) contract.Classifier {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, ok := l.opened[name]; ok {
		return c
	}
	var c contract.Classifier
	cfg, ok := l.opts.Backends[name]
	if !ok {
		c = failing{fmt.Errorf("decision backend %q is not defined under decide.backends in settings.json", name)}
	} else if opened, err := l.open(cfg); err != nil {
		l.log.Warn("decision backend cannot be opened; its hooks fall back to no decision", "backend", name, "err", err)
		c = failing{fmt.Errorf("decision backend %q: %w", name, err)}
	} else {
		c = opened
	}
	l.opened[name] = c
	return c
}

func (l *Layer) open(cfg classify.BackendConfig) (contract.Classifier, error) {
	if l.opts.OpenBackend != nil {
		return l.opts.OpenBackend(cfg)
	}
	return classify.Open(cfg)
}

// Status describes the classifier behind a hook: whether the hook is on (or in shadow mode), its
// tiers in order, and the reasons any backend it names cannot be opened. It opens the backends, which
// does nothing but build a client and read its key (ISSUES.md #7).
type Status struct {
	Active   bool
	Mode     policy.Mode
	Tiers    []string
	Problems []string
}

// Status reports the classifier of hook h.
func (l *Layer) Status(h policy.Hook) Status {
	hp := l.opts.Policy.Hook(h)
	st := Status{Active: hp.Active(), Mode: hp.Mode, Tiers: slices.Clone(hp.Tiers)}
	if !st.Active {
		return st
	}
	for _, name := range hp.Tiers {
		if f, ok := l.backend(name).(failing); ok {
			st.Problems = append(st.Problems, f.err.Error())
		}
	}
	return st
}

// failing is a classifier that cannot be reached.
type failing struct{ err error }

// Classify implements contract.Classifier.
func (f failing) Classify(context.Context, *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	return nil, &contract.ProviderError{Message: f.err.Error(), Code: contract.ErrInvalidRequest}
}

// appender writes a decision log's entries through ExtensionAPI.AppendEntry.
type appender struct{ api contract.ExtensionAPI }

// Append implements decisionlog.Appender.
func (a appender) Append(ctx context.Context, e contract.SessionEntry) (contract.SessionEntry, error) {
	c, ok := e.(*contract.CustomEntry)
	if !ok {
		return nil, errors.New("decide: only custom entries can be appended")
	}
	return e, a.api.AppendEntry(ctx, c.CustomType, c.Data)
}

// LoadOptions is what Load needs.
type LoadOptions struct {
	// Home is $LARP_HOME, whose hooks.json is the user's policy, and Project the working
	// directory, whose .larp/hooks.json can only tighten it (decide/policy).
	Home, Project string
	// Backends are the backends defined in settings.json; their names are what the policy's
	// tiers may use.
	Backends map[string]classify.BackendConfig
	// Tiers are the resolved model tiers (Options.Tiers).
	Tiers route.Set
	// Evict tunes the evict hook (Options.Evict).
	Evict compaction.EvictionSettings
	// Compaction is the agent's compaction settings (Options.Compaction).
	Compaction compaction.Settings
	// Logger receives the policy's warnings and diagnostics; nil discards them.
	Logger *slog.Logger
}

// Load reads the policy files and returns the decision layer to pass as an extension. A policy
// file with an error (an unknown key, a tier that names no backend) is an error; values in a
// project file that are looser than the user's are ignored with a warning. With no policy files
// every hook is in its default mode with no tier to ask, so the layer does nothing.
func Load(o LoadOptions) (*Layer, error) {
	names := make([]string, 0, len(o.Backends))
	for n := range o.Backends {
		names = append(names, n)
	}
	loaded, err := policy.Load(policy.LoadOptions{Home: o.Home, Project: o.Project, Backends: names})
	if err != nil {
		return nil, err
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	for _, w := range loaded.Warnings {
		log.Warn(w)
	}
	for _, w := range tierWarnings(loaded.Policy, o.Tiers) {
		log.Warn(w)
	}
	return Extension(Options{Policy: loaded.Policy, Backends: o.Backends, Tiers: o.Tiers, Evict: o.Evict, Compaction: o.Compaction, Logger: log}), nil
}
