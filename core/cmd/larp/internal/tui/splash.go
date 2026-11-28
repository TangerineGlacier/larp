package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// The start screen: until the first message, the transcript area shows the LARP logo, centred, in
// a Catppuccin Mocha gradient, with a few hints and larp's notes (a missing model, a resumed
// session's notice) under it.

// logo is LARP in figlet's "ANSI Shadow" font.
var logo = []string{
	"██╗      █████╗ ██████╗ ██████╗ ",
	"██║     ██╔══██╗██╔══██╗██╔══██╗",
	"██║     ███████║██████╔╝██████╔╝",
	"██║     ██╔══██║██╔══██╗██╔═══╝ ",
	"███████╗██║  ██║██║  ██║██║     ",
	"╚══════╝╚═╝  ╚═╝╚═╝  ╚═╝╚═╝     ",
}

// logoStops are the gradient's colours, left to right: mauve, pink, lavender and sapphire, from
// Catppuccin Mocha on dark terminals and Latte on light ones (setTheme).
var logoStops []string

// splashNoteWidth caps the width of the notes under the logo.
const splashNoteWidth = 72

// showSplash reports whether the start screen shows: nothing has been said in this session yet,
// no picker covers the transcript, and larp's notes are short.
func (m *tuiModel) showSplash() bool {
	if m.chatted || m.stream.Len() > 0 || m.running || m.picker != nil {
		return false
	}
	// Long notes (/help) need the whole transcript area.
	return len(m.transcriptLines(min(m.width, splashNoteWidth))) <= splashMaxNoteLines
}

// splashMaxNoteLines is how many lines of notes fit under the logo; more replace the start screen.
const splashMaxNoteLines = 8

// renderLogo draws the logo with each column coloured along the gradient.
func renderLogo() string {
	width := 0
	for _, l := range logo {
		width = max(width, len([]rune(l)))
	}
	stops := make([]color.Color, len(logoStops))
	for i, h := range logoStops {
		stops[i] = lipgloss.Color(h)
	}
	colors := lipgloss.Blend1D(width, stops...)
	out := make([]string, len(logo))
	for i, l := range logo {
		var b strings.Builder
		for j, r := range []rune(l) {
			if r == ' ' {
				b.WriteRune(r)
				continue
			}
			b.WriteString(lipgloss.NewStyle().Foreground(colors[j]).Bold(true).Render(string(r)))
		}
		out[i] = b.String()
	}
	return strings.Join(out, "\n")
}

// splash renders the start screen for a width×height transcript area: the logo (or, when it does
// not fit, a one-line title), a tagline, key hints, and notes, centred.
func (m *tuiModel) splash(width, height int) string {
	var parts []string
	if width >= lipgloss.Width(logo[0])+4 && height >= len(logo)+6 {
		parts = append(parts, renderLogo(), "")
	} else {
		parts = append(parts, tuiBrandStyle.Render("◆ larp"))
	}
	parts = append(parts, tuiStatusStyle.Render(truncate("a coding agent for your terminal", width)), "")
	// As many key hints as fit, in order of use.
	hints := [][2]string{{"/help", "commands"}, {"/model", "models"}, {"⇧tab", "permissions"}, {"/resume", "sessions"}, {"^g", "editor"}}
	for n := len(hints); n > 0; n-- {
		var flat []string
		for _, h := range hints[:n] {
			flat = append(flat, h[0], h[1])
		}
		if line := keyHints(flat...); lipgloss.Width(line) <= width || n == 1 {
			parts = append(parts, line)
			break
		}
	}
	if notes := m.transcript(min(width, splashNoteWidth)); notes != "" {
		// One block, its lines left-aligned: centring them one by one would scatter a wrapped note.
		parts = append(parts, "", lipgloss.NewStyle().Width(lipgloss.Width(notes)).Render(notes))
	}
	block := lipgloss.JoinVertical(lipgloss.Center, parts...)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, block)
}
