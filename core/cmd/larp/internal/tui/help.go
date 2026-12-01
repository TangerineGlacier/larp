package tui

import (
	"fmt"
	"strings"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/permission"
)

// /help and command completion (TUI-024): /help is generated from the command list and the key
// table below, grouped; after "/name " the completion menu offers the command's arguments where
// they are known.

// commandGroups is the order /help lists its sections in.
var commandGroups = []string{"Session", "Model", "Permissions", "Agents", "Transcript", "Other"}

// keyBinding is one row of /help's key table.
type keyBinding struct{ keys, what, group string }

// keyBindings are the TUI's keys, by group, as /help lists them.
var keyBindings = []keyBinding{
	{"enter", "send (while the agent works: steer it)", "Editing"},
	{"⇧enter, ^j", "new line", "Editing"},
	{"⌥enter", "queue a follow-up while the agent works", "Editing"},
	{"↑ ↓", "history (in a menu: choose)", "Editing"},
	{"tab", "complete a command or its argument", "Editing"},
	{"esc", "close a menu; abort the run", "Editing"},
	{"^g", "write the prompt in $EDITOR", "Editing"},
	{"!cmd", "run a shell command; the model sees it next turn", "Shell"},
	{"!!cmd", "run one the model does not see", "Shell"},
	{"⇧tab", "cycle the permission mode", "Agent"},
	{"^t", "cycle the thinking level", "Agent"},
	{"^o", "expand or collapse the latest output", "View"},
	{"pgup pgdn, wheel", "scroll the transcript", "View"},
	{"^y", "copy the last code block", "View"},
	{"^v, ⌘v", "paste an image from the clipboard (or drag a file in)", "Images"},
	{"backspace", "in an empty editor: drop the last image", "Images"},
	{"^c", "stop the run; twice quits", "Other"},
	{":q", "quit", "Other"},
}

// helpText is /help: the commands by group, then the keys by group.
func helpText() string {
	var b strings.Builder
	b.WriteString("Commands")
	width := 0
	for _, c := range commands {
		width = max(width, len(usage(c)))
	}
	width = max(width, len("/skill:<name> [args]"))
	for _, g := range commandGroups {
		fmt.Fprintf(&b, "\n\n  %s", g)
		for _, c := range commands {
			if c.group == g {
				fmt.Fprintf(&b, "\n    %-*s  %s", width, usage(c), c.help)
			}
		}
		if g == "Other" {
			fmt.Fprintf(&b, "\n    %-*s  %s", width, "/skill:<name> [args]", "send a skill's instructions")
		}
	}
	b.WriteString("\n\nKeys")
	keyW := 0
	for _, k := range keyBindings {
		keyW = max(keyW, len([]rune(k.keys)))
	}
	group := ""
	for _, k := range keyBindings {
		if k.group != group {
			group = k.group
			fmt.Fprintf(&b, "\n\n  %s", group)
		}
		fmt.Fprintf(&b, "\n    %s%s  %s", k.keys, strings.Repeat(" ", keyW-len([]rune(k.keys))), k.what)
	}
	return b.String()
}

// usage is "/name args".
func usage(c command) string {
	if c.args == "" {
		return "/" + c.name
	}
	return "/" + c.name + " " + c.args
}

// fail reports a command that could not run: in the status bar, and as a line in the transcript
// that stays (TUI-024).
func (m *tuiModel) fail(msg string) {
	m.status = msg
	if msg != "" {
		m.appendNote(strings.ToUpper(msg[:1]) + msg[1:] + ".")
	}
	m.refresh()
}

// argCompletions are the values the menu offers after "/name ": empty for a command whose
// arguments are not known in advance.
func (m *tuiModel) argCompletions(name string) []completion {
	var out []completion
	add := func(value, help string) {
		out = append(out, completion{text: name + " " + value, help: help, direct: true, arg: true})
	}
	switch name {
	case "model":
		for _, o := range m.rt.Models() {
			if o.Status == "deprecated" {
				continue
			}
			help := o.Info.DisplayName
			if !o.Ready {
				help += " · needs key"
			}
			add(o.Ref(), help)
		}
	case "login", "logout":
		for _, p := range m.rt.Providers() {
			if name == "logout" && p.Source != app.KeyStored {
				continue // only a stored key can be removed
			}
			add(p.Name, providerHeading(p))
		}
	case "thinking":
		for _, l := range contract.SupportedThinkingLevels(m.agent.Provider().Info()) {
			add(string(l), "")
		}
	case "permissions":
		describe := map[permission.Mode]string{
			permission.ModeAsk:  "ask before every call but reads",
			permission.ModeAuto: "a classifier decides; risky calls still ask",
			permission.ModeOff:  "ask about nothing (hard deny rules still apply)",
		}
		for _, mode := range permissionModes {
			add(string(mode), describe[mode])
		}
		add("save", "make the current mode the default")
	case "decide":
		add("add", "add a backend: add <name> <type> [url=…] [model=…] [keyenv=…]")
		add("test", "ask a backend about a read, a build and an rm -rf")
		add("remove", "remove a backend")
		add("permission", "permission <on|shadow|off> [tiers] [floors]")
	case "export":
		add("clipboard", "copy the Markdown instead of writing a file")
	case "resume":
		if list, err := m.rt.Sessions(m.ctx); err == nil {
			for _, s := range list {
				label := s.Name
				if label == "" {
					label = oneLine(s.FirstUserText)
				}
				if label != "" {
					add(shortID(s.ID), truncate(label, 50))
				}
			}
		}
	}
	return out
}
