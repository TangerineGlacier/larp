package app

import (
	"fmt"
	"maps"
	"slices"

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
		p := st.Providers[name]
		if p.API != "" && p.API != "openai" {
			return fmt.Errorf("settings: providers.%s: api %q is not supported (only %q)", name, p.API, "openai")
		}
		if len(p.Models) == 0 && !p.Keyless {
			// A keyless (local) server is asked for its models at start (UseLocalProviders).
			return fmt.Errorf("settings: providers.%s: list its models", name)
		}
		if err := bifrostx.RegisterCustom(name, bifrostx.Custom{BaseURL: p.BaseURL, KeyEnv: p.APIKeyEnv, Keyless: p.Keyless}); err != nil {
			return fmt.Errorf("settings: providers.%s: %w", name, err)
		}
		models := make([]contract.ModelInfo, 0, len(p.Models))
		for _, m := range p.Models {
			if m.ID == "" {
				return fmt.Errorf("settings: providers.%s: a model without an id", name)
			}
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
				info.MaxOutputTokens = customMaxTokens
			}
			models = append(models, info)
		}
		catalog.SetModels(name, models)
	}
	return nil
}
