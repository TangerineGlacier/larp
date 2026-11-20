package policy

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// FileName is the policy file's name, in $LARP_HOME and in the project's .larp directory.
const FileName = "hooks.json"

// Hook names a decision hook. The set is closed: an unknown hook in a policy file is an error.
type Hook string

// The decision hooks, with the ticket that builds each.
const (
	// HookPermission decides tool calls in auto mode (BeforeToolCall; CORE-101, CORE-102).
	HookPermission Hook = "permission"
	// HookEscalate verifies a finished turn and switches to a stronger model (FinishTurn; CORE-106).
	HookEscalate Hook = "escalate"
	// HookRoute picks a model tier and thinking level per request (PrepareRequest; CORE-107).
	HookRoute Hook = "route"
	// HookEvict drops old tool output that is no longer relevant (CORE-110).
	HookEvict Hook = "evict"
	// HookCompact plans compaction per message (BeforeCompact; CORE-111).
	HookCompact Hook = "compact"
	// HookTools shortlists the tools declared to the model (PrepareRequest; CORE-117).
	HookTools Hook = "tools"
	// HookSkills selects skills for a request (CORE-118).
	HookSkills Hook = "skills"
	// HookErrors classifies failed tool results (AfterToolCall; CORE-119).
	HookErrors Hook = "errors"
)

// Hooks lists every decision hook.
var Hooks = []Hook{HookPermission, HookEscalate, HookRoute, HookEvict, HookCompact, HookTools, HookSkills, HookErrors}

// Mode says what a hook does with its decisions.
type Mode string

// Modes, from least to most acting. A project file may only lower a hook's mode.
const (
	// ModeOff does not run the hook.
	ModeOff Mode = "off"
	// ModeShadow runs the hook and logs what it would do, but never acts.
	ModeShadow Mode = "shadow"
	// ModeOn runs the hook and acts on its decisions.
	ModeOn Mode = "on"
)

func (m Mode) rank() int { return slices.Index([]Mode{ModeOff, ModeShadow, ModeOn}, m) }

// Action is what a policy does with a classified case.
type Action string

// Actions, from strictest to loosest.
const (
	// ActionBlock refuses.
	ActionBlock Action = "block"
	// ActionAsk puts the question to a person.
	ActionAsk Action = "ask"
	// ActionAllow goes ahead.
	ActionAllow Action = "allow"
)

// looseness orders actions: a higher number is looser.
func (a Action) looseness() int {
	return slices.Index([]Action{ActionBlock, ActionAsk, ActionAllow}, a)
}

// Defaults of a hook that the file leaves out.
const (
	// DefaultMode is every hook's mode unless a file sets it, except the permission hook's.
	DefaultMode = ModeShadow
	// PermissionDefaultMode is the permission hook's default mode. It stays shadow: auto mode
	// acts only when the hook is turned on (CORE-102, CORE-103).
	PermissionDefaultMode = ModeShadow
	// DefaultTimeout bounds one classification unless a file sets a timeout.
	DefaultTimeout = 5 * time.Second
)

// Duration is a time.Duration that is written in JSON as a string such as "2s".
type Duration time.Duration

// MarshalJSON writes the duration as a string; zero is written as "0s".
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

// UnmarshalJSON reads a duration string such as "1500ms" or "2s".
func (d *Duration) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("a duration is a string such as \"2s\"")
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// HookPolicy is one hook's policy. In a file, an unset field keeps the lower layer's value.
type HookPolicy struct {
	// Mode is off, shadow or on.
	Mode Mode `json:"mode,omitempty"`
	// Tiers names the classifier backends (settings.json decide.backends) to try in order.
	Tiers []string `json:"tiers,omitempty"`
	// Floors[i] is tier i's confidence floor: an answer below it goes to the next tier
	// (classify.Tiered). There may be one fewer than there are tiers.
	Floors []float64 `json:"floors,omitempty"`
	// Thresholds are the hook's named trigger levels in [0, 1]. Every threshold means "act when
	// the probability or confidence is at least this", so a lower one is stricter. Each hook
	// documents its own names.
	Thresholds map[string]float64 `json:"thresholds,omitempty"`
	// Timeout bounds one classification; on a timeout the hook falls back to its no-decision
	// behaviour.
	Timeout Duration `json:"timeout,omitempty"`
	// Actions maps a case to an action, by mode and then by class: for the permission hook,
	// actions["auto"]["external"] is what auto mode does with an external-tier call.
	Actions map[string]map[string]Action `json:"actions,omitempty"`
}

// Active reports whether the hook can run: it is not off and it has a backend to ask.
func (h HookPolicy) Active() bool { return h.Mode != ModeOff && len(h.Tiers) > 0 }

// Acts reports whether the hook acts on its decisions rather than only logging them.
func (h HookPolicy) Acts() bool { return h.Mode == ModeOn }

// Policy is the policy of every hook. It is the content of a policy file, and Load returns one
// with every hook present.
type Policy struct {
	Hooks map[Hook]HookPolicy `json:"hooks"`
}

// Hook returns the policy of h; an unlisted hook is off.
func (p Policy) Hook(h Hook) HookPolicy {
	if hp, ok := p.Hooks[h]; ok {
		return hp
	}
	return HookPolicy{Mode: ModeOff}
}

// Defaults returns the built-in policy: every hook in shadow mode with the default timeout
// and no backends, so nothing runs until a file names backends.
func Defaults() Policy {
	p := Policy{Hooks: make(map[Hook]HookPolicy, len(Hooks))}
	for _, h := range Hooks {
		mode := DefaultMode
		if h == HookPermission {
			mode = PermissionDefaultMode
		}
		p.Hooks[h] = HookPolicy{Mode: mode, Timeout: Duration(DefaultTimeout)}
	}
	return p
}

func marshalIndent(p Policy) ([]byte, error) { return json.MarshalIndent(p, "", "  ") }
