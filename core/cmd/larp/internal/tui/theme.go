package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

// The TUI's palette. Mid-saturation colours that read on dark and light terminals; glamour and the
// code blocks keep their own dark styles.
var (
	colAccent  = lipgloss.Color("#7D7CF9") // larp, the input frame, the user bar
	colUser    = lipgloss.Color("#5FAFD7")
	colTool    = lipgloss.Color("#E5A55B")
	colOK      = lipgloss.Color("#73C991")
	colErr     = lipgloss.Color("#F0626E")
	colMuted   = lipgloss.Color("#7A7F8C")
	colFaint   = lipgloss.Color("#4A4F5C")
	colPillTxt = lipgloss.Color("#16161E")
)

var (
	tuiBrandStyle  = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	tuiUserStyle   = lipgloss.NewStyle().Foreground(colUser).Bold(true)
	tuiUserBar     = lipgloss.NewStyle().Foreground(colUser)
	tuiToolStyle   = lipgloss.NewStyle().Foreground(colTool)
	tuiToolName    = lipgloss.NewStyle().Foreground(colTool).Bold(true)
	tuiErrorStyle  = lipgloss.NewStyle().Foreground(colErr)
	tuiStatusStyle = lipgloss.NewStyle().Foreground(colMuted)
	tuiFaintStyle  = lipgloss.NewStyle().Foreground(colFaint)
	tuiOkStyle     = lipgloss.NewStyle().Foreground(colOK)
	tuiKeyStyle    = lipgloss.NewStyle().Foreground(colMuted).Bold(true)

	// Thinking (TUI-018): dim and italic, set apart from the reply.
	tuiThinkHead = lipgloss.NewStyle().Foreground(colMuted).Italic(true)
	tuiThinkText = lipgloss.NewStyle().Foreground(colFaint).Italic(true)

	// Diffs (TUI-017): foreground colours only, so they read on any background (TUI-016).
	tuiDiffAdd    = lipgloss.NewStyle().Foreground(colOK)
	tuiDiffDel    = lipgloss.NewStyle().Foreground(colErr)
	tuiDiffCtx    = lipgloss.NewStyle().Foreground(colMuted)
	tuiDiffGutter = lipgloss.NewStyle().Foreground(colFaint)
	tuiDiffMeta   = lipgloss.NewStyle().Foreground(colMuted).Italic(true)

	tuiInputFrame = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)
	tuiPill       = lipgloss.NewStyle().Foreground(colPillTxt).Bold(true).Padding(0, 1)
)

// renderUser renders a user message as a labelled block behind a coloured bar.
func renderUser(text string, width int) string {
	bar := tuiUserBar.Render("▌ ")
	wrap := lipgloss.NewStyle().Width(max(width-2, 10))
	lines := []string{bar + tuiUserStyle.Render("you")}
	for _, l := range strings.Split(wrap.Render(text), "\n") {
		lines = append(lines, bar+strings.TrimRight(l, " "))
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
