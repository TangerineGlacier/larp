package settings

import (
	"errors"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/route"
)

// TestLoadModelTiers: models.tiers names only known tiers, each with a reference (CORE-105).
func TestLoadModelTiers(t *testing.T) {
	s, err := Load(writeSettings(t, `{"models":{"tiers":{"small":"groq/gpt-oss-120b","frontier":"anthropic/claude-opus-5-5:high"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	refs := s.TierRefs()
	if len(refs) != 2 || refs[route.Small] != "groq/gpt-oss-120b" || refs[route.Frontier] != "anthropic/claude-opus-5-5:high" {
		t.Errorf("TierRefs = %v", refs)
	}
	if (Settings{}).TierRefs() != nil || (Settings{Models: &Models{}}).TierRefs() != nil {
		t.Error("TierRefs without tiers is not nil")
	}
	for bad, want := range map[string]string{
		`{"models":{"tiers":{"large":"groq/gpt-oss-120b"}}}`: "unknown model tier",
		`{"models":{"tiers":{"mid":"  "}}}`:                  "models.tiers.mid is empty",
		`{"models":{"tiers":{"mid":3}}}`:                     FileName,
	} {
		if _, err := Load(writeSettings(t, bad)); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), FileName) {
			t.Errorf("%s: %v, want %q", bad, err, want)
		}
	}
}

// TestResolveTiers: each tier goes through Resolve, with its errors and warnings naming the tier;
// tiers left out are not in the set.
func TestResolveTiers(t *testing.T) {
	r := testResolver()
	set, warnings, err := r.Tiers(Settings{Models: &Models{Tiers: map[string]string{
		"mid":      "anthropic/claude-sonnet-5-5:high",
		"frontier": "anthropic/claude-opus-9", // not in the catalog: anthropic's limits, a warning
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if mid := set[route.Mid]; mid.Info.ID != "claude-sonnet-5-5" || mid.Thinking != contract.ThinkingHigh || mid.Info.ContextWindow == 0 {
		t.Errorf("mid = %+v", mid)
	}
	if f := set[route.Frontier]; f.Info.ID != "claude-opus-9" || f.Info.Provider != "anthropic" {
		t.Errorf("frontier = %+v", f)
	}
	if _, ok := set[route.Small]; ok {
		t.Error("an unset tier is in the set")
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "models.tiers.frontier: ") || !strings.Contains(warnings[0], "not in the model catalog") {
		t.Errorf("warnings %q", warnings)
	}

	// The resolver's errors, with their suggestions, name the tier.
	_, _, err = r.Tiers(Settings{Models: &Models{Tiers: map[string]string{"small": "anthropic/claude-sonet-5-5"}}})
	var nf *NotFoundError
	if err == nil || !strings.Contains(err.Error(), "models.tiers.small") || !strings.Contains(err.Error(), "did you mean anthropic/claude-sonnet-5-5") || !errors.As(err, &nf) {
		t.Errorf("typo: %v", err)
	}
	_, _, err = r.Tiers(Settings{Models: &Models{Tiers: map[string]string{"mid": "gpt-oss-120b"}}})
	var amb *AmbiguousError
	if err == nil || !strings.Contains(err.Error(), "models.tiers.mid") || !errors.As(err, &amb) {
		t.Errorf("ambiguous: %v", err)
	}

	set, warnings, err = r.Tiers(Settings{})
	if err != nil || len(set) != 0 || warnings != nil {
		t.Errorf("no tiers: %v %v %v", set, warnings, err)
	}
}

// TestPickTier: --model tier:<name> picks the tier's model; a level after the tier replaces the
// tier's own.
func TestPickTier(t *testing.T) {
	r := testResolver()
	s := Settings{Models: &Models{Tiers: map[string]string{"mid": "anthropic/claude-sonnet-5-5:high", "small": "nonsense-x"}}, DefaultThinkingLevel: contract.ThinkingLow}
	c, err := r.Pick("tier:mid", s)
	if err != nil || c.Model.ID != "claude-sonnet-5-5" || c.Thinking != contract.ThinkingHigh {
		t.Errorf("tier:mid = %+v %v", c, err)
	}
	c, err = r.Pick(" tier:mid:minimal", s)
	if err != nil || c.Model.ID != "claude-sonnet-5-5" || c.Thinking != contract.ThinkingMinimal {
		t.Errorf("tier:mid:minimal = %+v %v", c, err)
	}
	for ref, want := range map[string]string{
		"tier:frontier": "models.tiers.frontier",
		"tier:huge":     "unknown model tier",
		"tier:small":    "models.tiers",
	} {
		if _, err := r.Pick(ref, s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Pick(%q) = %v, want %q", ref, err, want)
		}
	}
}
