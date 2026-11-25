package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestWarningsReachTheStatusBar(t *testing.T) {
	defer verifyNoLeaks(t)
	home, _ := os.UserHomeDir()
	w := NewWarnings(filepath.Join(home, ".larp", "logs", "larp.log"))
	w.Add("skill x: no description") // before the TUI starts, as while the runtime opens
	w.Add("skill x: no description") // again: shown once
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	m.warnings = w
	cmd := m.waitWarnings()
	msg := cmd()
	m.Update(msg)
	if m.status != "⚠ skill x: no description · see ~/.larp/logs/larp.log" {
		t.Errorf("status %q", m.status)
	}
	w.Add("first")
	w.Add("second")
	m.Update(m.waitWarnings()())
	if !strings.HasPrefix(m.status, "⚠ second (+1 more)") {
		t.Errorf("status %q", m.status)
	}
	// The wait ends with the program.
	wait := m.waitWarnings()
	m.close()
	if wait() != nil {
		t.Error("wait did not end with the program")
	}
	if (&tuiModel{}).waitWarnings() != nil {
		t.Error("a model without warnings waits")
	}
	if shortHome("/elsewhere/x") != "/elsewhere/x" {
		t.Error("shortHome outside home")
	}
}
