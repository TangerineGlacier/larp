package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"mvdan.cc/sh/v3/shell"
)

// externalEditorDoneMsg reports that the editor ctrl+g started has exited (TUI-032).
type externalEditorDoneMsg struct {
	path string // the temporary file holding the prompt
	err  error
}

// editorCommand is the editor to write a prompt in: $VISUAL, else $EDITOR, else vi (notepad on
// Windows), split as a shell would ("code --wait").
func editorCommand() ([]string, error) {
	line := os.Getenv("VISUAL")
	if strings.TrimSpace(line) == "" {
		line = os.Getenv("EDITOR")
	}
	if strings.TrimSpace(line) == "" {
		if runtime.GOOS == "windows" {
			return []string{"notepad"}, nil
		}
		return []string{"vi"}, nil
	}
	argv, err := shell.Fields(line, nil)
	if err != nil {
		return nil, fmt.Errorf("cannot read the editor command %q: %w", line, err)
	}
	if len(argv) == 0 {
		return nil, errors.New("the editor command is empty")
	}
	return argv, nil
}

// externalEditorProcess writes the prompt to a temporary file and returns the editor command that
// opens it, and the file.
func (m *tuiModel) externalEditorProcess() (*exec.Cmd, string, error) {
	argv, err := editorCommand()
	if err != nil {
		return nil, "", err
	}
	f, err := os.CreateTemp("", "larp-prompt-*.md")
	if err != nil {
		return nil, "", err
	}
	_, werr := f.WriteString(m.editor.value())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return nil, "", werr
	}
	c := exec.Command(argv[0], append(argv[1:], f.Name())...) //nolint:gosec // the person's own $EDITOR
	c.Dir = m.cwd()
	return c, f.Name(), nil
}

// openExternalEditor suspends the TUI and opens the prompt in the person's editor (ctrl+g,
// /editor); its text comes back into the prompt when the editor exits.
func (m *tuiModel) openExternalEditor() tea.Cmd {
	c, path, err := m.externalEditorProcess()
	if err != nil {
		m.fail("editor: " + err.Error())
		return nil
	}
	m.status = "editing the prompt in " + c.Args[0]
	return tea.ExecProcess(c, func(err error) tea.Msg { return externalEditorDoneMsg{path: path, err: err} })
}

// externalEditorDone puts the edited text in the prompt, unless the editor failed.
func (m *tuiModel) externalEditorDone(msg externalEditorDoneMsg) {
	defer func() { _ = os.Remove(msg.path) }()
	if msg.err != nil {
		m.fail("editor: " + msg.err.Error() + "; the prompt is unchanged")
		return
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.fail("editor: " + err.Error() + "; the prompt is unchanged")
		return
	}
	text := strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	m.editor.setValue(text)
	m.status = "prompt from the editor: enter sends it"
}

func (m *tuiModel) cmdEditor(string) tea.Cmd { return m.openExternalEditor() }
