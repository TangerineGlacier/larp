package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

// The TUI's palettes (TUI-016): one for dark terminals and one for light ones (Catppuccin
// Latte), chosen from the terminal's background colour, or by LARP_THEME=light|dark. Markdown and
// code blocks switch with them (glamour's dark and light styles; Catppuccin Mocha and Latte).

// palette is a theme's colours and the styles of the renderers that are not lipgloss.
type palette struct {
	dark                                            bool
	accent, user, tool, ok, err, muted, faint, pill string
	logo                                            []string // the start screen's gradient
	glamour, chroma, codeHeader, codeGutter         string
}

var (
	darkPalette = palette{
		dark: true, accent: "#7D7CF9", user: "#5FAFD7", tool: "#E5A55B", ok: "#73C991", err: "#F0626E",
		muted: "#7A7F8C", faint: "#4A4F5C", pill: "#16161E",
		logo:    []string{"#CBA6F7", "#F5C2E7", "#B4BEFE", "#74C7EC"}, // Catppuccin Mocha
		glamour: "dark", chroma: "catppuccin-mocha", codeHeader: "#7A7A7A", codeGutter: "#5C6370",
	}
	lightPalette = palette{ // Catppuccin Latte
		accent: "#7287FD", user: "#1E66F5", tool: "#FE640B", ok: "#40A02B", err: "#D20F39",
		muted: "#6C6F85", faint: "#9CA0B0", pill: "#EFF1F5",
		logo:    []string{"#8839EF", "#EA76CB", "#7287FD", "#209FB5"},
		glamour: "light", chroma: "catppuccin-latte", codeHeader: "#7C7F93", codeGutter: "#9CA0B0",
	}
)

// The current theme's colours and styles; setTheme sets them.
var (
	theme palette

	colAccent, colUser, colTool, colOK, colErr, colMuted, colFaint, colPillTxt color.Color

	tuiBrandStyle, tuiUserStyle, tuiUserBar, tuiToolStyle, tuiToolName, tuiErrorStyle lipgloss.Style
	tuiStatusStyle, tuiFaintStyle, tuiOkStyle, tuiKeyStyle                            lipgloss.Style

	// Thinking (TUI-018): dim and italic, set apart from the reply.
	tuiThinkHead, tuiThinkText lipgloss.Style

	// Diffs (TUI-017): foreground colours only, so they read on any background.
	tuiDiffAdd, tuiDiffDel, tuiDiffCtx, tuiDiffGutter, tuiDiffMeta lipgloss.Style

	tuiInputFrame, tuiPill lipgloss.Style
)

func init() {
	dark, _ := forcedTheme()
	setTheme(dark)
}

// forcedTheme reads LARP_THEME, else settings.json's tui.theme: dark reports whether it asks for
// the dark theme, and forced whether it asks for either (rather than auto).
func forcedTheme() (dark, forced bool) {
	choice := strings.ToLower(os.Getenv("LARP_THEME"))
	if choice == "" {
		choice = themeSetting // settings.json's tui.theme (TUI-021)
	}
	switch choice {
	case "light":
		return false, true
	case "dark":
		return true, true
	}
	return true, false
}

// setTheme switches every colour and style to the dark or the light palette.
func setTheme(dark bool) {
	theme = lightPalette
	if dark {
		theme = darkPalette
	}
	c := lipgloss.Color
	colAccent, colUser, colTool, colOK = c(theme.accent), c(theme.user), c(theme.tool), c(theme.ok)
	colErr, colMuted, colFaint, colPillTxt = c(theme.err), c(theme.muted), c(theme.faint), c(theme.pill)
	fg := func(col color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(col) }

	tuiBrandStyle, tuiUserStyle, tuiUserBar = fg(colAccent).Bold(true), fg(colUser).Bold(true), fg(colUser)
	tuiToolStyle, tuiToolName, tuiErrorStyle = fg(colTool), fg(colTool).Bold(true), fg(colErr)
	tuiStatusStyle, tuiFaintStyle, tuiOkStyle, tuiKeyStyle = fg(colMuted), fg(colFaint), fg(colOK), fg(colMuted).Bold(true)
	tuiThinkHead, tuiThinkText = fg(colMuted).Italic(true), fg(colFaint).Italic(true)
	tuiDiffAdd, tuiDiffDel, tuiDiffCtx = fg(colOK), fg(colErr), fg(colMuted)
	tuiDiffGutter, tuiDiffMeta = fg(colFaint), fg(colMuted).Italic(true)
	tuiInputFrame = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)
	tuiPill = fg(colPillTxt).Bold(true).Padding(0, 1)
	codeHeaderStyle, codeGutterStyle = fg(c(theme.codeHeader)), fg(c(theme.codeGutter))
	logoStops = theme.logo
}

// applyBackground switches the theme for the terminal's background, unless LARP_THEME chose one,
// and re-renders everything that was drawn in the old one. It reports whether anything changed.
func (m *tuiModel) applyBackground(dark bool) bool {
	if _, forced := forcedTheme(); forced {
		return false
	}
	return m.applyBackgroundForced(dark)
}

// applyBackgroundForced switches to the dark or light theme whatever was chosen before, and
// re-renders everything drawn in the old one. It reports whether anything changed.
func (m *tuiModel) applyBackgroundForced(dark bool) bool {
	if dark == theme.dark {
		return false
	}
	setTheme(dark)
	m.md = newMarkdownRenderer(76)
	m.editor.restyle()
	m.spin.Style = lipgloss.NewStyle().Foreground(colTool)
	for _, b := range m.blocks {
		b.width = 0 // render again, in the new colours
	}
	m.streamOut = streamRender{}
	m.refresh()
	return true
}

// renderUser renders a user message as a labelled block behind a coloured bar.
func renderUser(text string, images, width int) string {
	bar := tuiUserBar.Render("▌ ")
	wrap := lipgloss.NewStyle().Width(max(width-2, 10))
	lines := []string{bar + tuiUserStyle.Render("you")}
	if text != "" {
		for _, l := range strings.Split(wrap.Render(text), "\n") {
			lines = append(lines, bar+strings.TrimRight(l, " "))
		}
	}
	if images > 0 {
		lines = append(lines, bar+tuiToolStyle.Render("▣ ")+tuiFaintStyle.Render(plural(images, "image")))
	}
	return strings.Join(lines, "\n")
}

// assistantLabel heads each assistant reply.
func assistantLabel() string { return tuiBrandStyle.Render("◆ larp") }

// renderToolStart renders a tool call: its name and a compact form of its arguments. edit and
// write show only their path: what they change is the diff under their result (TUI-017).
func renderToolStart(name string, args json.RawMessage, width int) string {
	line := "  " + tuiToolStyle.Render("⏺ ") + tuiToolName.Render(name)
	if name == "edit" || name == "write" {
		var a struct {
			Path  string            `json:"path"`
			Edits []json.RawMessage `json:"edits"`
		}
		if json.Unmarshal(args, &a) == nil && a.Path != "" {
			shown := a.Path
			if len(a.Edits) > 1 {
				shown += fmt.Sprintf(" (%d edits)", len(a.Edits))
			}
			return line + "  " + tuiStatusStyle.Render(truncate(shown, width-lipgloss.Width(line)-2))
		}
	}
	if a := compactArgs(args, width-lipgloss.Width(line)-2); a != "" {
		line += "  " + tuiStatusStyle.Render(a)
	}
	return line
}

// renderToolProgress renders the line under a running tool call.
func renderToolProgress(preview string, width int) string {
	text := "…"
	if preview != "" {
		text = "… " + preview
	}
	return tuiFaintStyle.Render("  ⎿ ") + tuiStatusStyle.Render(truncate(text, width-6))
}

// renderToolEnd renders a finished tool call's result line.
func renderToolEnd(isErr bool, summary string, durationMs int64, width int) string {
	mark := tuiOkStyle.Render("✓")
	if isErr {
		mark = tuiErrorStyle.Render("✗")
	}
	tail := ""
	if durationMs > 0 {
		tail = fmt.Sprintf(" · %dms", durationMs)
	}
	return tuiFaintStyle.Render("  ⎿ ") + mark + " " + tuiStatusStyle.Render(truncate(summary, width-10-len(tail))+tail)
}

// renderInfo renders a note from larp itself, wrapped to width behind a faint bar.
func renderInfo(text string, width int) string {
	bar := tuiFaintStyle.Render("│ ")
	wrap := lipgloss.NewStyle().Width(max(width-2, 10))
	var lines []string
	for _, l := range strings.Split(wrap.Render(text), "\n") {
		lines = append(lines, bar+tuiStatusStyle.Render(strings.TrimRight(l, " ")))
	}
	return strings.Join(lines, "\n")
}

// renderNote renders why a command did not run: a warning mark, wrapped to width.
func renderNote(text string, width int) string {
	head := tuiToolStyle.Render("⚠ ")
	wrap := lipgloss.NewStyle().Width(max(width-2, 10))
	lines := strings.Split(wrap.Render(text), "\n")
	for i, l := range lines {
		lead := "  "
		if i == 0 {
			lead = head
		}
		lines[i] = lead + tuiStatusStyle.Render(strings.TrimRight(l, " "))
	}
	return strings.Join(lines, "\n")
}

// renderError renders an error, wrapped to width.
func renderError(label, msg string, width int) string {
	head := "✗ " + label + " "
	wrapped := lipgloss.NewStyle().Width(max(width-lipgloss.Width(head), 10)).Render(msg)
	lines := strings.Split(wrapped, "\n")
	pad := strings.Repeat(" ", lipgloss.Width(head))
	for i, l := range lines {
		l = tuiErrorStyle.Render(strings.TrimRight(l, " "))
		if i == 0 {
			lines[i] = tuiErrorStyle.Bold(true).Render(strings.TrimSpace(head)) + " " + l
		} else {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

// compactArgs turns a tool call's JSON arguments into "key=value" pairs, sorted by key, that fit in
// width. Arguments that are not a JSON object are shown as they are.
func compactArgs(raw json.RawMessage, width int) string {
	if len(raw) == 0 {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return truncate(oneLine(string(raw)), width)
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := obj[k]
		var s string
		if str, ok := v.(string); ok {
			s = str
		} else {
			b, _ := json.Marshal(v)
			s = string(b)
		}
		parts = append(parts, k+"="+oneLine(s))
	}
	return truncate(strings.Join(parts, " "), width)
}

// statusBar renders the bottom line: a state pill, the status, and key hints on the right.
func statusBar(state string, pillColor color.Color, status, hints string, width int) string {
	pill := tuiPill.Background(pillColor).Render(state)
	left := pill + " " + tuiStatusStyle.Render(status)
	gap := width - lipgloss.Width(left) - lipgloss.Width(hints) - 1
	if gap < 1 {
		return left
	}
	return left + strings.Repeat(" ", gap) + hints
}

// keyHints renders "key action" pairs separated by dots.
func keyHints(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, tuiKeyStyle.Render(pairs[i])+" "+tuiStatusStyle.Render(pairs[i+1]))
	}
	return strings.Join(parts, tuiFaintStyle.Render(" · "))
}

// shortTokens formats a token count compactly: 950, 2.1k, 1.3M.
func shortTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	}
	return fmt.Sprint(n)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// truncate shortens plain text to width runes, ending in "…" when cut.
func truncate(s string, width int) string {
	if width <= 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	return string(r[:width-1]) + "…"
}
