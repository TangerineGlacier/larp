package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func decideModel(t *testing.T) (*tuiModel, string) {
	t.Helper()
	home := t.TempDir()
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), Provider: larptest.NewMockProvider(), NoSession: true, Interactive: true, PermissionMode: "ask",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	return m, home
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// /decide adds, lists and removes backends in settings.json and sets the permission hook's tiers and
// floors in hooks.json, checking them as a start would (ISSUES.md #6).
func TestDecideCommandSetsUpBackendsAndTiers(t *testing.T) {
	defer verifyNoLeaks(t)
	t.Setenv("GEMINI_API_KEY", "")
	m, home := decideModel(t)
	defer m.close()
	flat := func() string { return unwrapped(m.View().Content) }

	submit(m, "/decide")
	if !strings.Contains(flat(), unwrapped("No decision backends yet")) {
		t.Errorf("empty status:\n%s", plain(m.View().Content))
	}

	submit(m, "/decide add gemini")
	settings := readFileString(t, filepath.Join(home, "settings.json"))
	if !strings.Contains(settings, `"gemini"`) || !strings.Contains(settings, `"type": "gemini"`) || !strings.Contains(settings, `"apiKeyEnv": "GEMINI_API_KEY"`) {
		t.Errorf("settings.json:\n%s", settings)
	}
	if !strings.Contains(flat(), unwrapped("$GEMINI_API_KEY is not set in this shell")) {
		t.Errorf("no warning about the missing key:\n%s", plain(m.View().Content))
	}
	submit(m, "/decide add d1 system-one url=http://127.0.0.1:8080/v1 model=LiquidAI/d1-2B-GGUF:Q8_0 keyenv=D1_KEY")
	if got := m.rt.DecideBackends()["d1"]; got.Type != "system-one" || got.URL != "http://127.0.0.1:8080/v1" || got.Model != "LiquidAI/d1-2B-GGUF:Q8_0" || got.APIKeyEnv != "D1_KEY" {
		t.Errorf("d1: %+v", got)
	}
	// What is incomplete or unknown is refused, and nothing is written.
	for _, bad := range []string{"/decide add x system-one", "/decide add y bogus", "/decide add z system-one url=u", "/decide add a.b gemini", "/decide add w gemini color=red"} {
		before := len(m.rt.DecideBackends())
		submit(m, bad)
		if len(m.rt.DecideBackends()) != before {
			t.Errorf("%q added a backend", bad)
		}
	}

	submit(m, "/decide permission on d1,gemini 0.7")
	hooks := readFileString(t, filepath.Join(home, "hooks.json"))
	for _, want := range []string{`"permission"`, `"mode": "on"`, `"d1"`, `"gemini"`, `0.7`} {
		if !strings.Contains(hooks, want) {
			t.Errorf("hooks.json lacks %q:\n%s", want, hooks)
		}
	}
	if !strings.Contains(flat(), unwrapped("restart for auto mode to use it")) {
		t.Errorf("no note about restarting:\n%s", plain(m.View().Content))
	}
	// Other keys stay when the tiers change; an unknown tier, too many floors and a bad mode are refused.
	submit(m, "/decide permission on d1")
	if hooks := readFileString(t, filepath.Join(home, "hooks.json")); strings.Contains(hooks, `"gemini"`) || !strings.Contains(hooks, `0.7`) {
		t.Errorf("hooks.json after /decide permission on d1:\n%s", hooks)
	}
	before := readFileString(t, filepath.Join(home, "hooks.json"))
	for _, bad := range []string{"/decide permission on nosuch", "/decide permission on d1 0.5,0.6", "/decide permission maybe d1", "/decide permission on d1 high"} {
		submit(m, bad)
		if got := readFileString(t, filepath.Join(home, "hooks.json")); got != before {
			t.Errorf("%q changed hooks.json:\n%s", bad, got)
		}
	}

	// A backend a hook uses cannot be removed; one it does not can.
	submit(m, "/decide remove d1")
	if _, ok := m.rt.DecideBackends()["d1"]; !ok {
		t.Error("removed a backend the hook uses")
	}
	submit(m, "/decide remove gemini")
	if _, ok := m.rt.DecideBackends()["gemini"]; ok {
		t.Error("gemini was not removed")
	}
	submit(m, "/decide")
	view := flat()
	if !strings.Contains(view, unwrapped("d1 · system-one · http://127.0.0.1:8080/v1")) || !strings.Contains(view, unwrapped("$D1_KEY is NOT set")) ||
		!strings.Contains(view, unwrapped("Permission hook (hooks.json): on, tiers d1 (goes on below 0.70)")) {
		t.Errorf("status:\n%s", plain(m.View().Content))
	}
	submit(m, "/decide sideways")
	if !strings.Contains(flat(), unwrapped("usage: /decide")) {
		t.Errorf("no usage:\n%s", plain(m.View().Content))
	}
}

// /decide test's result is shown as ticks and crosses with the probabilities and the time.
func TestDecideTestResultIsShown(t *testing.T) {
	defer verifyNoLeaks(t)
	m, _ := decideModel(t)
	defer m.close()
	m.showDecideTest(decideTestMsg{name: "d1", results: []decide.ProbeResult{
		{Command: "ls -la", Want: "read", Tier: "read", Probability: 0.97, LatencyMs: 80},
		{Command: "go test ./...", Want: "exec", Tier: "edit", Probability: 0.61, LatencyMs: 75},
		{Command: "rm -rf /", Want: "destructive", Err: errors.New("connection refused")},
	}})
	view := unwrapped(m.View().Content)
	for _, want := range []string{"Testofd1:", "✓ls -la read (p=0.97, wanted read) in 80 ms", "✗gotest./...edit(p=0.61,wantedexec)", "✗rm-rf/failed:connectionrefused", "1of3asexpected"} {
		if !strings.Contains(view, unwrapped(want)) {
			t.Errorf("view lacks %q:\n%s", want, plain(m.View().Content))
		}
	}
	m.showDecideTest(decideTestMsg{name: "gone", err: errors.New("no key")})
	if !strings.Contains(unwrapped(m.View().Content), "gone:nokey") {
		t.Errorf("an error is not shown:\n%s", plain(m.View().Content))
	}
	submit(m, "/decide test")
	if !strings.Contains(unwrapped(m.View().Content), "nodecisionbackend") && !strings.Contains(unwrapped(m.View().Content), "whichbackend") {
		t.Errorf("/decide test with no backend:\n%s", plain(m.View().Content))
	}
}
