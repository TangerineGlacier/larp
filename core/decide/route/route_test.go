package route

import (
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

func TestParseTier(t *testing.T) {
	for _, name := range []string{"small", "mid", "frontier"} {
		if tier, err := ParseTier(name); err != nil || string(tier) != name {
			t.Errorf("ParseTier(%q) = %q, %v", name, tier, err)
		}
	}
	for _, bad := range []string{"", "large", "Mid"} {
		if _, err := ParseTier(bad); err == nil || !strings.Contains(err.Error(), "small, mid, frontier") {
			t.Errorf("ParseTier(%q): %v", bad, err)
		}
	}
}

func TestPickFallsBackToTheSession(t *testing.T) {
	mid := Model{Info: contract.ModelInfo{Provider: "anthropic", ID: "claude-sonnet-5-5"}, Thinking: contract.ThinkingHigh}
	cur := Model{Info: contract.ModelInfo{Provider: "openai", ID: "gpt-6.1-sol"}}
	s := Set{Mid: mid}
	if m, set := s.Pick(Mid, cur); !set || m != mid {
		t.Errorf("Pick(mid) = %v, %v", m, set)
	}
	if m, set := s.Pick(Frontier, cur); set || m != cur {
		t.Errorf("Pick(frontier) = %v, %v; want the session's model", m, set)
	}
	if got := s.Missing(); !slices.Equal(got, []Tier{Small, Frontier}) {
		t.Errorf("Missing = %v", got)
	}
	if got := (Set{}).Missing(); !slices.Equal(got, Tiers) {
		t.Errorf("Missing of none = %v", got)
	}
	if mid.String() != "anthropic/claude-sonnet-5-5:high" || cur.String() != "openai/gpt-6.1-sol" {
		t.Errorf("String: %s, %s", mid, cur)
	}
	if r := mid.Ref(); r.Provider != "anthropic" || r.Model != "claude-sonnet-5-5" {
		t.Errorf("Ref = %+v", r)
	}
}
