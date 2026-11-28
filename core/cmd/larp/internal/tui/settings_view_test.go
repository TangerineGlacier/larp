package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
)

// settingsTUI is a TUI on a runtime whose home holds settings.json with content.
func settingsTUI(t *testing.T, content string) (*tuiModel, string) {
	t.Helper()
	t.Setenv("LARP_THEME", "")
	t.Cleanup(func() { themeSetting = ""; setTheme(true) })
	home := t.TempDir()
	if content != "" {
		if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), Provider: larptest.NewMockProvider(),
		NoSession: true, Interactive: true, PermissionMode: string(permission.ModeAsk),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	t.Cleanup(m.close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m, home
}

// row moves the cursor to the row labelled label.
func row(t *testing.T, m *tuiModel, label string) {
	t.Helper()
	for i, r := range m.settings.rows {
		if r.label == label {
			m.settings.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", label)
}

func loadSettings(t *testing.T, home string) settings.Settings {
	t.Helper()
	st, err := settings.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSettingsViewShowsValuesAndSources(t *testing.T) {
	m, _ := settingsTUI(t, `{"maxOutputTokens": 16384, "tui": {"showThinking": false}}`)
	if !m.hideThinking {
		t.Error("tui.showThinking false was not applied at start")
	}
	submit(m, "/settings")
	if m.settings == nil {
		t.Fatal("/settings did not open")
	}
	view := plain(m.View().Content)
	for _, want := range []string{"Model", "Permissions", "Context", "Display", "Max output tokens", "16384  settings.json", "Show thinking", "off  settings.json", "Compaction", "on  default"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Ask anything") {
		t.Error("the editor shows under the settings")
	}
	m.Update(press("esc"))
	if m.settings != nil {
		t.Error("esc did not close")
	}
}

func TestSettingsViewEdits(t *testing.T) {
	m, home := settingsTUI(t, `{"myOwnKey": "keep me"}`)
	submit(m, "/settings")

	// A list: ←→ choose, esc cancels, enter saves and applies now.
	row(t, m, "Thinking level")
	m.Update(press("enter"))
	m.Update(press("left"))
	m.Update(press("esc"))
	if loadSettings(t, home).DefaultThinkingLevel != "" {
		t.Fatal("esc saved")
	}
	m.Update(press("enter"))
	m.Update(press("left")) // medium → low
	m.Update(press("enter"))
	if st := loadSettings(t, home); st.DefaultThinkingLevel != contract.ThinkingLow || m.agent.Thinking() != contract.ThinkingLow || !strings.Contains(m.status, "applied now") {
		t.Errorf("thinking: file %q, agent %q, status %q", st.DefaultThinkingLevel, m.agent.Thinking(), m.status)
	}
	row(t, m, "Permission mode")
	m.Update(press("enter"))
	m.Update(press("right")) // ask → auto
	m.Update(press("right")) // → off
	m.Update(press("enter"))
	if m.rt.PermissionMode() != permission.ModeOff || loadSettings(t, home).PermissionConfig().Mode != permission.ModeOff {
		t.Errorf("permission mode %s", m.rt.PermissionMode())
	}

	// A number: typed and saved; emptied removes it; not a number is refused, visibly.
	row(t, m, "Max output tokens")
	m.Update(press("enter"))
	typeText(m, "9000")
	m.Update(press("enter"))
	if st := loadSettings(t, home); st.MaxOutputTokens != 9000 || !strings.Contains(m.status, "applies to new sessions") {
		t.Errorf("max output %d, status %q", st.MaxOutputTokens, m.status)
	}
	m.Update(press("enter"))
	m.settings.input.SetValue("")
	m.Update(press("enter"))
	if loadSettings(t, home).MaxOutputTokens != 0 {
		t.Error("emptying did not remove it")
	}
	m.Update(press("enter"))
	m.settings.input.SetValue("lots")
	m.Update(press("enter"))
	if !strings.Contains(plain(m.transcript(120)), "is not a whole number") {
		t.Error("a bad number left no note")
	}

	// A switch flips and saves at once.
	row(t, m, "Expand tool output")
	m.Update(press("enter"))
	if !m.expandOutput || loadSettings(t, home).TUISettings().ExpandOutput == nil {
		t.Error("expand output did not switch on")
	}
	row(t, m, "Show thinking")
	m.Update(press("enter"))
	if !m.hideThinking {
		t.Error("show thinking did not switch off")
	}

	// The theme: light switches now; auto asks the terminal.
	row(t, m, "Theme")
	m.Update(press("enter"))
	m.Update(press("right")) // auto → light
	m.Update(press("enter"))
	if theme.dark || themeSetting != "light" {
		t.Error("theme light was not applied")
	}
	m.Update(press("enter"))
	m.Update(press("left")) // light → auto
	_, cmd := m.Update(press("enter"))
	if cmd == nil || themeSetting != "auto" {
		t.Error("auto did not ask the terminal for its background")
	}

	data, _ := os.ReadFile(filepath.Join(home, settings.FileName))
	if !strings.Contains(string(data), "keep me") {
		t.Error("an unknown field was dropped")
	}

	// The default model opens the model picker.
	row(t, m, "Default model")
	m.Update(press("enter"))
	if m.settings != nil || m.picker == nil || m.picker.kind != pickModel {
		t.Error("default model did not open the picker")
	}
	m.Update(press("esc"))

	// A settings file broken on disk is not overwritten, and the failure shows.
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	submit(m, "/settings")
	row(t, m, "Compaction")
	m.Update(press("enter"))
	if data, _ := os.ReadFile(filepath.Join(home, settings.FileName)); string(data) != "{broken" || !strings.Contains(plain(m.transcript(120)), "⚠") {
		t.Errorf("broken file: %q", data)
	}
}

func TestSettingsRefusedWhileRunning(t *testing.T) {
	m, _ := settingsTUI(t, "")
	m.running = true
	submit(m, "/settings")
	if m.settings != nil || !strings.Contains(m.status, "once the agent is idle") {
		t.Errorf("opened while running: %q", m.status)
	}
	m.running = false
}

func TestThemeFromSettings(t *testing.T) {
	m, _ := settingsTUI(t, `{"tui": {"theme": "light"}}`)
	if theme.dark || themeSetting != "light" {
		t.Error("tui.theme light was not applied at start")
	}
	if m.applyBackground(true) || theme.dark {
		t.Error("a dark terminal overrode tui.theme light")
	}
}

// TestSettingsViewTurnLimits: Max turns applies to this session at once; Subagent max turns is
// saved and read as each subagent starts; emptying Max turns restores the default.
func TestSettingsViewTurnLimits(t *testing.T) {
	m, home := settingsTUI(t, "")
	submit(m, "/settings")
	if view := plain(m.View().Content); !strings.Contains(view, "Agents") || !strings.Contains(view, "50  default") || !strings.Contains(view, "30  default") {
		t.Errorf("turn limit rows:\n%s", view)
	}
	row(t, m, "Max turns")
	m.Update(press("enter"))
	m.settings.input.SetValue("120")
	m.Update(press("enter"))
	if st := loadSettings(t, home); st.MaxTurns != 120 || m.agent.MaxTurns() != 120 || !strings.Contains(m.status, "applied now") {
		t.Errorf("max turns: file %d, agent %d, status %q", st.MaxTurns, m.agent.MaxTurns(), m.status)
	}
	m.Update(press("enter"))
	m.settings.input.SetValue("")
	m.Update(press("enter"))
	if st := loadSettings(t, home); st.MaxTurns != 0 || m.agent.MaxTurns() != agent.DefaultMaxTurns {
		t.Errorf("emptied: file %d, agent %d", st.MaxTurns, m.agent.MaxTurns())
	}
	row(t, m, "Subagent max turns")
	m.Update(press("enter"))
	m.settings.input.SetValue("12")
	m.Update(press("enter"))
	if st := m.rt.Settings(); st.SubagentMaxTurns != 12 || !strings.Contains(m.status, "applied now") {
		t.Errorf("subagent max turns %d, status %q", st.SubagentMaxTurns, m.status)
	}
}
