package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/subagent"
)

// The settings view (/settings, TUI-021): the settings people change most, by section, each with
// its value and where it comes from. Enter edits a row (a list cycles with ←→, a number is typed,
// a switch flips); every change is saved to $LARP_HOME/settings.json, keeping the rest of the file,
// and applied to the running session when it can be.

type settingKind int

const (
	settingList   settingKind = iota // one of options
	settingNumber                    // a whole number; empty means the default
	settingSwitch                    // on or off
	settingAction                    // opens something else (the model picker)
)

// settingRow is one setting in the view.
type settingRow struct {
	group, label, help string
	kind               settingKind
	options            []string
	path               []string
	// value is the setting's value in the file ("" when unset); def is what applies then.
	value func(st settings.Settings) string
	def   string
	// apply applies a new value to the running session; it returns whether it could and a command
	// to run. Nil means the setting applies to new sessions only.
	apply func(m *tuiModel, value string) (bool, tea.Cmd)
	open  func(m *tuiModel) // settingAction
}

func boolText(b *bool, def bool) string {
	switch {
	case b == nil:
		return ""
	case *b:
		return "on"
	}
	return "off"
}

func intText(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// settingRows are the rows of the view.
func settingRows() []settingRow {
	levels := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	cd := compaction.DefaultSettings
	return []settingRow{
		{
			group: "Model", label: "Default model", kind: settingAction, help: "the model new sessions start on; enter opens the model picker",
			value: func(st settings.Settings) string {
				if st.DefaultModel == "" {
					return ""
				}
				return strings.TrimPrefix(st.DefaultProvider+"/"+st.DefaultModel, "/")
			}, def: "the first provider with a key",
			open: func(m *tuiModel) { m.closeSettings(); m.openModelPicker("") },
		},
		{
			group: "Model", label: "Thinking level", kind: settingList, options: levels, path: []string{"defaultThinkingLevel"},
			help:  "how much the model reasons before answering; clamped to what the model supports",
			value: func(st settings.Settings) string { return string(st.DefaultThinkingLevel) }, def: string(settings.DefaultThinkingLevel),
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) {
				m.setThinking(contract.ThinkingLevel(v))
				return true, nil
			},
		},
		{
			group: "Permissions", label: "Permission mode", kind: settingList, options: []string{"ask", "auto", "off"}, path: []string{"permissions", "mode"},
			help:  "which tool calls ask first: ask (all but reads), auto (a classifier decides), off (none; hard deny rules still apply)",
			value: func(st settings.Settings) string { return string(st.PermissionConfig().Mode) }, def: "ask",
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) {
				return m.rt.SetPermissionMode(permission.Mode(v)) == nil, nil
			},
		},
		{
			group: "Agents", label: "Max turns", kind: settingNumber, path: []string{"maxTurns"},
			help:  "the most turns (model calls) one message may take before the run stops; --max-turns wins",
			value: func(st settings.Settings) string { return strings.TrimPrefix(strconv.Itoa(st.MaxTurns), "0") },
			def:   strconv.Itoa(agent.DefaultMaxTurns),
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) {
				n, _ := strconv.Atoi(v)
				m.agent.SetMaxTurns(cmp.Or(n, agent.DefaultMaxTurns))
				return true, nil
			},
		},
		{
			group: "Agents", label: "Subagent max turns", kind: settingNumber, path: []string{"subagentMaxTurns"},
			help:  "the same limit for each subagent the model starts; applies to the next one",
			value: func(st settings.Settings) string { return strings.TrimPrefix(strconv.Itoa(st.SubagentMaxTurns), "0") },
			def:   strconv.Itoa(subagent.DefaultMaxTurns),
			apply: func(*tuiModel, string) (bool, tea.Cmd) { return true, nil }, // read as each subagent starts
		},
		{
			group: "Context", label: "Max output tokens", kind: settingNumber, path: []string{"maxOutputTokens"},
			help:  "caps each response; empty means the model's whole limit (OpenRouter reserves credit for it)",
			value: func(st settings.Settings) string { return strings.TrimPrefix(strconv.Itoa(st.MaxOutputTokens), "0") }, def: "the model's limit",
		},
		{
			group: "Context", label: "Compaction", kind: settingSwitch, path: []string{"compaction", "enabled"},
			help: "summarize old messages when the context fills up",
			value: func(st settings.Settings) string {
				c := st.Compaction
				return boolPtr(c, func(c *settings.Compaction) *bool { return c.Enabled })
			}, def: onOff(cd.Enabled),
		},
		{
			group: "Context", label: "Reserve tokens", kind: settingNumber, path: []string{"compaction", "reserveTokens"},
			help: "room kept free for the reply; compaction starts when the context would take it",
			value: func(st settings.Settings) string {
				c := st.Compaction
				return intPtr(c, func(c *settings.Compaction) *int { return c.ReserveTokens })
			}, def: strconv.Itoa(cd.ReserveTokens),
		},
		{
			group: "Context", label: "Keep recent tokens", kind: settingNumber, path: []string{"compaction", "keepRecentTokens"},
			help: "how much of the latest conversation compaction keeps word for word",
			value: func(st settings.Settings) string {
				c := st.Compaction
				return intPtr(c, func(c *settings.Compaction) *int { return c.KeepRecentTokens })
			}, def: strconv.Itoa(cd.KeepRecentTokens),
		},
		{
			group: "Context", label: "Default context window", kind: settingNumber, path: []string{"compaction", "defaultContextWindow"},
			help: "the window assumed for a model that reports none (local and custom models), so its context is still compacted",
			value: func(st settings.Settings) string {
				c := st.Compaction
				return intPtr(c, func(c *settings.Compaction) *int { return c.DefaultContextWindow })
			}, def: strconv.Itoa(compaction.DefaultContextWindow),
		},
		{
			group: "Context", label: "Prompt cache", kind: settingSwitch, path: []string{"promptCache", "enabled"},
			help: "mark the prompt for the provider's cache, so repeated context is cheaper",
			value: func(st settings.Settings) string {
				if st.PromptCache == nil {
					return ""
				}
				return boolText(st.PromptCache.Enabled, true)
			}, def: "on",
		},
		{
			group: "Display", label: "Theme", kind: settingList, options: []string{"auto", "light", "dark"}, path: []string{"tui", "theme"},
			help:  "auto follows the terminal's background; LARP_THEME overrides this",
			value: func(st settings.Settings) string { return st.TUISettings().Theme }, def: "auto",
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) { return true, m.setThemeSetting(v) },
		},
		{
			group: "Display", label: "Show thinking", kind: settingSwitch, path: []string{"tui", "showThinking"},
			help:  "show the model's reasoning, folded to one line",
			value: func(st settings.Settings) string { return boolText(st.TUISettings().ShowThinking, true) }, def: "on",
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) { m.hideThinking = v == "off"; return true, nil },
		},
		{
			group: "Display", label: "Expand tool output", kind: settingSwitch, path: []string{"tui", "expandOutput"},
			help:  "show tool output whole instead of folded (ctrl+o toggles one, /expand all)",
			value: func(st settings.Settings) string { return boolText(st.TUISettings().ExpandOutput, false) }, def: "off",
			apply: func(m *tuiModel, v string) (bool, tea.Cmd) {
				m.expandOutput = v == "on"
				m.openAll(m.expandOutput)
				return true, nil
			},
		},
	}
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func boolPtr[T any](p *T, f func(*T) *bool) string {
	if p == nil {
		return ""
	}
	return boolText(f(p), false)
}

func intPtr[T any](p *T, f func(*T) *int) string {
	if p == nil {
		return ""
	}
	return intText(f(p))
}

// settingsView is the open view.
type settingsView struct {
	rows    []settingRow
	cursor  int
	editing bool
	choice  int             // the option chosen while a list row is edited
	input   textinput.Model // the number being typed
	width   int
	height  int
}

func (m *tuiModel) cmdSettings(string) tea.Cmd {
	if m.running {
		m.fail("settings can change once the agent is idle (esc aborts)")
		return nil
	}
	m.settings = &settingsView{rows: settingRows(), width: m.width, height: m.view.Height()}
	m.layout()
	return nil
}

func (m *tuiModel) closeSettings() {
	m.settings = nil
	m.layout()
	m.refresh()
}

// shown is a row's value as the view shows it, and where it comes from.
func (m *tuiModel) shown(r settingRow) (value, source string) {
	if r.label == "Theme" && os.Getenv("LARP_THEME") != "" {
		return strings.ToLower(os.Getenv("LARP_THEME")), "LARP_THEME"
	}
	if v := r.value(m.rt.Settings()); v != "" {
		return v, "settings.json"
	}
	return r.def, "default"
}

// settingsKey handles keys while the view is open.
func (m *tuiModel) settingsKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.settings
	r := v.rows[v.cursor]
	if v.editing {
		switch msg.String() {
		case "esc":
			v.editing = false
			m.status = "not changed"
			return nil
		case "enter":
			v.editing = false
			switch r.kind {
			case settingList:
				return m.saveSetting(r, r.options[v.choice])
			case settingNumber:
				return m.saveSetting(r, strings.TrimSpace(v.input.Value()))
			}
			return nil
		case "left", "right":
			if r.kind == settingList {
				d := map[string]int{"left": -1, "right": 1}[msg.String()]
				v.choice = (v.choice + d + len(r.options)) % len(r.options)
				return nil
			}
		}
		if r.kind == settingNumber {
			var cmd tea.Cmd
			v.input, cmd = v.input.Update(msg)
			return cmd
		}
		return nil
	}
	switch msg.String() {
	case "esc", "q":
		m.closeSettings()
	case "up", "k":
		v.cursor = (v.cursor - 1 + len(v.rows)) % len(v.rows)
	case "down", "j":
		v.cursor = (v.cursor + 1) % len(v.rows)
	case "enter", " ":
		cur, _ := m.shown(r)
		switch r.kind {
		case settingAction:
			r.open(m)
		case settingSwitch:
			next := "on"
			if cur == "on" {
				next = "off"
			}
			return m.saveSetting(r, next)
		case settingList:
			v.editing, v.choice = true, max(slices.Index(r.options, cur), 0)
		case settingNumber:
			ti := textinput.New()
			ti.Prompt = ""
			ti.Placeholder = "empty: " + r.def
			ti.CharLimit = 9
			if n, err := strconv.Atoi(cur); err == nil {
				ti.SetValue(strconv.Itoa(n))
			}
			ti.Focus()
			v.input, v.editing = ti, true
		}
	}
	return nil
}

// saveSetting saves value for r (an empty number removes the key), then applies it to the
// running session when it can.
func (m *tuiModel) saveSetting(r settingRow, value string) tea.Cmd {
	var stored any = value
	switch r.kind {
	case settingSwitch:
		stored = value == "on"
	case settingNumber:
		if value == "" {
			stored = nil
		} else {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				m.fail(fmt.Sprintf("%s: %q is not a whole number", r.label, value))
				return nil
			}
			stored = n
		}
	}
	var raw json.RawMessage
	if stored != nil {
		raw, _ = json.Marshal(stored) // a string, a bool or an int
	}
	if err := m.rt.SaveSetting(r.path, raw); err != nil {
		m.fail(err.Error())
		return nil
	}
	if r.apply == nil {
		m.status = fmt.Sprintf("saved %s · applies to new sessions", strings.ToLower(r.label))
		return nil
	}
	live, cmd := r.apply(m, value)
	if live {
		m.status = fmt.Sprintf("saved %s · applied now", strings.ToLower(r.label))
	} else {
		m.status = fmt.Sprintf("saved %s · applies to new sessions", strings.ToLower(r.label))
	}
	return cmd
}

// settingsBody draws the view.
func (m *tuiModel) settingsBody() string {
	v := m.settings
	out := []string{tuiBrandStyle.Render(" Settings") + tuiFaintStyle.Render("  "+shortHome(m.rt.Home()+"/"+settings.FileName)), ""}
	labelW := 0
	for _, r := range v.rows {
		labelW = max(labelW, lipgloss.Width(r.label))
	}
	group := ""
	for i, r := range v.rows {
		if r.group != group {
			group = r.group
			if i > 0 {
				out = append(out, "")
			}
			out = append(out, " "+tuiToolName.Render(group))
		}
		value, source := m.shown(r)
		cursor := "  "
		if i == v.cursor {
			cursor = tuiBrandStyle.Render("❯ ")
		}
		valueStyle := lipgloss.NewStyle()
		if source == "default" {
			valueStyle = tuiStatusStyle
		}
		shownValue := valueStyle.Render(value)
		if i == v.cursor && v.editing {
			switch r.kind {
			case settingList:
				shownValue = tuiBrandStyle.Render("‹ " + r.options[v.choice] + " ›")
			case settingNumber:
				shownValue = v.input.View()
			}
		}
		line := "  " + cursor + r.label + strings.Repeat(" ", labelW-lipgloss.Width(r.label)) + "   " + shownValue + tuiFaintStyle.Render("  "+source)
		out = append(out, ansi.Truncate(line, max(m.width-1, 8), "…"))
	}
	for len(out) < v.height-2 {
		out = append(out, "")
	}
	r := v.rows[v.cursor]
	help := r.help
	if r.apply == nil && r.kind != settingAction {
		help += " · applies to new sessions"
	}
	out = append(out, " "+tuiStatusStyle.Render(ansi.Truncate(help, max(m.width-2, 8), "…")))
	keys := keyHints("↑↓", "move", "enter", "change", "esc", "close")
	if v.editing {
		keys = keyHints("←→", "choose", "enter", "save", "esc", "cancel")
		if r.kind == settingNumber {
			keys = keyHints("enter", "save", "esc", "cancel")
		}
	}
	out = append(out, " "+keys)
	return strings.Join(out, "\n")
}

// ---- display settings ----

// themeSetting is settings.json's tui.theme ("", "auto", "light" or "dark"); LARP_THEME wins.
var themeSetting string

// setThemeSetting applies a new tui.theme: light and dark switch now, auto asks the terminal.
func (m *tuiModel) setThemeSetting(v string) tea.Cmd {
	themeSetting = v
	if os.Getenv("LARP_THEME") != "" {
		return nil
	}
	if v == "auto" {
		return tea.RequestBackgroundColor
	}
	m.applyBackgroundForced(v == "dark")
	return nil
}

// useDisplaySettings applies settings.json's tui settings when the TUI starts.
func (m *tuiModel) useDisplaySettings() {
	t := m.rt.Settings().TUISettings()
	themeSetting = t.Theme
	if dark, forced := forcedTheme(); forced && dark != theme.dark {
		setTheme(dark)
		m.md = newMarkdownRenderer(76)
		m.editor.restyle()
	}
	m.hideThinking = t.ShowThinking != nil && !*t.ShowThinking
	m.expandOutput = t.ExpandOutput != nil && *t.ExpandOutput
}
