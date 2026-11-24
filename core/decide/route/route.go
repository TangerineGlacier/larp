// Package route holds the model tiers the decision layer routes between (PLAN D1, CORE-105):
// small, mid and frontier, each a resolved model and thinking level. The binaries resolve them
// from settings.json (models.tiers) and pass them in as values, so nothing under decide/ imports
// settings (CORE-089). The routing hooks (verify-then-escalate, the request router) build on it.
package route

import (
	"fmt"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Tier names a model tier.
type Tier string

// The tiers, from cheapest to strongest.
const (
	Small    Tier = "small"
	Mid      Tier = "mid"
	Frontier Tier = "frontier"
)

// Tiers lists every tier, from cheapest to strongest.
var Tiers = []Tier{Small, Mid, Frontier}

// ParseTier returns the tier named s; an unknown name is an error listing the tiers.
func ParseTier(s string) (Tier, error) {
	for _, t := range Tiers {
		if string(t) == s {
			return t, nil
		}
	}
	names := make([]string, len(Tiers))
	for i, t := range Tiers {
		names[i] = string(t)
	}
	return "", fmt.Errorf("unknown model tier %q (want %s)", s, strings.Join(names, ", "))
}

// Model is a tier's model.
type Model struct {
	Info contract.ModelInfo
	// Thinking is the level the tier's reference asked for (":high"); "" keeps the session's.
	Thinking contract.ThinkingLevel
}

// Ref returns the model as a reference, for TurnDecision.SwitchModel.
func (m Model) Ref() contract.ModelRef {
	return contract.ModelRef{Provider: m.Info.Provider, Model: m.Info.ID}
}

// String returns "provider/id", with ":level" when the tier sets a thinking level.
func (m Model) String() string {
	s := m.Info.Provider + "/" + m.Info.ID
	if m.Thinking != "" {
		s += ":" + string(m.Thinking)
	}
	return s
}

// Set is the tiers the settings define. A tier that is not in it falls back to the session's
// model (Pick).
type Set map[Tier]Model

// Pick returns tier t's model. A tier the settings leave out is the session's current model,
// with set false.
func (s Set) Pick(t Tier, current Model) (m Model, set bool) {
	if m, ok := s[t]; ok {
		return m, true
	}
	return current, false
}

// Missing returns the tiers not in s, from cheapest to strongest.
func (s Set) Missing() []Tier {
	var out []Tier
	for _, t := range Tiers {
		if _, ok := s[t]; !ok {
			out = append(out, t)
		}
	}
	return out
}

// Locate returns the tier the session's model cur is on: a set tier whose model it is (the
// strongest, when several tiers name it); or mid, when neither small nor mid is set and cur is not
// the frontier tier's model, since an unset tier is the session's model (D-090). Any other model
// is on no tier (ok false): the user picked it outside the tiers, and the routing hooks leave it
// alone.
func (s Set) Locate(cur Model) (t Tier, ok bool) {
	for i := len(Tiers) - 1; i >= 0; i-- {
		if m, set := s[Tiers[i]]; set && m.Same(cur) {
			return Tiers[i], true
		}
	}
	_, small := s[Small]
	_, mid := s[Mid]
	if !small && !mid {
		return Mid, true
	}
	return "", false
}

// Same reports whether m and o are the same model (provider and ID; the thinking level aside).
func (m Model) Same(o Model) bool {
	return m.Info.Provider == o.Info.Provider && m.Info.ID == o.Info.ID
}

// Rank orders the tiers: small 0, mid 1, frontier 2; -1 for an unknown tier.
func (t Tier) Rank() int {
	for i, x := range Tiers {
		if x == t {
			return i
		}
	}
	return -1
}
