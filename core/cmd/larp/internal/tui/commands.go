package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/permission"
)

// command is one slash command.
type command struct {
	name, args, help string
	run              func(m *tuiModel, args string) tea.Cmd
	group            string // its section in /help and the completion menu; "" for an alias
}

// commands are the TUI's slash commands, in the order /help lists them. "/skill:<name>" is not one:
// it is expanded by the runtime and sent to the model.
var commands []command

func init() {
	commands = []command{
		{"help", "", "list the commands", (*tuiModel).cmdHelp, "Other"},
		{"model", "[provider/id[:level]]", "pick a model, or switch to one directly", (*tuiModel).cmdModel, "Model"},
		{"login", "[provider]", "store an API key for a provider in $LARP_HOME/auth.json", (*tuiModel).cmdLogin, "Model"},
		{"providers", "", "add, edit or remove OpenAI-compatible providers (a proxy, vLLM, LM Studio)", (*tuiModel).cmdProviders, "Model"},
		{"logout", "<provider>", "remove a provider's stored API key", (*tuiModel).cmdLogout, "Model"},
		{"permissions", "[ask|auto|off|save|dir <path>]", "which tool calls ask first (⇧tab cycles; save makes it the default; dir lets reads and shell reads in a directory run without asking)", (*tuiModel).cmdPermissions, "Permissions"},
		{"decide", "[add|test|remove|permission]", "set up the classifier backends (d1, Gemini) and which ones auto mode asks", (*tuiModel).cmdDecide, "Permissions"},
		{"approvals", "", "list the always-allow rules; remove a saved one", (*tuiModel).cmdApprovals, "Permissions"},
		{"thinking", "[level]", "set the thinking level: off, minimal, low, medium, high (ctrl+t cycles)", (*tuiModel).cmdThinking, "Model"},
		{"resume", "[name|id]", "pick a session of this directory to continue", (*tuiModel).cmdResume, "Session"},
		{"new", "", "start a new session: a clean screen and an empty context (the old one stays in /resume)", (*tuiModel).cmdNew, "Session"},
		{"clear", "", "same as /new: clear the screen and the context (ctrl+l just redraws the screen)", (*tuiModel).cmdNew, "Session"},
		{"fork", "", "branch a new session from an earlier message", (*tuiModel).cmdFork, "Session"},
		{"name", "<text>", "name this session", (*tuiModel).cmdName, "Session"},
		{"larp", "[notes]", "write or improve the project's AGENTS.md (larp's /init)", (*tuiModel).cmdLarp, "Session"},
		{"compact", "[focus]", "compact the context now; the text says what to keep", (*tuiModel).cmdCompact, "Session"},
		{"children", "", "list this session's subagents; open one's transcript", (*tuiModel).cmdChildren, "Agents"},
		{"jobs", "", "list background jobs; show one's output or kill it", (*tuiModel).cmdJobs, "Agents"},
		{"export", "[path|clipboard]", "save the conversation as Markdown (default: this directory)", (*tuiModel).cmdExport, "Transcript"},
		{"mouse", "[on|off]", "on (default): the wheel scrolls, and dragging selects and copies; off: your terminal's own selection, no wheel", (*tuiModel).cmdMouse, "Transcript"},
		{"copy", "[n]", "copy code block n (default: the last one)", (*tuiModel).cmdCopy, "Transcript"},
		{"expand", "", "show every tool output, diff and thinking block whole (ctrl+o: the latest)", (*tuiModel).cmdExpand, "Transcript"},
		{"collapse", "", "fold them back to one line each", (*tuiModel).cmdCollapse, "Transcript"},
		{"editor", "", "write the prompt in $VISUAL / $EDITOR (ctrl+g)", (*tuiModel).cmdEditor, "Other"},
		{"settings", "", "change settings: model, permissions, context, display", (*tuiModel).cmdSettings, "Other"},
		{"quit", "", "leave larp (also /exit, :q, ctrl+c twice)", func(m *tuiModel, _ string) tea.Cmd { return m.quit() }, "Other"},
		{"exit", "", "", func(m *tuiModel, _ string) tea.Cmd { return m.quit() }, ""},
	}
}

// commandLike matches text that is meant as a command ("/name" or "/name args"), not a path such as
// "/usr/bin/env" or a skill invocation.
var commandLike = regexp.MustCompile(`^/([a-z][a-z-]*)(\s|$)`)

// quitWord reports whether text is vim's quit, for the hands that type it anyway.
func quitWord(text string) bool {
	switch text {
	case ":q", ":q!", ":wq", ":qa":
		return true
	}
	return false
}

// isCommand reports whether text runs as a command rather than going to the model.
func isCommand(text string) bool { return commandLike.MatchString(text) || quitWord(text) }

// keepsScroll reports whether text is a command that changes the transcript in place (/expand,
// /collapse), so the reader keeps their place instead of jumping to the bottom.
func keepsScroll(text string) bool {
	sub := commandLike.FindStringSubmatch(text)
	return sub != nil && (sub[1] == "expand" || sub[1] == "collapse")
}

// runCommand runs text as a slash command. ok is false for text that is a message for the model.
func (m *tuiModel) runCommand(text string) (cmd tea.Cmd, ok bool) {
	if quitWord(text) {
		return m.quit(), true
	}
	sub := commandLike.FindStringSubmatch(text)
	if sub == nil {
		return nil, false
	}
	args := strings.TrimSpace(strings.TrimPrefix(text, "/"+sub[1]))
	for _, c := range commands {
		if c.name == sub[1] {
			cmd = c.run(m, args)
			m.refresh()
			return cmd, true
		}
	}
	m.fail(fmt.Sprintf("unknown command /%s: see /help", sub[1]))
	return nil, true
}

func (m *tuiModel) cmdHelp(string) tea.Cmd {
	m.appendInfo(helpText())
	m.showFromStart(m.blocks[len(m.blocks)-1])
	return nil
}

func (m *tuiModel) cmdModel(args string) tea.Cmd {
	if m.running {
		m.fail("the model can change once the agent is idle (esc aborts)")
		return nil
	}
	if args == "" {
		m.openModelPicker("")
		return nil
	}
	m.switchModel(args)
	return nil
}

// switchModel switches to ref, asking for an API key first when its provider has none.
func (m *tuiModel) switchModel(ref string) {
	info, warning, err := m.rt.SwitchModel(ref)
	var need *app.NeedKeyError
	switch {
	case errors.As(err, &need):
		m.openKeyEntry(need.Provider, ref)
		return
	case errors.Is(err, agent.ErrBusy):
		m.fail("the model can change once the agent is idle (esc aborts)")
		return
	case err != nil:
		m.appendError("model", err.Error())
		return
	}
	msg := fmt.Sprintf("Model: %s/%s (thinking %s), saved as the default.", info.Provider, info.ID, m.agent.Thinking())
	if warning != "" {
		msg += "\n" + warning
	}
	m.appendInfo(msg)
	m.status = "model " + info.Provider + "/" + info.ID
}

func (m *tuiModel) cmdLogin(args string) tea.Cmd {
	if args == "" {
		m.openProviderPicker()
		return nil
	}
	m.openKeyEntry(args, "")
	return nil
}

func (m *tuiModel) cmdLogout(args string) tea.Cmd {
	if args == "" {
		m.fail("usage: /logout <provider>")
		return nil
	}
	removed, err := m.rt.RemoveAPIKey(args)
	switch {
	case err != nil:
		m.appendError("logout", err.Error())
	case removed:
		m.appendInfo(fmt.Sprintf("Removed the stored API key for %s.", args))
	default:
		m.fail("no stored API key for " + args)
	}
	return nil
}

func (m *tuiModel) cmdPermissions(args string) tea.Cmd {
	switch args {
	case "":
		m.cyclePermissionMode()
		return nil
	case "save":
		if err := m.rt.SavePermissionMode(); err != nil {
			m.appendError("permissions", err.Error())
			return nil
		}
		m.appendInfo(fmt.Sprintf("Permission mode %q is now the default for new sessions.", m.rt.PermissionMode()))
		return nil
	}
	if rest, ok := strings.CutPrefix(args, "dir"); ok && (rest == "" || rest[0] == ' ') {
		m.cmdPermissionsDir(strings.TrimSpace(rest))
		return nil
	}
	mode, err := permission.ParseMode(args)
	if err == nil {
		err = m.rt.SetPermissionMode(mode)
	}
	if err != nil {
		m.fail(err.Error())
		return nil
	}
	m.status = permissionStatus(mode, m.rt.AutoModeReady())
	m.noteClassifierProblems()
	return nil
}

// cmdPermissionsDir is "/permissions dir <path>": it saves the rule dir(<path>) to settings.json, so
// that reads of files in the directory, and shell commands that only read them, run without
// asking in every session, as if the directory were in permissions.additionalDirectories.
// Credentials in it are still asked about. /approvals lists the rule and removes it.
func (m *tuiModel) cmdPermissionsDir(arg string) {
	if arg == "" {
		m.fail("usage: /permissions dir <path>  (a directory whose files may be read without asking)")
		return
	}
	dir, err := resolveDir(arg, m.cwd())
	if err != nil {
		m.fail(err.Error())
		return
	}
	rule := permission.DirRule + "(" + dir + ")"
	if err := m.rt.AddAllowRule(rule); err != nil {
		m.fail("could not save the rule " + rule + ": " + err.Error())
		return
	}
	m.appendInfo("Reads in " + shortHome(dir) + " now run without asking, in every session (credentials still ask). " +
		"Saved as " + rule + "; /approvals lists and removes it.")
	m.refresh()
}

// resolveDir turns a path typed by the user into an absolute, existing directory: "~" and "~/x"
// are the home directory, a relative path is relative to cwd. The filesystem root and the home
// directory itself are refused, since reads nearly everywhere would then run without asking; whoever
// wants that can write the rule in settings.json.
func resolveDir(arg, cwd string) (string, error) {
	arg = strings.Trim(strings.TrimSpace(arg), `"'`)
	home, _ := os.UserHomeDir()
	switch {
	case arg == "~":
		arg = home
	case strings.HasPrefix(arg, "~/"):
		arg = filepath.Join(home, arg[2:])
	case strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, `\`):
		// Rooted without a drive letter on Windows ("/"): the current drive's root, not under cwd.
		arg, _ = filepath.Abs(arg)
	case !filepath.IsAbs(arg):
		arg = filepath.Join(cwd, arg)
	}
	dir := filepath.Clean(arg)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	fi, err := os.Stat(dir)
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %w", arg, errors.Unwrap(err))
	case !fi.IsDir():
		return "", fmt.Errorf("%s is not a directory", dir)
	case dir == filepath.Dir(dir):
		return "", errors.New("not the filesystem root: reads nearly everywhere would run without asking")
	case home != "" && dir == filepath.Clean(home):
		return "", errors.New("not your whole home directory: name a project directory, or write the rule in settings.json")
	}
	return dir, nil
}

// permissionModes is the order ⇧tab cycles through.
var permissionModes = []permission.Mode{permission.ModeAsk, permission.ModeAuto, permission.ModeOff}

// cyclePermissionMode moves to the next permission mode, for this session.
func (m *tuiModel) cyclePermissionMode() {
	cur := m.rt.PermissionMode()
	next := permissionModes[0]
	for i, mode := range permissionModes {
		if mode == cur {
			next = permissionModes[(i+1)%len(permissionModes)]
		}
	}
	if err := m.rt.SetPermissionMode(next); err != nil {
		m.status = err.Error()
		return
	}
	m.status = permissionStatus(next, m.rt.AutoModeReady())
	m.noteClassifierProblems()
}

// noteClassifierProblems tells the person, once for each problem, that auto mode's classifier cannot
// be opened: without it the mode asks about calls it would have decided, which looks like auto mode
// doing nothing (ISSUES.md #7). Only in auto mode, where it matters.
func (m *tuiModel) noteClassifierProblems() {
	if m.rt.PermissionMode() != permission.ModeAuto {
		return
	}
	for _, p := range m.rt.ClassifierStatus().Problems {
		if m.noted[p] {
			continue
		}
		if m.noted == nil {
			m.noted = map[string]bool{}
		}
		m.noted[p] = true
		m.appendInfo("Auto mode cannot use its classifier: " + p + ". Calls it would have decided are asked about instead " +
			"(see docs/permissions.md, and ~/.larp/logs/larp.log).")
	}
	m.refresh()
}

// permissionLabel is the header's permission mode, with what decides in auto mode: the classifier's
// tiers ("auto · d1→gemini"), or why there is none.
func (m *tuiModel) permissionLabel() string {
	mode := m.rt.PermissionMode()
	label := "permissions: " + string(mode)
	if mode != permission.ModeAuto {
		return label
	}
	st := m.rt.ClassifierStatus()
	switch {
	case !st.Active || len(st.Tiers) == 0:
		return label + " (no classifier: asks)"
	case len(st.Problems) > 0:
		return label + " (classifier down: asks)"
	}
	return label + " · " + strings.Join(st.Tiers, "→")
}

// permissionStatus says what a mode does, for the status bar. Auto mode with no classifier set up
// says so: it asks like ask mode, which would otherwise look like auto mode not working.
func permissionStatus(mode permission.Mode, autoReady bool) string {
	if mode == permission.ModeAuto && !autoReady {
		return "permissions: auto, but no classifier is set up, so it asks like ask mode (see docs/permissions.md)"
	}
	what := map[permission.Mode]string{
		permission.ModeAsk:  "ask before every call but reads",
		permission.ModeAuto: "a classifier decides, risky calls ask",
		permission.ModeOff:  "never ask; hard deny rules still apply",
	}[mode]
	return fmt.Sprintf("permissions: %s, %s", mode, what)
}

// cmdMouse is "/mouse [on|off]": the TUI captures the mouse so the wheel scrolls the transcript, which
// takes selection away from the terminal; off gives selection back (ISSUES.md #5).
func (m *tuiModel) cmdMouse(args string) tea.Cmd {
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "":
		m.mouseOff = !m.mouseOff
	case "on":
		m.mouseOff = false
	case "off":
		m.mouseOff = true
	default:
		m.fail("usage: /mouse [on|off]")
		return nil
	}
	if m.mouseOff {
		m.appendInfo("Mouse off: your terminal selects and copies text, as in any program. The wheel no longer scrolls; use pgup and pgdn. /mouse turns it back on.")
	} else {
		m.appendInfo("Mouse on: the wheel scrolls. Drag over the transcript to select and copy (it copies when you let go), double-click a word, triple-click a line. Option (macOS) or Shift while dragging uses your terminal's own selection.")
	}
	m.refresh()
	return nil
}

func (m *tuiModel) cmdCopy(args string) tea.Cmd {
	idx := 0
	if args != "" {
		n, err := strconv.Atoi(args)
		if err != nil || n < 1 {
			m.fail("usage: /copy [block-number]")
			return nil
		}
		idx = n
	}
	return m.copyCodeBlock(idx)
}

// cmdCompact compacts the context now (TUI-029), with args as instructions for the summary. The
// compaction is a run of its own: its events show as an automatic one's do, and esc stops it.
func (m *tuiModel) cmdCompact(args string) tea.Cmd {
	if m.running {
		m.fail("compaction can run once the agent is idle (esc aborts)")
		return nil
	}
	if m.bash != nil {
		m.fail("a shell command is still running (esc stops it)")
		return nil
	}
	if len(m.agent.Messages()) == 0 {
		m.fail("nothing to compact yet")
		return nil
	}
	if _, err := m.agent.CompactWith(m.ctx, args); err != nil {
		if errors.Is(err, agent.ErrBusy) {
			m.fail("compaction can run once the agent is idle (esc aborts)")
		} else {
			m.appendError("compact", err.Error())
		}
		return nil
	}
	m.manualCompact = true
	m.running, m.lastEvent = true, time.Now()
	m.state = stateWorking
	m.status = "compacting"
	return m.spin.Tick
}
