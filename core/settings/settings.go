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
	"os"
	"path/filepath"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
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
	// ApprovalMode is when the interactive TUI asks before a tool call runs: "ask", "risky" or
	// "off" (a larp extra; see the approval package). "" means "ask".
	ApprovalMode string `json:"approvalMode,omitempty"`
}

// Compaction is the "compaction" object of the settings file.
type Compaction struct {
	Enabled          *bool `json:"enabled,omitempty"`
	ReserveTokens    *int  `json:"reserveTokens,omitempty"`
	KeepRecentTokens *int  `json:"keepRecentTokens,omitempty"`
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
		for name, v := range map[string]*int{"reserveTokens": c.ReserveTokens, "keepRecentTokens": c.KeepRecentTokens} {
			if v != nil && *v < 0 {
				return Settings{}, fmt.Errorf("settings: %s: compaction.%s must not be negative", path, name)
			}
		}
	}
	return s, nil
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
	}
	return out
}

// SaveDefaultModel records provider/model as the default model in home's settings file, as pi's
// model selector does. Every other field in the file, including ones larp does not read, is kept.
func SaveDefaultModel(home, provider, model string) error {
	return update(home, map[string]any{"defaultProvider": provider, "defaultModel": model})
}

// SaveApprovalMode records the approval mode in home's settings file, keeping every other field.
func SaveApprovalMode(home, mode string) error {
	return update(home, map[string]any{"approvalMode": mode})
}

// update sets top-level fields of the settings file and writes it atomically.
func update(home string, fields map[string]any) error {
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
	for k, v := range fields {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		raw[k] = b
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
