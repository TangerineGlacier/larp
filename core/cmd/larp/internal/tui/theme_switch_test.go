package tui

import (
	"context"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

// hexOf writes a colour as "#RRGGBB".
func hexOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return strings.ToUpper("#" + hex2(r>>8) + hex2(g>>8) + hex2(b>>8))
}

func hex2(v uint32) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4&0xf], digits[v&0xf]})
}

func TestLightTerminalSwitchesTheTheme(t *testing.T) {
	t.Setenv("LARP_THEME", "")
	t.Cleanup(func() { setTheme(true) })
	setTheme(true)
	rt := newRuntime(t, larptest.NewMockProvider(larptest.Turn().Text("Use `go test`:\n\n```go\nfmt.Println(1)\n```").Build()), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	submit(m, "hi")
	drainRun(t, m)
	darkView := m.View().Content

	// The terminal says its background is light: the Latte palette, everything re-rendered.
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{0xEF, 0xF1, 0xF5, 0xFF}})
	if theme.dark || hexOf(colAccent) != lightPalette.accent || theme.chroma != "catppuccin-latte" || theme.glamour != "light" {
		t.Fatalf("not light: %+v %s", theme, hexOf(colAccent))
	}
	lightView := m.View().Content
	if lightView == darkView || plain(lightView) != plain(darkView) {
		t.Error("the light view should differ in colour only")
	}
	for _, b := range m.blocks {
		if b.width != 0 && b.width != 100 {
			t.Errorf("a block kept an old rendering: width %d", b.width)
		}
	}
	// Dark again; the same background twice changes nothing.
	if !m.applyBackground(true) || m.applyBackground(true) || !theme.dark {
		t.Error("switching back to dark")
	}
}

func TestThemeForcedByEnvironment(t *testing.T) {
	t.Cleanup(func() { setTheme(true) })
	t.Setenv("LARP_THEME", "light")
	if dark, forced := forcedTheme(); dark || !forced {
		t.Errorf("LARP_THEME=light: dark %v forced %v", dark, forced)
	}
	setTheme(false)
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	if m.applyBackground(true) || theme.dark {
		t.Error("a detected dark background overrode LARP_THEME=light")
	}
	t.Setenv("LARP_THEME", "DARK")
	if dark, forced := forcedTheme(); !dark || !forced {
		t.Error("LARP_THEME=DARK")
	}
	t.Setenv("LARP_THEME", "neon")
	if _, forced := forcedTheme(); forced {
		t.Error("an unknown LARP_THEME is not a choice")
	}
	// The logo follows the palette.
	setTheme(false)
	if !strings.Contains(renderLogo(), "136;57;239") { // Latte mauve #8839EF
		t.Error("the light logo does not start in Latte mauve")
	}
	setTheme(true)
	if !strings.Contains(renderLogo(), "203;166;247") { // Mocha mauve #CBA6F7
		t.Error("the dark logo does not start in Mocha mauve")
	}
}
