package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// Warnings carries the engine's warnings to the TUI (TUI-007). While the TUI runs, logs go to a
// file instead of the terminal it draws on; each distinct warning also shows once in the status
// bar, with the file's path. Warnings logged before the TUI starts (while the runtime opens) wait
// in it until then.
type Warnings struct {
	// Path is the log file the status bar points at.
	Path string

	mu      sync.Mutex
	seen    map[string]bool
	pending []string
	ready   chan struct{}
}

// NewWarnings returns an empty Warnings for the log file at path.
func NewWarnings(path string) *Warnings {
	return &Warnings{Path: path, seen: map[string]bool{}, ready: make(chan struct{}, 1)}
}

// Add queues a warning for the status bar; one seen before is dropped. It never blocks.
func (w *Warnings) Add(msg string) {
	w.mu.Lock()
	if w.seen[msg] {
		w.mu.Unlock()
		return
	}
	w.seen[msg] = true
	w.pending = append(w.pending, msg)
	w.mu.Unlock()
	select {
	case w.ready <- struct{}{}:
	default:
	}
}

func (w *Warnings) drain() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.pending
	w.pending = nil
	return out
}

// warningsMsg delivers queued warnings.
type warningsMsg []string

// waitWarnings waits for the next warnings, until the program ends.
func (m *tuiModel) waitWarnings() tea.Cmd {
	w, done := m.warnings, m.done
	if w == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case <-w.ready:
			return warningsMsg(w.drain())
		case <-done:
			return nil
		}
	}
}

// showWarnings puts the latest warning in the status bar.
func (m *tuiModel) showWarnings(msgs []string) {
	if len(msgs) == 0 {
		return
	}
	m.status = "⚠ " + oneLine(msgs[len(msgs)-1])
	if len(msgs) > 1 {
		m.status += fmt.Sprintf(" (+%d more)", len(msgs)-1)
	}
	if m.warnings.Path != "" {
		m.status += " · see " + shortHome(m.warnings.Path)
	}
}

// shortHome writes a path under the home directory as "~/…".
func shortHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(path, home+string(os.PathSeparator)) {
		return "~" + filepath.ToSlash(strings.TrimPrefix(path, home))
	}
	return path
}
