package permission

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// GrantEntryType is the custom session entry type that records an "allow always" answer, so
// the grant survives resuming the session.
const GrantEntryType = "larp.permission_grant"

// Action is what a verdict does to a call.
type Action int

// Verdict actions.
const (
	// Allow lets the call run.
	Allow Action = iota
	// Ask puts the call to the user.
	Ask
	// Block refuses the call.
	Block
)

// Verdict is the answer of an AutoFunc.
type Verdict struct {
	Action Action
	// Reason is shown to the user for an Ask, and to the model for a Block.
	Reason string
	// Tier is shown with an Ask: "low", "medium" or "high" by convention.
	Tier string
}

// Call is a tool call as the permission layer sees it.
type Call struct {
	contract.ToolCallInfo
	// CWD is the working directory.
	CWD string
	// Bash is the analysis of the command, for the bash tool; nil for every other tool.
	Bash *bashparse.Analysis
}

// AutoFunc is the classifier of auto mode (CORE-102): it is asked about calls that no rule
// settles. An error counts as Ask.
type AutoFunc func(ctx context.Context, c Call) (Verdict, error)

// Options configures a Layer.
type Options struct {
	// Config is the user's permissions settings.
	Config Config
	// ProjectDeny are the deny rules of the project's settings. A project can only add rules
	// that deny: its allow rules and its mode are not read (LoadProject).
	ProjectDeny []string
	// Home is the home directory that `~` and $HOME stand for in commands; the default is the
	// current user's.
	Home string
	// Auto decides calls in auto mode; nil means auto mode asks, as ask mode does.
	Auto AutoFunc
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
}

// Layer is the permission layer: pass it as an extension (agent.Options.Extensions,
// rpc.Options.Extensions). One Layer serves every agent of a process, so the mode a user sets
// stays when sessions are switched; grants belong to each agent's session.
type Layer struct {
	mode        atomic.Value // Mode
	allow, deny []Rule
	projectDeny []Rule
	home        string
	overrideCWD bool
	auto        AutoFunc
	log         *slog.Logger
}

var _ contract.Extension = (*Layer)(nil)

// New checks the options and returns the layer.
func New(opts Options) (*Layer, error) {
	if err := opts.Config.Validate(); err != nil {
		return nil, err
	}
	l := &Layer{home: opts.Home, overrideCWD: opts.Config.AllowWritesOutsideCWD, auto: opts.Auto, log: opts.Logger}
	var err error
	if l.allow, err = parseRules(opts.Config.Allow); err != nil {
		return nil, err
	}
	if l.deny, err = parseRules(opts.Config.Deny); err != nil {
		return nil, err
	}
	if l.projectDeny, err = parseRules(opts.ProjectDeny); err != nil {
		return nil, fmt.Errorf("project settings: permissions.deny: %w", err)
	}
	if l.home == "" {
		l.home = homeDir()
	}
	if l.log == nil {
		l.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	mode, err := ParseMode(string(opts.Config.Mode))
	if err != nil {
		return nil, err
	}
	l.mode.Store(mode)
	return l, nil
}

// Name implements contract.Extension.
func (*Layer) Name() string { return "permission" }

// Mode is the current permission mode.
func (l *Layer) Mode() Mode { return l.mode.Load().(Mode) }

// SetMode changes the mode for every agent the layer serves, from the next tool call on.
func (l *Layer) SetMode(m Mode) error {
	if !m.Valid() {
		_, err := ParseMode(string(m))
		return err
	}
	l.mode.Store(m)
	return nil
}

// PermissionMode and SetPermissionMode are Mode and SetMode on strings, for the RPC server's
// set_permission_mode command.
func (l *Layer) PermissionMode() string { return string(l.Mode()) }

// SetPermissionMode implements the RPC server's permission control.
func (l *Layer) SetPermissionMode(mode string) error {
	if mode == "" {
		return fmt.Errorf("permission mode must be one of ask, auto or off")
	}
	m, err := ParseMode(mode)
	if err != nil {
		return err
	}
	return l.SetMode(m)
}

// session is the state of one agent: the grants of its session.
type session struct {
	mu     sync.Mutex
	grants []Rule
}

func (s *session) add(rules ...Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rules {
		if !slices.ContainsFunc(s.grants, func(g Rule) bool { return g.String() == r.String() }) {
			s.grants = append(s.grants, r)
		}
	}
}

func (s *session) snapshot() []Rule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.grants)
}

type grantEntry struct {
	Rule string `json:"rule"`
}

// Setup implements contract.Extension: it restores the session's grants and registers the hook.
func (l *Layer) Setup(api contract.ExtensionAPI) error {
	st := &session{}
	for _, raw := range api.CustomEntries(GrantEntryType) {
		var g grantEntry
		if err := json.Unmarshal(raw, &g); err != nil {
			l.log.Warn("ignoring a permission grant that cannot be read", "err", err)
			continue
		}
		r, err := ParseRule(g.Rule)
		if err != nil {
			l.log.Warn("ignoring a permission grant that cannot be read", "err", err)
			continue
		}
		st.add(r)
	}
	api.BeforeToolCall(func(ctx context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return l.check(ctx, api, st, call), nil
	})
	return nil
}

var readTools = []string{"read", "grep", "find", "ls"}

// check decides one call: hard deny, then allow, then the mode.
func (l *Layer) check(ctx context.Context, api contract.ExtensionAPI, st *session, info contract.ToolCallInfo) contract.BeforeDecision {
	c := Call{ToolCallInfo: info, CWD: api.CWD()}
	if info.ToolName == "bash" {
		a := bashparse.Analyze(commandOf(info.Args), bashparse.WithCWD(c.CWD), bashparse.WithHome(l.home))
		c.Bash = &a
	}

	if reason := l.denied(c); reason != "" {
		return contract.BeforeDecision{Block: true, Reason: reason}
	}
	grants := st.snapshot()
	if l.allowed(c, grants) {
		return contract.BeforeDecision{}
	}
	switch l.Mode() {
	case ModeOff:
		return contract.BeforeDecision{}
	case ModeAuto:
		if l.auto != nil {
			v, err := l.auto(ctx, c)
			switch {
			case err != nil:
				l.log.Warn("the auto-mode classifier failed; asking instead", "err", err)
			case v.Action == Allow:
				return contract.BeforeDecision{}
			case v.Action == Block:
				return contract.BeforeDecision{Block: true, Reason: v.Reason}
			default:
				return l.ask(api, st, c, grants, v.Reason, v.Tier)
			}
		}
	}
	return l.ask(api, st, c, grants, "", "")
}

func commandOf(args json.RawMessage) string {
	var p struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(args, &p)
	return p.Command
}

func pathOf(args json.RawMessage) string {
	var p struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(args, &p)
	return p.Path
}

// resolve returns the absolute path a tool argument names, and whether it is inside the
// working directory. "~" is the home directory; an empty path is the working directory.
func (l *Layer) resolve(cwd, p string) (abs string, inside bool) {
	switch {
	case p == "":
		abs = cwd
	case p == "~" || strings.HasPrefix(p, "~/"):
		abs = filepath.Join(l.home, p[1:])
	case filepath.IsAbs(p) || strings.HasPrefix(p, "/"):
		abs = filepath.Clean(p)
	default:
		abs = filepath.Join(cwd, p)
	}
	return abs, ancestorOrSelf(cwd, abs)
}

// denied returns why a call is refused in every mode, "" when it is not.
func (l *Layer) denied(c Call) string {
	for _, set := range []struct {
		rules  []Rule
		source string
	}{{l.deny, "the permissions settings"}, {l.projectDeny, "the project's settings"}} {
		for _, r := range set.rules {
			if r.Tool != c.ToolName {
				continue
			}
			if len(r.Prefix) == 0 || (c.Bash != nil && slices.ContainsFunc(c.Bash.Commands, func(cmd bashparse.Command) bool { return r.matches(words(cmd)) })) {
				return fmt.Sprintf("Blocked by the permission rule %q in %s. It applies in every permission mode. "+
					"Do not retry it unchanged: choose another approach, or tell the user what you need.", r.String(), set.source)
			}
		}
	}
	switch c.ToolName {
	case "bash":
		if why := hardDeny(c.Bash, pathScope{cwd: filepath.Clean(c.CWD), home: l.home}); why != "" {
			return "Blocked: " + why + ". L.A.R.P. refuses this in every permission mode. " +
				"Choose a narrower command, or ask the user to run it themselves."
		}
	case "write", "edit":
		if abs, inside := l.resolve(c.CWD, pathOf(c.Args)); !inside && !l.overrideCWD {
			return fmt.Sprintf("Blocked: %s is outside the working directory %s, and L.A.R.P. does not write there. "+
				"Use a path inside the working directory, or ask the user to make this change.", filepath.ToSlash(abs), filepath.ToSlash(c.CWD))
		}
	}
	return ""
}

// allowed reports whether rules settle the call as allowed: grants, allow rules, and the
// built-in reads.
func (l *Layer) allowed(c Call, grants []Rule) bool {
	rules := append(slices.Clone(l.allow), grants...)
	// A rule for the whole tool allows every call of it, even one that cannot be analysed:
	// whoever wrote it chose that. Deny rules were checked first.
	if slices.ContainsFunc(rules, func(r Rule) bool { return r.Tool == c.ToolName && len(r.Prefix) == 0 }) {
		return true
	}
	if c.ToolName == "bash" {
		return l.bashAllowed(c.Bash, rules)
	}
	if slices.Contains(readTools, c.ToolName) {
		_, inside := l.resolve(c.CWD, pathOf(c.Args))
		return inside
	}
	return false
}

// bashAllowed reports whether every simple command in the command is allowed, and nothing in
// it writes outside the working directory or cannot be analysed.
func (l *Layer) bashAllowed(a *bashparse.Analysis, rules []Rule) bool {
	_, why := l.bashVerdict(a, rules)
	return why == ""
}

// bashVerdict finds the first thing that keeps a shell command from being allowed by rules; ""
// means nothing does. It also returns the simple commands that no rule covers.
func (l *Layer) bashVerdict(a *bashparse.Analysis, rules []Rule) (uncovered []bashparse.Command, why string) {
	if a.Opaque {
		return nil, "it cannot be analysed (" + strings.Join(a.Reasons, "; ") + ")"
	}
	// Writing a file, even inside the working directory, is not reading: a command that does it
	// is allowed only by a rule that names the command.
	writesFile := false
	for _, r := range allRedirects(a) {
		if escapes(r) {
			return nil, "it writes to " + r.Target.Text + ", outside the working directory or somewhere that cannot be told"
		}
		writesFile = writesFile || (r.Writes && !harmlessDevice(r.Path.Abs))
	}
	for _, c := range a.Commands {
		if !writesFile && readOnly(c) {
			continue
		}
		if !c.Sudo && !slices.Contains(c.Wrappers, "xargs") && !c.Opaque &&
			slices.ContainsFunc(rules, func(r Rule) bool { return r.Tool == "bash" && len(r.Prefix) > 0 && r.matches(words(c)) }) {
			continue
		}
		uncovered = append(uncovered, c)
	}
	if len(uncovered) > 0 {
		return uncovered, "`" + strings.Join(words(uncovered[0]), " ") + "` is not on the allow list"
	}
	return nil, ""
}

// ask builds the question for a call that no rule settles.
func (l *Layer) ask(api contract.ExtensionAPI, st *session, c Call, grants []Rule, reason, tier string) contract.BeforeDecision {
	req := &contract.ApprovalRequest{Tier: tier}
	var grant []Rule

	if c.Bash != nil {
		cmd := commandOf(c.Args)
		uncovered, why := l.bashVerdict(c.Bash, append(slices.Clone(l.allow), grants...))
		req.Title = "Run a shell command?"
		req.Message = cmd
		if reason == "" {
			reason = why
		}
		if reason != "" {
			req.Message += "\n\n" + upperFirst(reason) + "."
		}
		if req.Tier == "" {
			req.Tier = "medium"
			if c.Bash.Opaque || slices.ContainsFunc(c.Bash.Commands, func(cmd bashparse.Command) bool { return cmd.Sudo }) {
				req.Tier = "high"
			}
		}
		grant = grantFor(c.Bash, uncovered)
	} else {
		req.Title = fmt.Sprintf("Allow the %s tool?", c.ToolName)
		req.Message = askSummary(c)
		if reason != "" {
			req.Message += "\n\n" + upperFirst(reason) + "."
		}
		if req.Tier == "" {
			req.Tier = "medium"
			if slices.Contains(readTools, c.ToolName) {
				req.Tier = "low"
			}
		}
		// "Allow always" for a read outside the working directory would allow reads everywhere.
		if !slices.Contains(readTools, c.ToolName) {
			grant = []Rule{{Tool: c.ToolName}}
		}
	}
	if len(grant) > 0 {
		req.Rule = joinRules(grant)
	}
	req.Resolved = func(resp contract.ApprovalResponse, by contract.ApprovalBy) {
		if resp.Choice != contract.AllowAlways || by != contract.ByUser {
			return
		}
		rules := grant
		if resp.Rule != "" && resp.Rule != req.Rule { // the user edited the rule
			if edited, err := parseRuleList(resp.Rule); err == nil && len(edited) > 0 {
				rules = edited
			}
		}
		st.add(rules...)
		for _, r := range rules {
			data, _ := json.Marshal(grantEntry{Rule: r.String()})
			if err := api.AppendEntry(context.Background(), GrantEntryType, data); err != nil {
				l.log.Warn("could not record a permission grant in the session", "rule", r.String(), "err", err)
			}
		}
	}
	return contract.BeforeDecision{Ask: req}
}

// grantFor is the rules an "allow always" answer would add for the uncovered commands of a
// shell command: each command exactly as written. It is nil when no grant could make the call
// allowed, so allow-always is not offered.
func grantFor(a *bashparse.Analysis, uncovered []bashparse.Command) []Rule {
	if a.Opaque || len(uncovered) == 0 {
		return nil
	}
	for _, r := range allRedirects(a) {
		if escapes(r) {
			return nil
		}
	}
	var out []Rule
	for _, c := range uncovered {
		if c.Sudo || c.Opaque || slices.Contains(c.Wrappers, "xargs") || slices.ContainsFunc(c.Args, func(a bashparse.Arg) bool { return a.Dynamic }) {
			return nil
		}
		out = append(out, Rule{Tool: "bash", Prefix: words(c)})
	}
	return out
}

func joinRules(rs []Rule) string {
	s := make([]string, len(rs))
	for i, r := range rs {
		s[i] = r.String()
	}
	return strings.Join(s, "; ")
}

func askSummary(c Call) string {
	if p := pathOf(c.Args); p != "" {
		return c.ToolName + " " + p
	}
	return c.ToolName
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
