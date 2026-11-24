// Package autoperm_test checks that the auto-mode example configuration in this directory
// (D-084, docs/permissions.md) loads, and that it says what the docs say it does.
package autoperm_test

import (
	"slices"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/settings"
)

func TestExampleLoads(t *testing.T) {
	st, err := settings.Load(".")
	if err != nil {
		t.Fatalf("settings.json: %v", err)
	}
	backends := st.DecideBackends()
	names := make([]string, 0, len(backends))
	for n := range backends {
		names = append(names, n)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"d1", "strong"}) {
		t.Fatalf("backends = %v, want [d1 strong]", names)
	}

	loaded, err := policy.Load(policy.LoadOptions{Home: ".", Backends: names})
	if err != nil {
		t.Fatalf("hooks.json: %v", err)
	}
	if len(loaded.Files) != 1 || len(loaded.Warnings) != 0 {
		t.Fatalf("files %v, warnings %v", loaded.Files, loaded.Warnings)
	}
	hp := loaded.Policy.Hook(policy.HookPermission)
	if !hp.Acts() {
		t.Errorf("permission hook mode %q, want on", hp.Mode)
	}
	if !slices.Equal(hp.Tiers, []string{"d1", "strong"}) || !slices.Equal(hp.FloorsFor("tier"), []float64{0.7}) {
		t.Errorf("tiers %v, tier floors %v; want [d1 strong], [0.7]", hp.Tiers, hp.FloorsFor("tier"))
	}
	if hp.QuestionEnabled("intent", false) {
		t.Error("the intent question is on; D-083 leaves it off")
	}
	if time.Duration(hp.Timeout) != 15*time.Second {
		t.Errorf("timeout %v, want 15s", time.Duration(hp.Timeout))
	}

	layer, err := decide.Load(decide.LoadOptions{Home: ".", Backends: backends})
	if err != nil {
		t.Fatalf("decide.Load: %v", err)
	}
	if !layer.PermissionDecider().Acts() {
		t.Error("the permission decider does not act")
	}
}
