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
	// Mode is the permission mode in effect for this call.
	Mode Mode
	// Bash is the analysis of the command, for the bash tool; nil for every other tool.
	Bash *bashparse.Analysis
	// Path is the file a tool call names (the path argument of read, write, edit, grep, find
	// and ls; the working directory when it is left out); nil for other tools.
	Path *Path
	// Outside are the absolute paths the call names that are outside the working directory and
	// the additional directories (paths with an expansion in them are not known and not listed).
	// Auto mode counts such a call as at least "external".
	Outside []string
	// Sensitive are the paths the call names that can hold credentials (SensitivePath). Such a
	// call is asked about in ask and auto mode.
	Sensitive []string
	// UserMessages are the text of the user's latest messages, oldest first. They are the only
	// conversation a classifier is shown: not the assistant's text and not tool output, which
	// a prompt injection could control.
	UserMessages []string
	// API is the permission extension's API, for writing a decision record to the session and
	// emitting a decision event.
	API contract.ExtensionAPI
}

// Path is a path a tool call names.
type Path struct {
	// Raw is the path as the model wrote it, "" when it left the argument out.
	Raw string
	// Abs is the absolute path.
	Abs string
	// Inside is true when Abs is the working directory or below it, or in an additional
	// directory.
	Inside bool
}

// Decider is the classifier side of auto mode (CORE-102). The layer asks it about a call that no
// rule settles, in two cases: in auto mode when it Acts, and to log what it would have decided
// when it does not (shadow mode). It is never asked in ask or off mode when it Acts.
type Decider interface {
	// Acts reports whether its verdicts are acted on in auto mode. A decider that does not act
	// only observes: the layer behaves as if there were none, but still asks it, so that its
	// decision is recorded.
	Acts() bool
	// Decide classifies the call. An error counts as Ask. It records its own decision (a
	// decision record in the session, a decision event).
	Decide(ctx context.Context, c Call) (Verdict, error)
}

// AutoFunc adapts a function to a Decider that acts.
type AutoFunc func(ctx context.Context, c Call) (Verdict, error)

// Acts implements Decider.
func (AutoFunc) Acts() bool { return true }

// Decide implements Decider.
func (f AutoFunc) Decide(ctx context.Context, c Call) (Verdict, error) { return f(ctx, c) }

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
	Auto Decider
	// Secrets are more files or directories that hold credentials, treated as SensitivePath
	// treats its list: larp's own $LARP_HOME/auth.json, wherever LARP_HOME points (D-085).
	Secrets []string
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
}

// Layer is the permission layer: pass it as an extension (agent.Options.Extensions,
// rpc.Options.Extensions). One Layer serves every agent of a process, so the mode a user sets
// stays when sessions are switched; grants belong to each agent's session.
type Layer struct {
	mode        atomic.Value           // Mode
	allow       atomic.Pointer[[]Rule] // the allow rules; SetAllow replaces them
	deny        []Rule
	projectDeny []Rule
	dirs        []string // permissions.additionalDirectories, absolute
	secrets     []string // Options.Secrets, absolute
	home        string
	overrideCWD bool
	auto        Decider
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
	var allow []Rule
	if allow, err = parseRules(opts.Config.Allow); err != nil {
		return nil, err
	}
	l.allow.Store(&allow)
	if l.deny, err = parseRules(opts.Config.Deny); err != nil {
		return nil, err
	}
	if l.projectDeny, err = parseRules(opts.ProjectDeny); err != nil {
		return nil, fmt.Errorf("project settings: permissions.deny: %w", err)
	}
	if l.home == "" {
		l.home = homeDir()
	}
	for _, d := range opts.Config.AdditionalDirectories {
		if d == "~" || strings.HasPrefix(d, "~/") {
			d = filepath.Join(l.home, d[1:])
		}
		l.dirs = append(l.dirs, bashparse.CleanPath(d))
	}
	for _, p := range opts.Secrets {
		if p == "" {
			continue
		}
		// A relative path (LARP_HOME=.larp-dev, --home ./h) never matches the absolute paths of
		// calls, so it is made absolute against the process's working directory, as the OS would.
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("permission: secret path %q: %w", p, err)
		}
		l.secrets = append(l.secrets, abs)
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

// AutoReady reports whether auto mode has a classifier to decide with. Without one it asks about
// every call no rule settles, as ask mode does.
func (l *Layer) AutoReady() bool { return l.auto != nil }

// allowList is the allow rules in effect.
func (l *Layer) allowList() []Rule {
	if p := l.allow.Load(); p != nil {
		return slices.Clone(*p)
	}
	return nil
}

// Allow returns the allow rules in effect (permissions.allow), in the syntax ParseRule reads.
func (l *Layer) Allow() []string {
	rules := l.allowList()
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.String()
	}
	return out
}

// SetAllow replaces the allow rules (after settings.json changed); it applies from the next tool
// call, for every agent of the process. Rules that do not parse leave the old ones in place.
func (l *Layer) SetAllow(rules []string) error {
	parsed, err := parseRules(rules)
	if err != nil {
		return err
	}
	l.allow.Store(&parsed)
	return nil
}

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
	mu       sync.Mutex
	grants   []Rule
	messages []string           // the user's latest messages
	verdicts map[string]Verdict // classifier verdicts by call, for identical calls
}

// recentMessages is how many of the user's latest messages a classifier is shown, and how long
// each may be.
const (
	recentMessages   = 4
	messageRuneLimit = 1000
)

func (s *session) setMessages(m []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = m
}

func (s *session) recent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.messages)
}

func (s *session) verdict(key string) (Verdict, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.verdicts[key]
	return v, ok
}

func (s *session) remember(key string, v Verdict) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verdicts == nil {
		s.verdicts = map[string]Verdict{}
	}
	s.verdicts[key] = v
}

// userMessages returns the text of the last few messages the user wrote, oldest first. Messages
// that an extension injected are not the user's words and are left out.
func userMessages(msgs contract.Messages) []string {
	var out []string
	for _, m := range msgs {
		u, ok := m.(*contract.UserMessage)
		if !ok || u.Origin == contract.OriginExtension {
			continue
		}
		text := strings.TrimSpace(u.Content.Text())
		if text == "" {
			continue
		}
		if r := []rune(text); len(r) > messageRuneLimit {
			text = string(r[:messageRuneLimit]) + "…"
		}
		out = append(out, text)
	}
	if len(out) > recentMessages {
		out = out[len(out)-recentMessages:]
	}
	return out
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

// grantsOf reads the grants recorded in a session's GrantEntryType custom entries.
func (l *Layer) grantsOf(entries []json.RawMessage) []Rule {
	var out []Rule
	for _, raw := range entries {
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
		out = append(out, r)
	}
	return out
}

// Setup implements contract.Extension: it restores the session's grants and registers the hook.
func (l *Layer) Setup(api contract.ExtensionAPI) error {
	return l.setup(api, nil, nil)
}

// ForChild returns the extension for an agent that another agent's tool starts (a subagent): this
// layer, so the mode, the rules and the classifier are the same, with the parent's grants
// (parentGrants: its GrantEntryType entries) to begin with. What the child's person answers "always
// allow" to is the child's alone; it does not reach the parent. The classifier is shown parentUser,
// the parent's user messages, as what the user asked: the child's own first message is text the
// parent's model wrote.
func (l *Layer) ForChild(parentGrants []json.RawMessage, parentUser []string) contract.Extension {
	return childLayer{l: l, grants: l.grantsOf(parentGrants), user: parentUser}
}

// childLayer is the Layer as a child agent's extension.
type childLayer struct {
	l      *Layer
	grants []Rule
	user   []string
}

// Name implements contract.Extension; a child has no other permission layer, so the name is the same.
func (childLayer) Name() string { return "permission" }

// Setup implements contract.Extension: the layer's setup, seeded with the parent's grants.
func (c childLayer) Setup(api contract.ExtensionAPI) error {
	return c.l.setup(api, c.grants, c.user)
}

// UserMessages returns the text of the last few messages the user wrote, oldest first, as the
// classifier is shown them (see ForChild).
func UserMessages(msgs contract.Messages) []string { return userMessages(msgs) }

// setup builds one agent's state: seed grants, then those its own session recorded. fixedUser,
// when set, is what the classifier is told the user asked, whatever the agent's own messages say.
func (l *Layer) setup(api contract.ExtensionAPI, seed []Rule, fixedUser []string) error {
	st := &session{}
	st.add(seed...)
	st.add(l.grantsOf(api.CustomEntries(GrantEntryType))...)
	if fixedUser != nil {
		st.setMessages(fixedUser)
	}
	// The classifier is shown the user's latest messages; they are read where the conversation is.
	api.PrepareRequest(func(_ context.Context, rs *contract.RequestState) error {
		if fixedUser == nil {
			st.setMessages(userMessages(rs.Messages))
		}
		return nil
	})
	api.BeforeToolCall(func(ctx context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return l.check(ctx, api, st, call), nil
	})
	return nil
}

var readTools = []string{"read", "grep", "find", "ls"}

// Tools of the subagent and background packages that the layer treats specially. The names are
// repeated here, since neither package may be imported by this one.
const (
	// delegateTool starts child agents. It is never asked about: every call a child makes goes
	// through this layer too, so the person is asked about the changes, and not twice.
	delegateTool = "subagent"
	// bgStartTool runs a shell command in the background: judged exactly as bash is.
	bgStartTool = "bg_start"
)

// ownJobTools only read or stop the background jobs of the agent that calls them.
var ownJobTools = []string{"bg_output", "bg_list", "bg_kill"}

// toolSearchTool (core/toolsearch, CORE-116) searches the descriptions of tools the agent already
// has and declares the matches; it reads no file and reaches no server. The tools it finds are
// judged by this layer when they are called, so asking about the search protects nothing, and in
// print mode, where no one can be asked, it would leave every deferred MCP tool out of reach.
const toolSearchTool = "tool_search"

// isShell reports whether a tool runs a shell command, which is analysed and judged as bash.
func isShell(tool string) bool { return tool == "bash" || tool == bgStartTool }

// ruleCovers reports whether a rule written for ruleTool applies to calls of tool: a rule for
// bash covers every tool that runs shell commands.
func ruleCovers(ruleTool, tool string) bool {
	return ruleTool == tool || (ruleTool == "bash" && isShell(tool))
}

// check decides one call: hard deny, then allow, then the mode.
func (l *Layer) check(ctx context.Context, api contract.ExtensionAPI, st *session, info contract.ToolCallInfo) contract.BeforeDecision {
	grants := st.snapshot()
	c := Call{ToolCallInfo: info, CWD: api.CWD(), Mode: l.Mode(), API: api}
	scope := l.scope(c.CWD, grants)
	c = l.prepare(c, scope)

	if reason := l.denied(c); reason != "" {
		return contract.BeforeDecision{Block: true, Reason: reason}
	}
	if l.allowed(c, grants) {
		return contract.BeforeDecision{}
	}
	// Credentials are asked about whatever the classifier would say (D-085).
	if len(c.Sensitive) > 0 && c.Mode != ModeOff {
		return l.ask(api, st, c, grants, scope, "it touches "+strings.Join(c.Sensitive, ", ")+", which can hold credentials", "high")
	}

	// No rule settles the call: the classifier, if there is one, and then the mode.
	if v, ok := l.classify(ctx, st, c); ok {
		switch v.Action {
		case Allow:
			return contract.BeforeDecision{}
		case Block:
			return contract.BeforeDecision{Block: true, Reason: v.Reason}
		default:
			return l.ask(api, st, c, grants, scope, v.Reason, v.Tier)
		}
	}
	if c.Mode == ModeOff {
		return contract.BeforeDecision{}
	}
	return l.ask(api, st, c, grants, scope, "", "")
}

// classify asks the Decider about a call, and says whether its verdict is to be acted on. In
// auto mode a Decider that acts decides. A Decider that does not (shadow mode) is still asked, so
// that its decision is logged, and its verdict is dropped. An identical call is not classified
// twice in a session. An error resolves as an Ask.
func (l *Layer) classify(ctx context.Context, st *session, c Call) (Verdict, bool) {
	d := l.auto
	acts := d != nil && d.Acts() && c.Mode == ModeAuto
	if d == nil || (d.Acts() && !acts) {
		return Verdict{}, false // no classifier, or it only acts in auto mode
	}
	// The intent answer depends on what the user asked, so the key has their latest messages too:
	// the same command after a new request is classified again.
	c.UserMessages = st.recent()
	key := strings.Join(append([]string{c.ToolName, string(c.Args), c.CWD}, c.UserMessages...), "\x00")
	if v, ok := st.verdict(key); ok {
		return v, acts
	}
	v, err := d.Decide(ctx, c)
	if err != nil {
		l.log.Warn("the auto-mode classifier failed; asking instead", "err", err)
		v = Verdict{Action: Ask, Reason: "the classifier could not be reached"}
	} else {
		st.remember(key, v)
	}
	return v, acts
}

// pathArg resolves the path argument of a file tool.
func (l *Layer) pathArg(c Call) (Path, bool) {
	if !slices.Contains(readTools, c.ToolName) && c.ToolName != "write" && c.ToolName != "edit" {
		return Path{}, false
	}
	raw := pathOf(c.Args)
	abs, inside := l.resolve(c.CWD, raw)
	return Path{Raw: raw, Abs: abs, Inside: inside}, true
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
		abs = bashparse.CleanPath(p)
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
			if !ruleCovers(r.Tool, c.ToolName) {
				continue
			}
			if len(r.Prefix) == 0 || (c.Bash != nil && slices.ContainsFunc(c.Bash.Commands, func(cmd bashparse.Command) bool { return r.matches(words(cmd)) })) {
				return fmt.Sprintf("Blocked by the permission rule %q in %s. It applies in every permission mode. "+
					"Do not retry it unchanged: choose another approach, or tell the user what you need.", r.String(), set.source)
			}
		}
	}
	switch c.ToolName {
	case "bash", bgStartTool:
		if why := hardDeny(c.Bash, pathScope{cwd: filepath.Clean(c.CWD), home: l.home}); why != "" {
			return "Blocked: " + why + ". L.A.R.P. refuses this in every permission mode. " +
				"Choose a narrower command, or ask the user to run it themselves."
		}
	case "write", "edit":
		if c.Path != nil && !c.Path.Inside && !l.overrideCWD {
			return fmt.Sprintf("Blocked: %s is outside the working directory %s, and L.A.R.P. does not write there. "+
				"Use a path inside the working directory, or ask the user to make this change.", filepath.ToSlash(c.Path.Abs), filepath.ToSlash(c.CWD))
		}
	}
	return ""
}

// allowed reports whether rules settle the call as allowed: grants, allow rules, and the
// built-in reads.
func (l *Layer) allowed(c Call, grants []Rule) bool {
	rules := append(l.allowList(), grants...)
	// A rule for the whole tool allows every call of it, even one that cannot be analysed:
	// whoever wrote it chose that. Deny rules were checked first.
	if slices.ContainsFunc(rules, func(r Rule) bool { return ruleCovers(r.Tool, c.ToolName) && len(r.Prefix) == 0 && r.Under == "" }) {
		return true
	}
	// A write or edit rule limited to a directory allows the tool's calls on files in it, unless
	// the file can hold credentials (TUI-013).
	if slices.Contains(scopedTools, c.ToolName) && c.Path != nil && len(c.Sensitive) == 0 &&
		slices.ContainsFunc(rules, func(r Rule) bool { return r.Tool == c.ToolName && r.Under != "" && ancestorOrSelf(r.Under, c.Path.Abs) }) {
		return true
	}
	if c.ToolName == delegateTool || c.ToolName == toolSearchTool || slices.Contains(ownJobTools, c.ToolName) {
		return true
	}
	if isShell(c.ToolName) {
		return l.bashAllowed(c.Bash, rules)
	}
	if slices.Contains(readTools, c.ToolName) {
		return c.Path != nil && c.Path.Inside && len(c.Sensitive) == 0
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
		if !writesFile && readOnly(c) && !l.touchesSensitive(c) {
			continue
		}
		if !c.Sudo && !slices.Contains(c.Wrappers, "xargs") && !c.Opaque &&
			slices.ContainsFunc(rules, func(r Rule) bool { return r.Tool == "bash" && len(r.Prefix) > 0 && r.matches(words(c)) }) {
			continue
		}
		uncovered = append(uncovered, c)
	}
	if len(uncovered) > 0 {
		if c := uncovered[0]; slices.Contains(c.Wrappers, "xargs") {
			// The wrapped program may well be read-only (wc); what cannot be checked is the arguments
			// xargs takes from the previous command, so name xargs, not the program (D-113).
			return uncovered, "`xargs " + strings.Join(words(c), " ") + "` is not on the allow list: xargs takes its arguments " +
				"from the previous command, which cannot be checked, so no rule allows it (`find ... -exec " +
				strings.Join(words(c), " ") + " {} +` can be)"
		}
		return uncovered, "`" + strings.Join(words(uncovered[0]), " ") + "` is not on the allow list"
	}
	return nil, ""
}

// ask builds the question for a call that no rule settles.
func (l *Layer) ask(api contract.ExtensionAPI, st *session, c Call, grants []Rule, scope []string, reason, tier string) contract.BeforeDecision {
	req := &contract.ApprovalRequest{Tier: tier}
	var grant []Rule
	// A call asked about only because it reads outside the working directory is offered its
	// directory, for the rest of the session (D-085).
	dirs := l.grantDirs(c, scope, grants)

	if c.Bash != nil {
		cmd := commandOf(c.Args)
		uncovered, why := l.bashVerdict(c.Bash, append(l.allowList(), grants...))
		req.Title = "Run a shell command?"
		if c.ToolName == bgStartTool {
			req.Title = "Run a shell command in the background?"
		}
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
		if dirs != nil {
			grant = dirs
		}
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
		// "Allow always" for a read outside the working directory would allow reads everywhere
		// if it named the tool, so it names the directory, when one can be granted.
		switch {
		case dirs != nil:
			grant = dirs
		case !slices.Contains(readTools, c.ToolName):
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
