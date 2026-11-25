package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/auth"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/settings"
)

// KeySource says where a provider's API key comes from.
type KeySource string

// Key sources.
const (
	KeyStored KeySource = "stored" // $LARP_HOME/auth.json
	KeyEnv    KeySource = "env"    // the provider's environment variable
	KeyLocal  KeySource = "local"  // a local server that needs no key (Ollama)
	KeyNone   KeySource = "none"   // no key: the provider cannot be used yet
)

// ProviderStatus describes one registered provider.
type ProviderStatus struct {
	Name string
	// EnvVar is the environment variable holding its API key; "" for a local server.
	EnvVar string
	Source KeySource
	// Models is how many models the catalog knows for it (0 for Ollama, which serves whatever is
	// pulled).
	Models int
}

// Ready reports whether the provider can be used.
func (p ProviderStatus) Ready() bool { return p.Source != KeyNone }

// ModelOption is a model a person can switch to.
type ModelOption struct {
	Info contract.ModelInfo
	// Ready reports whether its provider has a key.
	Ready bool
	// Current marks the model in use.
	Current bool
	// ReleaseDate ("2026-11-09") and Status ("", "alpha", "beta", "deprecated") come from
	// models.dev; both are "" for a model it does not list.
	ReleaseDate, Status string
}

// Ref returns "provider/id".
func (m ModelOption) Ref() string { return m.Info.Provider + "/" + m.Info.ID }

// NeedKeyError is returned by SwitchModel for a provider without an API key.
type NeedKeyError struct{ Provider, EnvVar string }

func (e *NeedKeyError) Error() string {
	return fmt.Sprintf("no API key for %s: add one with /login %s, or set %s", e.Provider, e.Provider, e.EnvVar)
}

// Providers returns the registered providers and whether each has a key, sorted by name.
func (r *Runtime) Providers() []ProviderStatus {
	var out []ProviderStatus
	for _, name := range contract.Providers() {
		if !slices.Contains(bifrostx.Providers(), name) {
			continue // a test or mock registration, not a real provider
		}
		out = append(out, ProviderStatus{
			Name: name, EnvVar: bifrostx.EnvVar(name), Source: r.keySource(name), Models: len(catalog.Models(name)),
		})
	}
	return out
}

func (r *Runtime) keySource(provider string) KeySource { return Source(r.creds, provider) }

// Source says where provider's API key comes from: creds (which may be nil), else the
// environment.
func Source(creds *auth.Store, provider string) KeySource {
	switch {
	case bifrostx.Keyless(provider):
		return KeyLocal
	case creds.Key(provider) != "":
		return KeyStored
	}
	if env := bifrostx.EnvVar(provider); env != "" && os.Getenv(env) != "" {
		return KeyEnv
	}
	return KeyNone
}

func (r *Runtime) hasKey(provider string) bool { return r.keySource(provider) != KeyNone }

func (r *Runtime) resolver() settings.Resolver {
	res := settings.NewResolver(contract.Providers(), r.hasKey)
	res.Providers = contract.Providers()
	return res
}

// Models returns every model of the registered providers: those with a key first, then by
// provider, then newest first (models.dev's release dates; undated ones last), then by ID. The
// current model is marked.
func (r *Runtime) Models() []ModelOption {
	cur := r.Agent().Provider().Info()
	var out []ModelOption
	for _, m := range r.resolver().Models {
		meta, _ := catalog.MetaOf(m.Provider, m.ID)
		out = append(out, ModelOption{
			Info: m, Ready: r.hasKey(m.Provider), Current: m.Provider == cur.Provider && m.ID == cur.ID,
			ReleaseDate: meta.ReleaseDate, Status: meta.Status,
		})
	}
	slices.SortStableFunc(out, func(a, b ModelOption) int {
		switch {
		case a.Ready != b.Ready:
			if a.Ready {
				return -1
			}
			return 1
		case a.Info.Provider != b.Info.Provider:
			return strings.Compare(a.Info.Provider, b.Info.Provider)
		case a.ReleaseDate != b.ReleaseDate:
			return strings.Compare(b.ReleaseDate, a.ReleaseDate) // newest first; undated last
		}
		return strings.Compare(a.Info.ID, b.Info.ID)
	})
	return out
}

// RecentModels returns the models last switched to ("provider/id"), the latest first.
func (r *Runtime) RecentModels() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.settings.RecentModels)
}

// HasModel reports whether a real model is in use (false while the runtime waits for /model).
func (r *Runtime) HasModel() bool {
	_, none := r.Agent().Provider().(unconfigured)
	return !none
}

// SwitchModel resolves ref and makes it the agent's model, re-applying the thinking level (a ":level"
// suffix sets a new one). It saves the model as the default for new sessions, as pi's model
// selector does. It fails with agent.ErrBusy during a run, and with *NeedKeyError when the
// provider has no API key.
func (r *Runtime) SwitchModel(ref string) (contract.ModelInfo, string, error) {
	c, err := r.resolver().Resolve(ref)
	if err != nil {
		return contract.ModelInfo{}, "", err
	}
	if !r.hasKey(c.Model.Provider) {
		return contract.ModelInfo{}, "", &NeedKeyError{Provider: c.Model.Provider, EnvVar: bifrostx.EnvVar(c.Model.Provider)}
	}
	p, err := contract.OpenProvider(c.Model.Provider, c.Model.ID)
	if err != nil {
		return contract.ModelInfo{}, "", err
	}
	if err := r.Agent().SetProvider(p); err != nil {
		return contract.ModelInfo{}, "", err
	}
	r.mu.Lock()
	if c.Thinking != "" {
		r.thinking = c.Thinking
	}
	level := r.thinking
	r.mu.Unlock()
	if level == "" {
		level = settings.DefaultThinkingLevel
	}
	if _, err := r.Agent().SetThinking(level); err != nil {
		return contract.ModelInfo{}, "", err
	}
	info := p.Info()
	warning := c.Warning
	if err := settings.SaveDefaultModel(r.home, info.Provider, info.ID); err != nil {
		warning = strings.TrimSpace(warning + " (not saved as the default: " + err.Error() + ")")
	}
	if recent, err := settings.SaveRecentModel(r.home, info.Provider+"/"+info.ID); err == nil {
		r.mu.Lock()
		r.settings.RecentModels = recent
		r.mu.Unlock()
	}
	r.notice = ""
	return info, warning, nil
}

// SetAPIKey stores an API key for provider in $LARP_HOME/auth.json. It is used from the next
// request on, also by the model in use.
func (r *Runtime) SetAPIKey(provider, key string) error {
	if !slices.Contains(bifrostx.Providers(), provider) {
		return fmt.Errorf("unknown provider %q (known: %s)", provider, strings.Join(bifrostx.Providers(), ", "))
	}
	if bifrostx.Keyless(provider) {
		return fmt.Errorf("%s runs locally and needs no API key", provider)
	}
	return r.creds.SetKey(provider, key)
}

// RemoveAPIKey deletes provider's stored key. It reports whether one was stored; a key in the
// environment is not affected.
func (r *Runtime) RemoveAPIKey(provider string) (bool, error) { return r.creds.Remove(provider) }

// CredentialsPath is the file API keys are stored in.
func (r *Runtime) CredentialsPath() string { return r.creds.Path() }

// unconfiguredName is the provider name of the placeholder model.
const unconfiguredName = "none"

// unconfigured is the placeholder model of an interactive runtime started without a usable model:
// every request fails with a message saying how to pick one.
type unconfigured struct{}

// Info describes the placeholder.
func (unconfigured) Info() contract.ModelInfo {
	return contract.ModelInfo{ID: "no-model", Provider: unconfiguredName, DisplayName: "no model"}
}

// Stream fails every request with a hint to pick a model.
func (unconfigured) Stream(context.Context, *contract.Request) <-chan contract.ProviderEvent {
	ch := make(chan contract.ProviderEvent, 1)
	ch <- &contract.StreamError{Error: contract.ProviderError{
		Message: "no model is set up: use /login to add an API key, or /model to pick a model", Code: contract.ErrAuth,
	}}
	close(ch)
	return ch
}

// sessionHasNoModel reports whether a session's current model is the placeholder (it was saved
// before a model was chosen), so resuming it must pick a model as a new session does.
func sessionHasNoModel(s contract.Session) bool {
	_, ref, err := s.BuildContext()
	return err == nil && ref != nil && ref.Provider == unconfiguredName
}

// TierChoice is a model tier as a session would use it.
type TierChoice struct {
	Tier  route.Tier
	Model route.Model
	// Set is false for a tier settings.json leaves out: it uses the session's model, which is
	// the zero Model when no model can be chosen.
	Set bool
}

// ListTiers resolves the model tiers in home's settings.json (models.tiers) for --list-tiers.
// model is the session's model reference (--model), "" for the default; the tiers left out
// fall back to it. The warnings are the resolver's and, when no session model can be chosen,
// why not.
func ListTiers(home, model string) ([]TierChoice, []string, error) {
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, nil, err
	}
	st, err := settings.Load(home)
	if err != nil {
		return nil, nil, err
	}
	creds, err := UseCredentials(home)
	if err != nil {
		return nil, nil, err
	}
	usable := func(p string) bool { return Source(creds, p) != KeyNone }
	res := settings.NewResolver(contract.Providers(), usable)
	set, warnings, err := res.Tiers(st)
	if err != nil {
		return nil, nil, err
	}
	var cur route.Model
	if len(set.Missing()) > 0 {
		c, err := res.Pick(model, st)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("no session model for the tiers that are not set: %v", err))
		} else {
			cur = route.Model{Info: c.Model, Thinking: c.Thinking}
		}
	}
	out := make([]TierChoice, 0, len(route.Tiers))
	for _, t := range route.Tiers {
		m, ok := set.Pick(t, cur)
		out = append(out, TierChoice{Tier: t, Model: m, Set: ok})
	}
	return out, warnings, nil
}
