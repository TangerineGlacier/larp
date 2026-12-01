package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/policy"
)

// DecideBackends are the classifier backends settings.json defines (decide.backends), by name.
func (r *Runtime) DecideBackends() map[string]classify.BackendConfig {
	return r.Settings().DecideBackends()
}

func (r *Runtime) decideBackendNames() []string {
	var names []string
	for n := range r.DecideBackends() {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// SaveDecideBackend adds or replaces a classifier backend in settings.json after checking that its
// configuration is complete. A running session keeps the backends it opened at start: the hooks use a
// new one from the next start (TestDecideBackend tries it at once).
func (r *Runtime) SaveDecideBackend(name string, cfg classify.BackendConfig) error {
	if name == "" || strings.ContainsAny(name, " \t\n.") {
		return fmt.Errorf("a backend's name is one word without dots, not %q", name)
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.SaveSetting([]string{"decide", "backends", name}, raw)
}

// RemoveDecideBackend removes a backend from settings.json. It refuses one that hooks.json names as a
// tier, since the policy would then fail to load at the next start.
func (r *Runtime) RemoveDecideBackend(name string) error {
	if _, ok := r.DecideBackends()[name]; !ok {
		return fmt.Errorf("no decision backend %q", name)
	}
	for _, h := range policy.Hooks {
		hp, ok, err := policy.UserHook(r.home, h, r.decideBackendNames())
		if err != nil {
			return err
		}
		if ok && slices.Contains(hp.Tiers, name) {
			return fmt.Errorf("the %s hook uses %q as a tier in hooks.json: change its tiers first", h, name)
		}
	}
	return r.SaveSetting([]string{"decide", "backends", name}, nil)
}

// TestDecideBackend opens a backend as settings.json now defines it and asks it the permission hook's
// tier question about a read, a build and a call that is hard to undo.
func (r *Runtime) TestDecideBackend(ctx context.Context, name string) ([]decide.ProbeResult, error) {
	cfg, ok := r.DecideBackends()[name]
	if !ok {
		return nil, fmt.Errorf("no decision backend %q (see /decide)", name)
	}
	cls, err := classify.OpenTimeout(cfg, 30*time.Second)
	if err != nil {
		return nil, err
	}
	return decide.Probe(ctx, cls, r.env.CWD()), nil
}

// UserHookPolicy is what the user's hooks.json says about a hook (not the project's file, not the defaults).
func (r *Runtime) UserHookPolicy(h policy.Hook) (policy.HookPolicy, bool, error) {
	return policy.UserHook(r.home, h, r.decideBackendNames())
}

// SetHookTiers writes a hook's mode, tiers (in the order they are tried) and floors to hooks.json, which
// is read at start: it applies from the next start. nil tiers or floors keep what the file has.
func (r *Runtime) SetHookTiers(h policy.Hook, mode policy.Mode, tiers []string, floors []float64) error {
	return policy.SetUserHook(r.home, h, mode, tiers, floors, r.decideBackendNames())
}
