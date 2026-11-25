package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/permission"
)

// command is one slash command.
type command struct {
	name, args, help string
	run              func(m *tuiModel, args string) tea.Cmd
}

// commands are the TUI's slash commands, in the order /help lists them. "/skill:<name>" is not one:
// it is expanded by the runtime and sent to the model.
var commands []command

func init() {
	commands = []command{
		{"help", "", "list the commands", (*tuiModel).cmdHelp},
		{"model", "[provider/id[:level]]", "pick a model, or switch to one directly", (*tuiModel).cmdModel},
		{"login", "[provider]", "store an API key for a provider in $LARP_HOME/auth.json", (*tuiModel).cmdLogin},
		{"logout", "<provider>", "remove a provider's stored API key", (*tuiModel).cmdLogout},
		{"permissions", "[ask|auto|off|save]", "which tool calls ask first (⇧tab cycles; save makes it the default)", (*tuiModel).cmdPermissions},
		{"approvals", "", "", (*tuiModel).cmdPermissions},
		{"thinking", "[level]", "set the thinking level: off, minimal, low, medium, high (ctrl+t cycles)", (*tuiModel).cmdThinking},
		{"resume", "[session-id]", "pick a session of this directory to continue", (*tuiModel).cmdResume},
		{"new", "", "start a new session", (*tuiModel).cmdNew},
		{"fork", "", "branch a new session from an earlier message", (*tuiModel).cmdFork},
		{"name", "<text>", "name this session", (*tuiModel).cmdName},
		{"copy", "[n]", "copy code block n (default: the last one)", (*tuiModel).cmdCopy},
		{"expand", "", "show every tool output, diff and thinking block whole (ctrl+o: the latest)", (*tuiModel).cmdExpand},
		{"collapse", "", "fold them back to one line each", (*tuiModel).cmdCollapse},
		{"quit", "", "leave larp (also /exit, :q, ctrl+c)", func(m *tuiModel, _ string) tea.Cmd { return m.quit() }},
		{"exit", "", "", func(m *tuiModel, _ string) tea.Cmd { return m.quit() }},
	}
}

// commandLike matches text that is meant as a command ("/name" or "/name args"), not a path such as
// "/usr/bin/env" or a skill invocation.
var commandLike = regexp.MustCompile(`^/([a-z][a-z-]*)(\s|$)`)

// keepsScroll reports whether text is a command that changes the transcript in place (/expand,
// /collapse), so the reader keeps their place instead of jumping to the bottom.
func keepsScroll(text string) bool {
	sub := commandLike.FindStringSubmatch(text)
	return sub != nil && (sub[1] == "expand" || sub[1] == "collapse")
}

// runCommand runs text as a slash command. ok is false for text that is a message for the model.
func (m *tuiModel) runCommand(text string) (cmd tea.Cmd, ok bool) {
	switch text {
	case ":q", ":q!", ":wq", ":qa": // vim's quit, for the hands that type it anyway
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
	m.status = fmt.Sprintf("unknown command /%s: see /help", sub[1])
	return nil, true
}

func (m *tuiModel) cmdHelp(string) tea.Cmd {
	var b strings.Builder
	b.WriteString("Commands:")
	for _, c := range commands {
		if c.help == "" {
			continue
		}
		usage := "/" + c.name
		if c.args != "" {
			usage += " " + c.args
		}
		fmt.Fprintf(&b, "\n  %-42s %s", usage, c.help)
	}
	b.WriteString("\n  /skill:<name> [args]                       send a skill's instructions")
	b.WriteString("\nKeys: enter send (steer while working) · ⇧enter or ^j new line · ⌥enter queue a follow-up · ↑↓ history ·" +
		" tab complete · esc abort · ^o expand the latest output · ⇧tab permission mode · ^t thinking · ^y copy code · pgup/pgdn scroll" +
		"\nImages: ^v (or ⌘v) pastes one from the clipboard · drag an image file in to attach it · backspace in an empty editor removes the last")
	m.appendInfo(b.String())
	return nil
}

func (m *tuiModel) cmdModel(args string) tea.Cmd {
	if m.running {
		m.status = "the model can change once the agent is idle (esc aborts)"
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
		m.status = "the model can change once the agent is idle (esc aborts)"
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
		m.status = "usage: /logout <provider>"
		return nil
	}
	removed, err := m.rt.RemoveAPIKey(args)
	switch {
	case err != nil:
		m.appendError("logout", err.Error())
	case removed:
		m.appendInfo(fmt.Sprintf("Removed the stored API key for %s.", args))
	default:
		m.status = "no stored API key for " + args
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
	mode, err := permission.ParseMode(args)
	if err == nil {
		err = m.rt.SetPermissionMode(mode)
	}
	if err != nil {
		m.status = err.Error()
		return nil
	}
	m.status = permissionStatus(mode, m.rt.AutoModeReady())
	return nil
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

func (m *tuiModel) cmdCopy(args string) tea.Cmd {
	idx := 0
	if args != "" {
		n, err := strconv.Atoi(args)
		if err != nil || n < 1 {
			m.status = "usage: /copy [block-number]"
			return nil
		}
		idx = n
	}
	return m.copyCodeBlock(idx)
}
