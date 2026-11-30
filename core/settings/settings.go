// Package settings reads the user's settings ($LARP_HOME/settings.json) and resolves model
// references such as "anthropic/claude-sonnet-5-5:high" against the model catalog, for the larp
// and larp-rpc binaries (CORE-085, a minimal port of pi's settings-manager.ts and
// model-resolver.ts). API keys are not settings: providers read them from their environment
// variables (see bifrostx.EnvVar).
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/permission"
)

// FileName is the settings file inside the L.A.R.P. home directory.
const FileName = "settings.json"

// DefaultThinkingLevel is the thinking level when neither a flag, a model reference suffix nor
// the settings choose one (pi's default).
const DefaultThinkingLevel = contract.ThinkingMedium

// Settings are the user's defaults. The JSON field names are pi's.
type Settings struct {
	// DefaultProvider and DefaultModel name the model used when none is given.
	DefaultProvider string `json:"defaultProvider,omitempty"`
	DefaultModel    string `json:"defaultModel,omitempty"`
	// DefaultThinkingLevel is the thinking level used when none is given.
	DefaultThinkingLevel contract.ThinkingLevel `json:"defaultThinkingLevel,omitempty"`
	// Compaction overrides the engine's compaction settings; unset fields keep the defaults.
	Compaction *Compaction `json:"compaction,omitempty"`
	// Decide configures the decision layer (a larp extra pi ignores).
	Decide *Decide `json:"decide,omitempty"`
	// Permissions sets the permission mode and rules (a larp extra pi ignores).
	Permissions *permission.Config `json:"permissions,omitempty"`
	// Models names the model tiers the decision layer routes between (a larp extra pi ignores).
	Models *Models `json:"models,omitempty"`
	// MaxOutputTokens caps each response's output tokens below the model's limit; 0 means the
	// model's limit (a larp extra pi ignores). OpenRouter reserves credit for the whole cap, so a
	// small balance needs one. --max-output-tokens wins over it.
	MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	// MaxTurns is the most turns (model calls) one message may take before the run stops; 0 means
	// the engine's default (50). --max-turns wins over it (a larp extra pi ignores).
	MaxTurns int `json:"maxTurns,omitempty"`
	// SubagentMaxTurns is the same cap for each subagent; 0 means 30.
	SubagentMaxTurns int `json:"subagentMaxTurns,omitempty"`
	// RecentModels are the models last switched to ("provider/id"), the latest first; the TUI's
	// model picker lists them first. SaveRecentModel keeps it.
	RecentModels []string `json:"recentModels,omitempty"`
	// TUI holds the interactive UI's own settings (TUI-021).
	TUI *TUI `json:"tui,omitempty"`
	// Providers adds OpenAI-compatible providers by name (TUI-014): a proxy, vLLM, LM Studio, a
	// company gateway.
	Providers map[string]CustomProvider `json:"providers,omitempty"`
	// Eviction tunes the evict decision hook (a larp extra pi ignores); unset fields keep the
	// defaults.
	Eviction *compaction.EvictionSettings `json:"eviction,omitempty"`
	// PromptCache configures prompt-cache breakpoints (a larp extra pi ignores).
	PromptCache *PromptCache `json:"promptCache,omitempty"`
}

// PromptCache is the "promptCache" object of the settings file. Breakpoints are on by default:
// a provider that does not cache ignores them.
type PromptCache struct {
	// Enabled turns breakpoints off when false.
	Enabled *bool `json:"enabled,omitempty"`
	// TTL is how long the provider keeps the prefix: "5m" (the default) or "1h". A longer one
	// costs more to write.
	TTL string `json:"ttl,omitempty"`
	// Messages marks the newest message too, so the conversation so far is reused (default true).
	Messages *bool `json:"messages,omitempty"`
	// Warm keeps the cached prefix warm while the user is idle (CORE-115); off unless set.
	Warm *PromptCacheWarm `json:"warm,omitempty"`
}

// PromptCacheWarm is the "promptCache.warm" object: cache warming is on when MaxSpendUSD is above 0.
type PromptCacheWarm struct {
	// MaxSpendUSD is the most one session's refreshes may cost, in US dollars.
	MaxSpendUSD float64 `json:"maxSpendUsd"`
}

// Models is the "models" object of the settings file.
type Models struct {
	// Tiers maps a tier (small, mid, frontier) to a model reference ("provider/id:level"),
	// resolved like --model. A tier left out falls back to the session's model.
	Tiers map[string]string `json:"tiers,omitempty"`
}

// Decide is the "decide" object of the settings file. It says what classifier backends exist
// and how to reach them (secrets live here); the policy file (hooks.json) says how each
// decision hook uses them, by backend name.
type Decide struct {
	// Backends maps a backend name to its configuration. See classify.BackendConfig.
	Backends map[string]classify.BackendConfig `json:"backends,omitempty"`
}

// Compaction is the "compaction" object of the settings file.
type Compaction struct {
	Enabled          *bool `json:"enabled,omitempty"`
	ReserveTokens    *int  `json:"reserveTokens,omitempty"`
	KeepRecentTokens *int  `json:"keepRecentTokens,omitempty"`
	// DefaultContextWindow is the window assumed for a model that reports none (default 128k).
	DefaultContextWindow *int `json:"defaultContextWindow,omitempty"`
}

// Load reads the settings in home. A missing file gives empty settings; a file that cannot be
// parsed, or that names an unknown thinking level, is an error naming the file.
func Load(home string) (Settings, error) {
	path := filepath.Join(home, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("settings: %w", err)
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("settings: %s: %w", path, err)
	}
	if s.DefaultThinkingLevel != "" && !contract.ValidThinkingLevel(s.DefaultThinkingLevel) {
		return Settings{}, fmt.Errorf("settings: %s: unknown defaultThinkingLevel %q", path, s.DefaultThinkingLevel)
	}
	if c := s.Compaction; c != nil {
		for name, v := range map[string]*int{"reserveTokens": c.ReserveTokens, "keepRecentTokens": c.KeepRecentTokens, "defaultContextWindow": c.DefaultContextWindow} {
			if v != nil && *v < 0 {
				return Settings{}, fmt.Errorf("settings: %s: compaction.%s must not be negative", path, name)
			}
		}
	}
	if s.Decide != nil {
		for _, name := range slices.Sorted(maps.Keys(s.Decide.Backends)) {
			if err := s.Decide.Backends[name].Validate(); err != nil {
				return Settings{}, fmt.Errorf("settings: %s: decide.backends.%s: %w", path, name, err)
			}
		}
	}
	if s.MaxOutputTokens < 0 {
		return Settings{}, fmt.Errorf("settings: %s: maxOutputTokens must not be negative", path)
	}
	if s.MaxTurns < 0 || s.SubagentMaxTurns < 0 {
		return Settings{}, fmt.Errorf("settings: %s: maxTurns and subagentMaxTurns must not be negative", path)
	}
	if e := s.Eviction; e != nil {
		for name, v := range map[string]int{
			"keepRecentTurns": e.KeepRecentTurns, "everyTurns": e.EveryTurns, "minItemTokens": e.MinItemTokens,
			"minSavedTokens": e.MinSavedTokens, "maxItems": e.MaxItems,
		} {
			if v < 0 {
				return Settings{}, fmt.Errorf("settings: %s: eviction.%s must not be negative", path, name)
			}
		}
	}
	if c := s.PromptCache; c != nil && c.Warm != nil && c.Warm.MaxSpendUSD < 0 {
		return Settings{}, fmt.Errorf("settings: %s: promptCache.warm.maxSpendUsd %v is negative", path, c.Warm.MaxSpendUSD)
	}
	if c := s.PromptCache; c != nil && c.TTL != "5m" && c.TTL != "1h" && c.TTL != "" {
		return Settings{}, fmt.Errorf("settings: %s: promptCache.ttl %q is not 5m or 1h", path, c.TTL)
	}
	if s.Models != nil {
		for _, name := range slices.Sorted(maps.Keys(s.Models.Tiers)) {
			if _, err := route.ParseTier(name); err != nil {
				return Settings{}, fmt.Errorf("settings: %s: models.tiers: %w", path, err)
			}
			if strings.TrimSpace(s.Models.Tiers[name]) == "" {
				return Settings{}, fmt.Errorf("settings: %s: models.tiers.%s is empty", path, name)
			}
		}
	}
	if s.Permissions != nil {
		if err := s.Permissions.Validate(); err != nil {
			return Settings{}, fmt.Errorf("settings: %s: %w", path, err)
		}
	}
	return s, nil
}

// EvictionSettings returns the eviction settings with the defaults filled in.
func (s Settings) EvictionSettings() compaction.EvictionSettings {
	if s.Eviction == nil {
		return compaction.EvictionSettings{}.Resolved()
	}
	return s.Eviction.Resolved()
}

// CacheBreakpoints returns the extension that places prompt-cache breakpoints, or nil when the
// settings turn them off. Register it after every extension that edits the request.
func (s Settings) CacheBreakpoints() *cache.Breakpoints {
	b := &cache.Breakpoints{Messages: true}
	if c := s.PromptCache; c != nil {
		if c.Enabled != nil && !*c.Enabled {
			return nil
		}
		b.TTL = c.TTL
		if c.Messages != nil {
			b.Messages = *c.Messages
		}
	}
	return b
}

// CacheWarmer returns the extension that keeps the cached prefix warm, or nil when warming is not
// set (promptCache.warm.maxSpendUsd) or breakpoints are off. Register it after CacheBreakpoints.
func (s Settings) CacheWarmer() *cache.Warmer {
	c := s.PromptCache
	if c == nil || c.Warm == nil || c.Warm.MaxSpendUSD <= 0 || s.CacheBreakpoints() == nil {
		return nil
	}
	w := &cache.Warmer{MaxSpend: c.Warm.MaxSpendUSD}
	if c.TTL == "1h" {
		w.TTL = time.Hour
	}
	return w
}

// DecideBackends returns the classifier backends the settings define, by name. It is nil
// when there are none.
func (s Settings) DecideBackends() map[string]classify.BackendConfig {
	if s.Decide == nil {
		return nil
	}
	return s.Decide.Backends
}

// PermissionConfig returns the permissions settings; the zero Config (mode ask, no rules)
// when there are none.
func (s Settings) PermissionConfig() permission.Config {
	if s.Permissions == nil {
		return permission.Config{}
	}
	return *s.Permissions
}

// TierRefs returns the model reference of each tier the settings name; nil when there are none.
func (s Settings) TierRefs() map[route.Tier]string {
	if s.Models == nil || len(s.Models.Tiers) == 0 {
		return nil
	}
	out := make(map[route.Tier]string, len(s.Models.Tiers))
	for name, ref := range s.Models.Tiers {
		out[route.Tier(name)] = ref // Load checked the names
	}
	return out
}

// CompactionSettings returns the engine's compaction settings with the user's overrides applied.
func (s Settings) CompactionSettings() compaction.Settings {
	out := compaction.DefaultSettings
	if c := s.Compaction; c != nil {
		if c.Enabled != nil {
			out.Enabled = *c.Enabled
		}
		if c.ReserveTokens != nil {
			out.ReserveTokens = *c.ReserveTokens
		}
		if c.KeepRecentTokens != nil {
			out.KeepRecentTokens = *c.KeepRecentTokens
		}
		if c.DefaultContextWindow != nil {
			out.DefaultContextWindow = *c.DefaultContextWindow
		}
	}
	return out
}

// SaveDefaultModel records provider/model as the default model in home's settings file, as pi's
// model selector does. Every other field in the file, including ones larp does not read, is kept.
func SaveDefaultModel(home, provider, model string) error {
	return update(home, map[string]any{"defaultProvider": provider, "defaultModel": model})
}

// CustomProvider is an OpenAI-compatible server added in settings.json.
type CustomProvider struct {
	// BaseURL is its address ("http://localhost:1234/v1"; a trailing /v1 is optional).
	BaseURL string `json:"baseUrl"`
	// API is the wire format; only "openai" (the default) is supported.
	API string `json:"api,omitempty"`
	// APIKeyEnv names the environment variable holding its key; "" means LARP_<NAME>_API_KEY.
	// /login <name> stores one in auth.json instead.
	APIKeyEnv string `json:"apiKeyEnv,omitempty"`
	// Keyless marks a server that takes no key (a local one).
	Keyless bool `json:"keyless,omitempty"`
	// Models are the models it serves: an ID, or an object with the ID and what is known of it.
	Models []CustomModel `json:"models"`
}

// CustomModel is one model of a custom provider. In settings.json it is a string (the ID) or an
// object.
type CustomModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	MaxTokens     int    `json:"maxTokens,omitempty"`
	Reasoning     bool   `json:"reasoning,omitempty"`
	Images        bool   `json:"images,omitempty"`
}

// UnmarshalJSON reads a model given as its ID alone, or as an object.
func (m *CustomModel) UnmarshalJSON(data []byte) error {
	var id string
	if json.Unmarshal(data, &id) == nil {
		*m = CustomModel{ID: id}
		return nil
	}
	type plain CustomModel
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*m = CustomModel(p)
	return nil
}

// TUI is the interactive UI's own settings. A nil field means the default.
type TUI struct {
	// Theme is "auto" (follow the terminal's background, the default), "light" or "dark".
	// LARP_THEME overrides it.
	Theme string `json:"theme,omitempty"`
	// ShowThinking shows the model's reasoning (default true).
	ShowThinking *bool `json:"showThinking,omitempty"`
	// ExpandOutput shows tool output expanded instead of folded (default false).
	ExpandOutput *bool `json:"expandOutput,omitempty"`
}

// TUISettings returns the TUI settings, empty when the file has none.
func (s Settings) TUISettings() TUI {
	if s.TUI == nil {
		return TUI{}
	}
	return *s.TUI
}

// Set writes value (JSON) at path (top-level key first, then nested object keys) in home's
// settings file, creating the objects on the way; a nil value removes the key. Every other field in the file,
// including ones larp does not read, is kept, and a file that cannot be parsed is not touched.
// The new settings are loaded and checked before the file is written.
func Set(home string, path []string, value json.RawMessage) error {
	if len(path) == 0 {
		return errors.New("settings: empty path")
	}
	return edit(home, func(raw map[string]json.RawMessage) error {
		if err := setIn(raw, path, value); err != nil {
			return err
		}
		var check Settings
		data, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &check); err != nil {
			return fmt.Errorf("settings: %s: %w", strings.Join(path, "."), err)
		}
		if check.DefaultThinkingLevel != "" && !contract.ValidThinkingLevel(check.DefaultThinkingLevel) {
			return fmt.Errorf("settings: unknown thinking level %q", check.DefaultThinkingLevel)
		}
		return nil
	})
}

// setIn sets path in raw, recursing into (or creating) objects.
func setIn(raw map[string]json.RawMessage, path []string, value json.RawMessage) error {
	key := path[0]
	if len(path) == 1 {
		if value == nil {
			delete(raw, key)
			return nil
		}
		if !json.Valid(value) {
			return fmt.Errorf("settings: %s: not valid JSON", key)
		}
		raw[key] = value
		return nil
	}
	inner := map[string]json.RawMessage{}
	if b, ok := raw[key]; ok && len(bytes.TrimSpace(b)) > 0 && string(bytes.TrimSpace(b)) != "null" {
		if err := json.Unmarshal(b, &inner); err != nil {
			return fmt.Errorf("settings: %s is not an object: %w", key, err)
		}
	}
	if err := setIn(inner, path[1:], value); err != nil {
		return err
	}
	b, err := json.Marshal(inner)
	if err != nil {
		return err
	}
	raw[key] = b
	return nil
}

// MaxRecentModels is how many models RecentModels keeps.
const MaxRecentModels = 8

// SaveRecentModel puts ref ("provider/id") first in home's recentModels, keeping at most
// MaxRecentModels, and returns the new list. Every other field in the file is kept.
func SaveRecentModel(home, ref string) ([]string, error) {
	var out []string
	err := edit(home, func(raw map[string]json.RawMessage) error {
		var old []string
		if r, ok := raw["recentModels"]; ok {
			_ = json.Unmarshal(r, &old) // a malformed list is replaced
		}
		out = []string{ref}
		for _, o := range old {
			if o != ref && len(out) < MaxRecentModels {
				out = append(out, o)
			}
		}
		b, err := json.Marshal(out)
		raw["recentModels"] = b
		return err
	})
	return out, err
}

// SavePermissionMode records mode as permissions.mode in home's settings file, the default for
// new sessions. The other permission settings and every other field are kept.
func SavePermissionMode(home string, mode permission.Mode) error {
	if _, err := permission.ParseMode(string(mode)); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	return edit(home, func(raw map[string]json.RawMessage) error {
		perms := map[string]json.RawMessage{}
		if p, ok := raw["permissions"]; ok && len(bytes.TrimSpace(p)) > 0 && string(bytes.TrimSpace(p)) != "null" {
			if err := json.Unmarshal(p, &perms); err != nil {
				return fmt.Errorf("settings: permissions: %w", err)
			}
		}
		b, err := json.Marshal(mode)
		if err != nil {
			return err
		}
		perms["mode"] = b
		if raw["permissions"], err = json.Marshal(perms); err != nil {
			return err
		}
		return nil
	})
}

// update sets top-level fields of the settings file and writes it atomically.
func update(home string, fields map[string]any) error {
	return edit(home, func(raw map[string]json.RawMessage) error {
		for k, v := range fields {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			raw[k] = b
		}
		return nil
	})
}

// edit reads home's settings file as raw top-level fields, lets change modify them, and writes
// the file back atomically. Fields larp does not read are kept as they are.
func edit(home string, change func(raw map[string]json.RawMessage) error) error {
	path := filepath.Join(home, FileName)
	raw := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("settings: %w", err)
	case len(bytes.TrimSpace(data)) > 0:
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("settings: %s: %w", path, err)
		}
	}
	if err := change(raw); err != nil {
		return err
	}
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	tmp, err := os.CreateTemp(home, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	return nil
}
