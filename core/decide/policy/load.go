package policy

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// LoadOptions says where the policy comes from.
type LoadOptions struct {
	// Home is the L.A.R.P. home directory ($LARP_HOME); its hooks.json is the user's policy.
	Home string
	// Project is the project's root; its .larp/hooks.json may only tighten the user's policy.
	// Empty means no project file.
	Project string
	// Backends are the names defined in settings.json under decide.backends. Tiers may name
	// only these.
	Backends []string
}

// Loaded is a resolved policy and where it came from.
type Loaded struct {
	// Policy has every hook, with defaults filled in.
	Policy Policy
	// Files lists the policy files that were read, user's first.
	Files []string
	// Warnings lists values in the project file that were ignored for being looser than the
	// user's policy.
	Warnings []string
}

// Load reads the user's and the project's policy files, if they exist, and resolves them over
// the defaults: defaults, then the user's file, then the project's file under the
// only-stricter rule. A missing file is not an error.
func Load(opts LoadOptions) (*Loaded, error) {
	l := &Loaded{Policy: Defaults()}
	if opts.Home != "" {
		path := filepath.Join(opts.Home, FileName)
		user, ok, err := readFile(path, opts.Backends)
		if err != nil {
			return nil, err
		}
		if ok {
			l.Files = append(l.Files, path)
			applyUser(&l.Policy, user)
		}
	}
	if opts.Project != "" {
		path := filepath.Join(opts.Project, ".larp", FileName)
		project, ok, err := readFile(path, opts.Backends)
		if err != nil {
			return nil, err
		}
		if ok {
			l.Files = append(l.Files, path)
			l.Warnings = applyProject(&l.Policy, project, path)
		}
	}
	if err := checkFloorCounts(l.Policy); err != nil {
		return nil, err
	}
	return l, nil
}

func readFile(path string, backends []string) (Policy, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Policy{}, false, nil
	}
	if err != nil {
		return Policy{}, false, fmt.Errorf("policy: %w", err)
	}
	p, err := Parse(path, data, backends)
	if err != nil {
		return Policy{}, false, fmt.Errorf("policy: %w", err)
	}
	return p, true, nil
}

// applyUser lays a file over the policy: whatever it sets replaces what was there, except that
// thresholds, actions and questions are merged key by key (a question's fields one by one).
func applyUser(dst *Policy, src Policy) {
	for h, s := range src.Hooks {
		d := dst.Hooks[h]
		if s.Mode != "" {
			d.Mode = s.Mode
		}
		if s.Tiers != nil {
			d.Tiers = slices.Clone(s.Tiers)
		}
		if s.Floors != nil {
			d.Floors = slices.Clone(s.Floors)
		}
		if s.Timeout != 0 {
			d.Timeout = s.Timeout
		}
		d.Thresholds = mergeThresholds(d.Thresholds, s.Thresholds)
		d.Actions = mergeActions(d.Actions, s.Actions)
		for q, sq := range s.Questions {
			dq := d.Questions[q]
			if sq.Enabled != nil {
				on := *sq.Enabled
				dq.Enabled = &on
			}
			if sq.Floors != nil {
				dq.Floors = slices.Clone(sq.Floors)
			}
			d.Questions = withQuestion(d.Questions, q, dq)
		}
		dst.Hooks[h] = d
	}
}

// withQuestion returns a copy of qs with q set to qp, so a policy never shares its map with the
// file it came from.
func withQuestion(qs map[string]QuestionPolicy, q string, qp QuestionPolicy) map[string]QuestionPolicy {
	out := maps.Clone(qs)
	if out == nil {
		out = map[string]QuestionPolicy{}
	}
	out[q] = qp
	return out
}

func mergeThresholds(base, over map[string]float64) map[string]float64 {
	if len(over) == 0 {
		return base
	}
	out := maps.Clone(base)
	if out == nil {
		out = map[string]float64{}
	}
	maps.Copy(out, over)
	return out
}

func mergeActions(base, over map[string]map[string]Action) map[string]map[string]Action {
	if len(over) == 0 {
		return base
	}
	out := make(map[string]map[string]Action, len(base)+len(over))
	for mode, byClass := range base {
		out[mode] = maps.Clone(byClass)
	}
	for mode, byClass := range over {
		if out[mode] == nil {
			out[mode] = map[string]Action{}
		}
		maps.Copy(out[mode], byClass)
	}
	return out
}

// applyProject lays the project's file over the policy, keeping only what makes it stricter,
// and returns a warning for each value it ignored. Stricter means:
//
//   - mode: lower (off < shadow < on), because "on" is a hook acting by itself;
//   - floors: higher, element by element, so more questions go to the next tier;
//   - thresholds: lower, and only where the policy already has one (the hook's built-in
//     level is unknown here, so a project may not set a new one);
//   - timeout: shorter, which can only make a classification fail sooner;
//   - actions: at least as strict (block < ask < allow), and only where the policy already
//     has one; a block is always accepted;
//   - questions: a question may be enabled (an extra check only adds asks) but not disabled,
//     and its floors only raised, element by element, over the floors that apply to it;
//   - tiers: not changeable by a project.
func applyProject(dst *Policy, src Policy, file string) []string {
	var warns []string
	warn := func(h Hook, format string, args ...any) {
		warns = append(warns, fmt.Sprintf("%s: hooks.%s: %s; ignored", file, h, fmt.Sprintf(format, args...)))
	}
	for _, h := range sortedHooks(src.Hooks) {
		s, d := src.Hooks[h], dst.Hooks[h]
		if s.Mode != "" {
			if s.Mode.rank() <= d.Mode.rank() {
				d.Mode = s.Mode
			} else {
				warn(h, "mode %q is looser than the user's %q", s.Mode, d.Mode)
			}
		}
		if s.Tiers != nil && !slices.Equal(s.Tiers, d.Tiers) {
			warn(h, "a project cannot change the tiers")
		}
		if s.Floors != nil {
			floors := slices.Clone(d.Floors)
			for i, f := range s.Floors {
				switch {
				case i >= len(d.Tiers):
					warn(h, "floors[%d] has no tier", i)
				case i >= len(floors):
					floors = append(floors, f)
				case f >= floors[i]:
					floors[i] = f
				default:
					warn(h, "floors[%d] %v is lower than the user's %v", i, f, floors[i])
				}
			}
			d.Floors = floors
		}
		if s.Timeout != 0 {
			if s.Timeout <= d.Timeout {
				d.Timeout = s.Timeout
			} else {
				warn(h, "timeout %s is longer than the user's %s", time.Duration(s.Timeout), time.Duration(d.Timeout))
			}
		}
		for _, k := range slices.Sorted(maps.Keys(s.Thresholds)) {
			v := s.Thresholds[k]
			base, ok := d.Thresholds[k]
			switch {
			case !ok:
				warn(h, "thresholds.%s is not set in the user's policy, so the project cannot tell whether %v is stricter", k, v)
			case v <= base:
				d.Thresholds = mergeThresholds(d.Thresholds, map[string]float64{k: v})
			default:
				warn(h, "thresholds.%s %v is higher than the user's %v", k, v, base)
			}
		}
		for _, mode := range slices.Sorted(maps.Keys(s.Actions)) {
			for _, class := range slices.Sorted(maps.Keys(s.Actions[mode])) {
				a := s.Actions[mode][class]
				base, ok := d.Actions[mode][class]
				switch {
				case a == ActionBlock || (ok && a.looseness() <= base.looseness()):
					d.Actions = mergeActions(d.Actions, map[string]map[string]Action{mode: {class: a}})
				case !ok:
					warn(h, "actions.%s.%s is not set in the user's policy, so the project cannot tell whether %q is stricter", mode, class, a)
				default:
					warn(h, "actions.%s.%s %q is looser than the user's %q", mode, class, a, base)
				}
			}
		}
		for _, q := range slices.Sorted(maps.Keys(s.Questions)) {
			sq, dq := s.Questions[q], d.Questions[q]
			if sq.Enabled != nil {
				if *sq.Enabled {
					on := true
					dq.Enabled = &on
				} else {
					warn(h, "questions.%s: a project cannot disable a question", q)
				}
			}
			if sq.Floors != nil {
				floors := slices.Clone(d.FloorsFor(q))
				for i, f := range sq.Floors {
					switch {
					case i >= len(d.Tiers):
						warn(h, "questions.%s.floors[%d] has no tier", q, i)
					case i >= len(floors):
						floors = append(floors, f)
					case f >= floors[i]:
						floors[i] = f
					default:
						warn(h, "questions.%s.floors[%d] %v is lower than the user's %v", q, i, f, floors[i])
					}
				}
				dq.Floors = floors
			}
			d.Questions = withQuestion(d.Questions, q, dq)
		}
		dst.Hooks[h] = d
	}
	return warns
}

// Describe renders the resolved policy for `larp --show-policy`: the files read, the policy as
// JSON, and any warnings.
func (l *Loaded) Describe() string {
	var sb strings.Builder
	if len(l.Files) == 0 {
		sb.WriteString("# no policy files; built-in defaults\n")
	}
	for _, f := range l.Files {
		sb.WriteString("# " + f + "\n")
	}
	data, err := marshalIndent(l.Policy)
	if err != nil {
		return fmt.Sprintf("# cannot render the policy: %v\n", err)
	}
	sb.Write(data)
	sb.WriteString("\n")
	for _, w := range l.Warnings {
		sb.WriteString("# warning: " + w + "\n")
	}
	return sb.String()
}

// LoadFile resolves one policy file over the defaults, as the user's policy: replay takes the
// policy to try from a file of its own. The file must exist.
func LoadFile(path string, backends []string) (*Loaded, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	p, err := Parse(path, data, backends)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	l := &Loaded{Policy: Defaults(), Files: []string{path}}
	applyUser(&l.Policy, p)
	if err := checkFloorCounts(l.Policy); err != nil {
		return nil, err
	}
	return l, nil
}

// Shadowed returns a copy of p in which every hook that is not off is in shadow mode: it
// decides and logs and never acts. Replay uses it to try a policy on a recorded session with no
// effect.
func (p Policy) Shadowed() Policy {
	out := Policy{Hooks: make(map[Hook]HookPolicy, len(p.Hooks))}
	for h, hp := range p.Hooks {
		if hp.Mode == ModeOn {
			hp.Mode = ModeShadow
		}
		out.Hooks[h] = hp
	}
	return out
}
