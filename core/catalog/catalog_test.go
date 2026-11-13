package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

func TestEmbeddedCatalog(t *testing.T) {
	src := Source()
	if src.Package != "@earendil-works/pi-ai" || src.Version == "" || !strings.HasPrefix(src.Integrity, "sha512-") {
		t.Errorf("source %+v", src)
	}
	ps := Providers()
	if len(ps) < 10 || !slices.IsSorted(ps) {
		t.Errorf("providers %v", ps)
	}
	// Every provider bifrostx registers has models (names checked here, not imported, to keep layering).
	for _, p := range []string{"anthropic", "openai", "google", "openrouter", "groq", "mistral", "xai", "deepseek", "cerebras"} {
		if len(Models(p)) == 0 {
			t.Errorf("no models for %s", p)
		}
	}
	for _, p := range ps {
		for _, m := range Models(p) {
			if m.Provider != p || m.ID == "" || m.API == "" || m.ContextWindow <= 0 {
				t.Errorf("%s/%s: incomplete %+v", p, m.ID, m)
			}
		}
	}
}

func TestLookupAndPricing(t *testing.T) {
	m, ok := Lookup("anthropic", "claude-sonnet-5-5")
	if !ok {
		t.Fatal("claude-sonnet-5-5 is not in the catalog")
	}
	if m.API != "anthropic-messages" || !m.SupportsThinking || !m.SupportsImages || m.ContextWindow < 200000 || m.MaxOutputTokens <= 0 || m.Pricing == nil || m.Pricing.InputPerMTok <= 0 {
		t.Errorf("%+v", m)
	}
	// Pricing is what the engine uses for cost when the provider reports none.
	c := m.Pricing.Cost(contract.Usage{InputTokens: 1_000_000, OutputTokens: 1_000_000})
	if c.Total != m.Pricing.InputPerMTok+m.Pricing.OutputPerMTok {
		t.Errorf("cost %+v", c)
	}
	// Lookups return copies.
	m.Pricing.InputPerMTok = -1
	if again, _ := Lookup("anthropic", "claude-sonnet-5-5"); again.Pricing.InputPerMTok < 0 {
		t.Error("a lookup changed the catalog")
	}
	ms := Models("anthropic")
	ms[0].Pricing.InputPerMTok = -1
	if Models("anthropic")[0].Pricing.InputPerMTok < 0 {
		t.Error("Models changed the catalog")
	}
	if _, ok := Lookup("anthropic", "nope"); ok {
		t.Error("unknown model found")
	}
}

func TestFind(t *testing.T) {
	if m, ok := Find("anthropic/claude-sonnet-5-5"); !ok || m.ID != "claude-sonnet-5-5" {
		t.Errorf("%+v %v", m, ok)
	}
	var withSlash string
	for _, m := range Models("openrouter") {
		if strings.Contains(m.ID, "/") {
			withSlash = m.ID
			break
		}
	}
	if m, ok := Find("openrouter/" + withSlash); withSlash == "" || !ok || m.ID != withSlash {
		t.Errorf("OpenRouter id with a slash %q: %+v %v", withSlash, m, ok)
	}
	if _, ok := Find("no-slash"); ok {
		t.Error("a ref without a provider was found")
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := parse([]byte(`{`)); err == nil {
		t.Error("bad JSON accepted")
	}
	if _, err := parse([]byte(`{"models":[{"id":"x"}]}`)); err == nil {
		t.Error("a model without a provider was accepted")
	}
}
