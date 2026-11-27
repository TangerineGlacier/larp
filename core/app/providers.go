package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/settings"
)

// Defaults for a custom provider's model that settings.json does not describe.
const (
	customContextWindow = 128_000
	customMaxTokens     = 8_192
)

// UseCustomProviders registers settings.json's providers (TUI-014): OpenAI-compatible servers,
// reached through Bifrost's OpenAI provider, with their models in the catalog. Call it before
// UseCredentials, which reads the registered providers' key variables. Both front ends do.
func UseCustomProviders(st settings.Settings) error {
	for _, name := range slices.Sorted(maps.Keys(st.Providers)) {
		if err := registerCustom(name, st.Providers[name]); err != nil {
			return err
		}
	}
	return nil
}

// checkCustomProvider reports what is wrong with settings.json's provider p, without registering it.
func checkCustomProvider(name string, p settings.CustomProvider) error {
	if p.API != "" && p.API != "openai" {
		return fmt.Errorf("settings: providers.%s: api %q is not supported (only %q)", name, p.API, "openai")
	}
	if len(p.Models) == 0 && !p.Keyless {
		// A keyless (local) server is asked for its models at start (UseLocalProviders).
		return fmt.Errorf("settings: providers.%s: list its models", name)
	}
	for _, m := range p.Models {
		if m.ID == "" {
			return fmt.Errorf("settings: providers.%s: a model without an id", name)
		}
	}
	if err := bifrostx.CheckCustom(name, bifrostx.Custom{BaseURL: p.BaseURL, KeyEnv: p.APIKeyEnv, Keyless: p.Keyless}); err != nil {
		return fmt.Errorf("settings: providers.%s: %w", name, err)
	}
	return nil
}

// registerCustom registers settings.json's provider p and puts its models in the catalog.
func registerCustom(name string, p settings.CustomProvider) error {
	if err := checkCustomProvider(name, p); err != nil {
		return err
	}
	if err := bifrostx.RegisterCustom(name, bifrostx.Custom{BaseURL: p.BaseURL, KeyEnv: p.APIKeyEnv, Keyless: p.Keyless}); err != nil {
		return fmt.Errorf("settings: providers.%s: %w", name, err)
	}
	models := make([]contract.ModelInfo, 0, len(p.Models))
	for _, m := range p.Models {
		info := contract.ModelInfo{
			ID: m.ID, Provider: name, DisplayName: m.Name, API: "openai-completions",
			ContextWindow: m.ContextWindow, MaxOutputTokens: m.MaxTokens, SupportsThinking: m.Reasoning, SupportsImages: m.Images,
		}
		if info.DisplayName == "" {
			info.DisplayName = m.ID
		}
		if info.ContextWindow == 0 {
			info.ContextWindow = customContextWindow
		}
		if info.MaxOutputTokens == 0 {
			info.MaxOutputTokens = localOutput(info.ContextWindow) // 8,192, or a quarter of a small window
		}
		models = append(models, info)
	}
	if len(models) > 0 || !p.Keyless {
		catalog.SetModels(name, models) // a keyless one listing none keeps what discovery found
	}
	return nil
}

// CustomProviders returns settings.json's providers (TUI-033), by name.
func (r *Runtime) CustomProviders() map[string]settings.CustomProvider {
	return maps.Clone(r.Settings().Providers)
}

// ProviderSetup is a custom provider as the TUI's /providers sets it up (TUI-033).
type ProviderSetup struct {
	// Name is its name in model references ("myproxy/model").
	Name string
	// BaseURL is the server's address.
	BaseURL string
	// Key, when not "", is stored in auth.json as the provider's API key.
	Key string
	// Keyless marks a server that takes no key (a local one).
	Keyless bool
	// Models are the model IDs to list. Empty for a keyless server: it is asked at each start.
	Models []string
	// Found are the models the server listed (ListServerModels), whose context windows are kept
	// with the chosen ones, and which a keyless server listing no models uses for this run.
	Found []contract.ModelInfo
	// Options set details for every model in Models; what they leave unset keeps larp's defaults
	// (or, when editing, what each model had).
	Options ProviderOptions
}

// ProviderOptions are what /providers asks after the models (TUI-034). A zero field is unset.
type ProviderOptions struct {
	// ContextWindow and MaxTokens are in tokens; 0 keeps the server's size or the default (128k,
	// and 8,192 output).
	ContextWindow, MaxTokens int
	// Reasoning and Images say whether the models think and take images; nil keeps the default (no).
	Reasoning, Images *bool
	// KeyEnv names the environment variable holding the key; "" keeps LARP_<NAME>_API_KEY (or,
	// when editing, the variable set before).
	KeyEnv string
}

// SaveCustomProvider writes p to settings.json's providers and registers it, so its models are
// in /model at once; an existing provider of the name is updated, keeping what the setup does not
// cover (its key variable, each kept model's details). The key, if any, goes to auth.json.
func (r *Runtime) SaveCustomProvider(p ProviderSetup) error {
	old, existed := r.CustomProviders()[p.Name]
	cp := settings.CustomProvider{BaseURL: strings.TrimSpace(p.BaseURL), Keyless: p.Keyless}
	if existed {
		cp.APIKeyEnv, cp.API = old.APIKeyEnv, old.API
	}
	opt := p.Options
	if opt.KeyEnv = strings.TrimSpace(opt.KeyEnv); opt.KeyEnv != "" {
		if !envName.MatchString(opt.KeyEnv) {
			return fmt.Errorf("key variable %q: use letters, digits and underscores, not starting with a digit", opt.KeyEnv)
		}
		if p.Keyless {
			return fmt.Errorf("%s takes no key, so it needs no key variable", p.Name)
		}
		cp.APIKeyEnv = opt.KeyEnv
	}
	switch {
	case opt.ContextWindow < 0 || opt.MaxTokens < 0:
		return errors.New("the context window and the output limit are a number of tokens")
	case opt.ContextWindow > 0 && opt.MaxTokens >= opt.ContextWindow:
		return fmt.Errorf("an output limit of %d tokens does not fit a context window of %d", opt.MaxTokens, opt.ContextWindow)
	}
	found := map[string]contract.ModelInfo{}
	for _, m := range p.Found {
		found[m.ID] = m
	}
	for _, id := range p.Models {
		m := settings.CustomModel{ID: id}
		if i := slices.IndexFunc(old.Models, func(o settings.CustomModel) bool { return o.ID == id }); existed && i >= 0 {
			m = old.Models[i] // what was written about it by hand stays
		}
		if f, ok := found[id]; ok && f.ContextWindow > 0 && f.ContextWindow != customContextWindow {
			m.ContextWindow, m.MaxTokens = f.ContextWindow, f.MaxOutputTokens // the window the server reported
		}
		if opt.ContextWindow > 0 {
			m.ContextWindow = opt.ContextWindow
			if opt.MaxTokens == 0 && m.MaxTokens >= m.ContextWindow {
				m.MaxTokens = 0 // the server's output cap does not fit the window set: the default
			}
		}
		if opt.MaxTokens > 0 {
			m.MaxTokens = opt.MaxTokens
		}
		if opt.Reasoning != nil {
			m.Reasoning = *opt.Reasoning
		}
		if opt.Images != nil {
			m.Images = *opt.Images
		}
		if window := cmp.Or(m.ContextWindow, customContextWindow); m.MaxTokens >= window { // the window it will have
			return fmt.Errorf("%s: an output limit of %d tokens does not fit its context window of %d", id, m.MaxTokens, window)
		}
		cp.Models = append(cp.Models, m)
	}
	if err := checkCustomProvider(p.Name, cp); err != nil {
		return err
	}
	if p.Key != "" && cp.Keyless {
		return fmt.Errorf("%s takes no key: leave the key empty, or make it a server that needs one", p.Name)
	}
	data, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	if err := r.SaveSetting([]string{"providers", p.Name}, data); err != nil {
		return err
	}
	if err := registerCustom(p.Name, cp); err != nil {
		return err
	}
	if cp.Keyless && len(cp.Models) == 0 {
		catalog.SetModels(p.Name, p.Found)
	}
	if p.Key != "" {
		if err := r.creds.SetKey(p.Name, p.Key); err != nil {
			return fmt.Errorf("saved %s, but its key was not stored: %w", p.Name, err)
		}
	}
	return nil
}

// RemoveCustomProvider deletes settings.json's provider name, its models from the list, and its
// stored key. The model in use cannot be removed. A local server larp knows by name (llamacpp,
// lmstudio) comes back as larp's own, at its usual address.
func (r *Runtime) RemoveCustomProvider(name string) error {
	if _, ok := r.CustomProviders()[name]; !ok {
		return fmt.Errorf("no provider %s in settings.json", name)
	}
	if r.Agent().Provider().Info().Provider == name {
		return fmt.Errorf("%s is in use: switch to another model first (/model)", name)
	}
	if err := r.SaveSetting([]string{"providers", name}, nil); err != nil {
		return err
	}
	bifrostx.UnregisterCustom(name)
	catalog.SetModels(name, nil)
	if _, err := r.creds.Remove(name); err != nil {
		return fmt.Errorf("removed %s, but not its stored key: %w", name, err)
	}
	for _, p := range localPresets {
		if p.name == name {
			return bifrostx.RegisterCustom(name, bifrostx.Custom{BaseURL: p.candidates()[0], Keyless: true})
		}
	}
	return nil
}

// envName is what an environment variable may be called.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// listTimeout bounds asking a server for its models.
const listTimeout = 10 * time.Second

// listClient asks servers for their models; unlike the local probes it goes through a proxy set
// in the environment, since the server may be a hosted one.
var listClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}}

// ListServerModels asks the OpenAI-compatible server at baseURL which models it serves (GET
// /v1/models). A server that needs a key is sent key, else the one stored for name or in its
// environment variable; a keyless (local) one is sent none, and its context sizes are read too, as
// at start.
func (r *Runtime) ListServerModels(ctx context.Context, name, baseURL, key string, keyless bool) ([]contract.ModelInfo, error) {
	if err := bifrostx.CheckCustom(name, bifrostx.Custom{BaseURL: baseURL, Keyless: keyless}); err != nil {
		return nil, err
	}
	if !keyless && key == "" {
		key = r.creds.Key(name)
		if key == "" {
			key = os.Getenv(customKeyEnv(name, r.CustomProviders()[name].APIKeyEnv))
		}
	}
	base := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(baseURL), "/"), "/v1")
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	var models []contract.ModelInfo
	var err error
	if keyless {
		models, err = discover(ctx, name, base)
	} else {
		models, err = openAIModelsWith(ctx, listClient, name, base, key)
	}
	if err != nil {
		return nil, fmt.Errorf("could not list the models at %s: %w", base, err)
	}
	slices.SortFunc(models, func(a, b contract.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return models, nil
}

// customKeyEnv is the environment variable a custom provider's key is read from: env, else
// LARP_<NAME>_API_KEY.
func customKeyEnv(name, env string) string {
	if env != "" {
		return env
	}
	return "LARP_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_API_KEY"
}

// ProviderKeySource says where custom provider name's key comes from (stored, its environment
// variable, none) and names the variable.
func (r *Runtime) ProviderKeySource(name string) (KeySource, string) {
	p := r.CustomProviders()[name]
	env := customKeyEnv(name, p.APIKeyEnv)
	switch {
	case p.Keyless:
		return KeyLocal, ""
	case r.creds.Key(name) != "":
		return KeyStored, env
	case os.Getenv(env) != "":
		return KeyEnv, env
	}
	return KeyNone, env
}
