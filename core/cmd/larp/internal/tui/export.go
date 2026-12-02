package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/session/export"
)

// exportCopiedMsg reports /export clipboard's copy.
type exportCopiedMsg struct {
	lines int
	err   error
}

// cmdExport writes the conversation as Markdown (TUI-030): to a file in the working directory, to
// args (a directory or a file), or with "clipboard" to the clipboard. It never overwrites a file
// without asking.
func (m *tuiModel) cmdExport(args string) tea.Cmd {
	msgs := m.agent.Messages()
	if !hasConversation(msgs) {
		m.fail("nothing to export yet")
		return nil
	}
	now := time.Now()
	text := export.Markdown(m.exportHeader(msgs, now), msgs)
	if m.limitNote != "" && m.limitAt == len(msgs) {
		// The run ended at the turn limit: without this the log ends on an empty reply, as if the
		// model gave up.
		text += "\n---\n\n> **Turn limit.** " + m.limitNote + "\n"
	}
	if strings.EqualFold(args, "clipboard") {
		copyFn := m.copyFn
		lines := strings.Count(text, "\n")
		return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
			var err error
			if copyFn != nil {
				err = copyFn(text)
			}
			return exportCopiedMsg{lines: lines, err: err}
		})
	}
	path, err := m.exportPath(args, msgs, now)
	if err != nil {
		m.appendError("export", err.Error())
		return nil
	}
	write := func() {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			m.appendError("export", err.Error())
		} else {
			m.appendInfo("Exported the conversation to " + path)
		}
		m.refresh()
	}
	if _, err := os.Stat(path); err == nil {
		m.confirm = &confirm{question: fmt.Sprintf("%s exists. Overwrite it?", path), yes: write}
		m.layout()
		return nil
	}
	write()
	return nil
}

// exportPath is where /export writes: args as a file, or in args as a directory, relative to the
// working directory; without args, the working directory. The file name is the session's name
// (or first words) and the time.
func (m *tuiModel) exportPath(args string, msgs contract.Messages, now time.Time) (string, error) {
	name := fmt.Sprintf("larp-%s-%s.md", slug(m.exportTitle(msgs)), now.Format("20060102-1504"))
	if args == "" {
		return filepath.Join(m.cwd(), name), nil
	}
	if args == "~" || strings.HasPrefix(args, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			args = filepath.Join(home, strings.TrimPrefix(args[1:], "/"))
		}
	}
	path := args
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.cwd(), path)
	}
	st, err := os.Stat(path)
	switch {
	case err == nil && st.IsDir():
		return filepath.Join(path, name), nil
	case err == nil, errors.Is(err, fs.ErrNotExist):
		if dir, derr := os.Stat(filepath.Dir(path)); derr != nil || !dir.IsDir() {
			return "", fmt.Errorf("no directory %s", filepath.Dir(path))
		}
		return path, nil
	}
	return "", err
}

func (m *tuiModel) exportHeader(msgs contract.Messages, now time.Time) export.Header {
	info := m.agent.Provider().Info()
	return export.Header{
		Title: m.exportTitle(msgs), SessionID: m.rt.Session().Header().ID,
		Model: info.Provider + "/" + info.ID, CWD: m.cwd(), Time: now,
	}
}

// exportTitle is the session's name, else its first user message's first words.
func (m *tuiModel) exportTitle(msgs contract.Messages) string {
	if name := m.rt.SessionName(); name != "" {
		return name
	}
	for _, msg := range msgs {
		if u, ok := msg.(*contract.UserMessage); ok {
			if t := strings.Fields(u.Content.Text()); len(t) > 0 {
				return strings.Join(t[:min(len(t), 8)], " ")
			}
		}
	}
	return "session"
}

// hasConversation reports whether msgs hold anything said (not only system messages).
func hasConversation(msgs contract.Messages) bool {
	for _, msg := range msgs {
		switch msg.(type) {
		case *contract.UserMessage, *contract.AssistantMessage, *contract.BashExecutionMessage, *contract.CompactionSummaryMessage:
			return true
		}
	}
	return false
}

var slugRun = regexp.MustCompile(`[^a-z0-9]+`)

// slug makes s a short file-name part: lower case letters and digits joined by dashes.
func slug(s string) string {
	s = strings.Trim(slugRun.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		cut := s[:40]
		if s[40] != '-' { // do not end in the middle of a word
			if i := strings.LastIndex(cut, "-"); i > 0 {
				cut = cut[:i]
			}
		}
		s = strings.TrimRight(cut, "-")
	}
	if s == "" {
		return "session"
	}
	return s
}
