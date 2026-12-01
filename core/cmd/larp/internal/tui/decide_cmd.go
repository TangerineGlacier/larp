package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/policy"
)

// /decide sets up the decision layer without editing JSON by hand (ISSUES.md #6): the classifier
// backends in settings.json (decide.backends) and the permission hook's tiers and floors in hooks.json.

const decideUsage = `usage: /decide                                  show the backends and the permission hook
       /decide add <name> <type> [url=…] [model=…] [keyenv=…] [provider=…]
                                                    add a backend (types: gemini, system-one, llama-server, chat)
       /decide add gemini                           the Gemini Decisions API, key in $GEMINI_API_KEY
       /decide test [name]                          ask a backend about a read, a build and an rm -rf
       /decide remove <name>
       /decide permission <on|shadow|off> [tier,tier…] [floor,floor…]
                                                    which backends auto mode asks, in order, and when to go on`

func (m *tuiModel) cmdDecide(args string) tea.Cmd {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		m.decideStatus()
		return nil
	}
	switch fields[0] {
	case "add":
		m.decideAdd(fields[1:])
	case "remove", "rm":
		if len(fields) != 2 {
			m.fail("usage: /decide remove <name>")
			return nil
		}
		if err := m.rt.RemoveDecideBackend(fields[1]); err != nil {
			m.fail(err.Error())
			return nil
		}
		m.appendInfo("Removed the decision backend " + fields[1] + ".")
		m.refresh()
	case "test":
		return m.decideTest(fields[1:])
	case "permission", "permissions":
		m.decidePermission(fields[1:])
	default:
		m.fail(decideUsage)
	}
	return nil
}

// decideStatus lists the backends (with whether their key is set) and what the permission hook uses.
func (m *tuiModel) decideStatus() {
	var sb strings.Builder
	backends := m.rt.DecideBackends()
	if len(backends) == 0 {
		sb.WriteString("No decision backends yet. /decide add gemini, or /decide add d1 system-one url=http://127.0.0.1:8080/v1 model=LiquidAI/d1-2B-GGUF:Q8_0\n")
	} else {
		sb.WriteString("Decision backends (settings.json):\n")
		for _, name := range sortedKeysOf(backends) {
			sb.WriteString("  " + backendLine(name, backends[name]) + "\n")
		}
	}
	hp, ok, err := m.rt.UserHookPolicy(policy.HookPermission)
	switch {
	case err != nil:
		sb.WriteString("hooks.json: " + err.Error() + "\n")
	case !ok || hp.Mode == "" || hp.Mode == policy.ModeOff:
		sb.WriteString("Permission hook: off. /decide permission on <backend> turns auto mode's classifier on.\n")
	default:
		sb.WriteString(fmt.Sprintf("Permission hook (hooks.json): %s, tiers %s", hp.Mode, tiersLine(hp.Tiers, hp.Floors)))
		sb.WriteString("\n")
	}
	if st := m.rt.ClassifierStatus(); st.Active {
		sb.WriteString("In this session auto mode uses " + strings.Join(st.Tiers, "→"))
		for _, p := range st.Problems {
			sb.WriteString("; cannot open: " + p)
		}
		sb.WriteString(".")
	} else {
		sb.WriteString("In this session auto mode has no classifier; changes to hooks.json apply from the next start.")
	}
	m.appendInfo(sb.String())
	m.refresh()
}

func sortedKeysOf(m map[string]classify.BackendConfig) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// backendLine is one backend as /decide lists it: name, type, where it is, and whether its key is set.
func backendLine(name string, c classify.BackendConfig) string {
	parts := []string{name, c.Type}
	if c.URL != "" {
		parts = append(parts, c.URL)
	}
	if c.Model != "" {
		parts = append(parts, c.Model)
	}
	switch {
	case c.APIKey != "":
		parts = append(parts, "key in settings.json")
	case c.APIKeyEnv != "":
		if os.Getenv(c.APIKeyEnv) == "" {
			parts = append(parts, "$"+c.APIKeyEnv+" is NOT set")
		} else {
			parts = append(parts, "key from $"+c.APIKeyEnv)
		}
	}
	return strings.Join(parts, " · ")
}

// tiersLine is "d1 (floor 0.70) → gemini".
func tiersLine(tiers []string, floors []float64) string {
	var out []string
	for i, t := range tiers {
		s := t
		if i < len(floors) {
			s += fmt.Sprintf(" (goes on below %.2f)", floors[i])
		}
		out = append(out, s)
	}
	return strings.Join(out, " → ")
}

// decideAdd is "/decide add <name> <type> [key=value…]", or "/decide add gemini" for the Gemini defaults.
func (m *tuiModel) decideAdd(args []string) {
	if len(args) == 0 {
		m.fail(decideUsage)
		return
	}
	name, typ := args[0], ""
	rest := args[1:]
	if len(rest) > 0 && !strings.Contains(rest[0], "=") {
		typ, rest = rest[0], rest[1:]
	} else {
		typ = name // "/decide add gemini": the name is the type
	}
	cfg := classify.BackendConfig{Type: typ}
	for _, kv := range rest {
		key, val, ok := strings.Cut(kv, "=")
		if !ok || val == "" {
			m.fail(fmt.Sprintf("%q is not key=value (keys: url, model, keyenv, provider)", kv))
			return
		}
		switch strings.ToLower(key) {
		case "url":
			cfg.URL = val
		case "model":
			cfg.Model = val
		case "keyenv", "key_env", "apikeyenv":
			cfg.APIKeyEnv = val
		case "provider":
			cfg.Provider = val
		default:
			m.fail(fmt.Sprintf("unknown option %q (keys: url, model, keyenv, provider)", key))
			return
		}
	}
	if cfg.Type == classify.TypeGemini && cfg.APIKeyEnv == "" {
		cfg.APIKeyEnv = "GEMINI_API_KEY"
	}
	if err := m.rt.SaveDecideBackend(name, cfg); err != nil {
		m.fail(err.Error())
		return
	}
	note := ""
	if cfg.APIKeyEnv != "" && os.Getenv(cfg.APIKeyEnv) == "" {
		note = " $" + cfg.APIKeyEnv + " is not set in this shell: export it before starting larp."
	}
	m.appendInfo("Added the decision backend " + backendLine(name, cfg) + "." + note +
		" /decide test " + name + " tries it; /decide permission on " + name + " makes auto mode use it.")
	m.refresh()
}

// decideTestMsg carries the result of /decide test back to the transcript.
type decideTestMsg struct {
	name    string
	results []decide.ProbeResult
	err     error
}

// decideTest asks a backend (the only one, when no name is given) about three calls, off the UI thread.
func (m *tuiModel) decideTest(args []string) tea.Cmd {
	backends := m.rt.DecideBackends()
	name := ""
	switch {
	case len(args) > 1:
		m.fail("usage: /decide test [name]")
		return nil
	case len(args) == 1:
		name = args[0]
	case len(backends) == 1:
		name = sortedKeysOf(backends)[0]
	default:
		m.fail("which backend? /decide test <name> (" + strings.Join(sortedKeysOf(backends), ", ") + ")")
		return nil
	}
	if _, ok := backends[name]; !ok {
		m.fail("no decision backend " + name + " (see /decide)")
		return nil
	}
	m.status = "testing " + name + "…"
	rt, ctx := m.rt, m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		res, err := rt.TestDecideBackend(ctx, name)
		return decideTestMsg{name: name, results: res, err: err}
	}
}

// showDecideTest writes a test's outcome in the transcript.
func (m *tuiModel) showDecideTest(msg decideTestMsg) {
	if msg.err != nil {
		m.appendError("decide", msg.name+": "+msg.err.Error())
		m.status = msg.name + " cannot be opened"
		m.refresh()
		return
	}
	var sb strings.Builder
	right := 0
	sb.WriteString("Test of " + msg.name + ":")
	for _, r := range msg.results {
		if r.Err != nil {
			sb.WriteString(fmt.Sprintf("\n  ✗ %-16s failed: %s", r.Command, oneLine(r.Err.Error())))
			continue
		}
		mark := "✓"
		if r.Right() {
			right++
		} else {
			mark = "✗"
		}
		sb.WriteString(fmt.Sprintf("\n  %s %-16s %s (p=%.2f, wanted %s) in %d ms", mark, r.Command, r.Tier, r.Probability, r.Want, r.LatencyMs))
	}
	sb.WriteString(fmt.Sprintf("\n%d of %d as expected.", right, len(msg.results)))
	m.appendInfo(sb.String())
	m.status = fmt.Sprintf("%s: %d of %d as expected", msg.name, right, len(msg.results))
	m.refresh()
}

// decidePermission is "/decide permission <on|shadow|off> [tiers] [floors]".
func (m *tuiModel) decidePermission(args []string) {
	if len(args) == 0 || len(args) > 3 {
		m.fail(decideUsage)
		return
	}
	mode := policy.Mode(args[0])
	if mode != policy.ModeOn && mode != policy.ModeShadow && mode != policy.ModeOff {
		m.fail(fmt.Sprintf("the mode is on, shadow or off, not %q", args[0]))
		return
	}
	var tiers []string
	var floors []float64
	if len(args) >= 2 {
		for _, t := range strings.Split(args[1], ",") {
			if t = strings.TrimSpace(t); t != "" {
				tiers = append(tiers, t)
			}
		}
	}
	if len(args) == 3 {
		for _, f := range strings.Split(args[2], ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
			if err != nil {
				m.fail(fmt.Sprintf("a floor is a number from 0 to 1, not %q", f))
				return
			}
			floors = append(floors, v)
		}
	}
	if mode != policy.ModeOff && len(tiers) == 0 {
		if hp, ok, _ := m.rt.UserHookPolicy(policy.HookPermission); !ok || len(hp.Tiers) == 0 {
			m.fail("name the backends to ask, in order: /decide permission " + string(mode) + " d1,gemini 0.7")
			return
		}
	}
	if err := m.rt.SetHookTiers(policy.HookPermission, mode, tiers, floors); err != nil {
		m.fail(err.Error())
		return
	}
	hp, _, _ := m.rt.UserHookPolicy(policy.HookPermission)
	m.appendInfo(fmt.Sprintf("Permission hook: %s, tiers %s. Saved to hooks.json; larp reads it at start, so restart for auto mode to use it.",
		hp.Mode, tiersLine(hp.Tiers, hp.Floors)))
	m.refresh()
}
