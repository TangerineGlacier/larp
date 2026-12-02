package tui

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Selecting text with the mouse (ISSUES.md #5). The TUI captures the mouse so the wheel can scroll the
// transcript, which takes the terminal's own selection away. This puts one back inside the app, where it
// can scroll: drag over the transcript to select, and the selection is copied when the button is let go;
// a double click selects a word, a triple click a line. The wheel scrolls while selecting, and the edge of
// the transcript scrolls it when the drag reaches it. The selection is held as transcript lines, so it
// stays on its text when the transcript grows or scrolls.

// selection is a range of the transcript, from where the button went down (anchor) to where it is (cur),
// in transcript lines and screen columns.
type selection struct {
	anchorLine, anchorCol int
	curLine, curCol       int
	dragging              bool
}

// span is the selection as start and end positions in reading order, the end column inclusive.
func (s selection) span() (l0, c0, l1, c1 int) {
	l0, c0, l1, c1 = s.anchorLine, s.anchorCol, s.curLine, s.curCol
	if l1 < l0 || (l1 == l0 && c1 < c0) {
		l0, c0, l1, c1 = l1, c1, l0, c0
	}
	return
}

func (s selection) empty() bool { return s.anchorLine == s.curLine && s.anchorCol == s.curCol }

// multiClickGap is how close two clicks must be in time and place to count as a double or triple click.
const multiClickGap = 450 * time.Millisecond

// clickState remembers the last click, to count double and triple clicks.
type clickState struct {
	at        time.Time
	line, col int
	count     int
}

// selectionCopiedMsg reports a selection's copy.
type selectionCopiedMsg struct {
	chars int
	err   error
}

// transcriptRow turns a mouse position into a transcript line and column, ok false outside the
// transcript (the header, the input, the dialogs) or when something else fills its place.
func (m *tuiModel) transcriptRow(x, y int) (line, col int, ok bool) {
	if len(m.dialogs) > 0 || m.picker != nil || m.settings != nil || m.viewing != nil {
		return 0, 0, false
	}
	row := y - 1 // the header is row 0
	if row < 0 || row >= m.view.Height() {
		return 0, 0, false
	}
	line = m.view.YOffset() + row
	if line >= m.view.TotalLineCount() {
		return 0, 0, false
	}
	return line, max(x, 0), true
}

// mouseSelect handles a click, drag or release over the transcript. It returns the command that copies a
// finished selection, and whether it took the message.
func (m *tuiModel) mouseSelect(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return nil, false
		}
		line, col, ok := m.transcriptRow(mouse.X, mouse.Y)
		if !ok {
			m.sel = nil
			return nil, false
		}
		now := time.Now()
		if m.click.count > 0 && now.Sub(m.click.at) < multiClickGap && m.click.line == line && absInt(m.click.col-col) <= 2 {
			m.click.count++
		} else {
			m.click.count = 1
		}
		m.click.at, m.click.line, m.click.col = now, line, col
		switch m.click.count {
		case 2:
			a, b := m.wordAt(line, col)
			m.sel = &selection{anchorLine: line, anchorCol: a, curLine: line, curCol: b}
			return m.copySelection(), true
		case 3:
			m.sel = &selection{anchorLine: line, anchorCol: 0, curLine: line, curCol: max(m.view.width-1, 0)}
			m.click.count = 0
			return m.copySelection(), true
		}
		m.sel = &selection{anchorLine: line, anchorCol: col, curLine: line, curCol: col, dragging: true}
		return nil, true
	case tea.MouseMotionMsg:
		if m.sel == nil || !m.sel.dragging {
			return nil, false
		}
		mouse := msg.Mouse()
		// The edge of the transcript scrolls it, so a selection can reach past the screen.
		switch {
		case mouse.Y <= 1:
			m.view.SetYOffset(m.view.YOffset() - 1)
		case mouse.Y >= m.view.Height():
			m.view.SetYOffset(m.view.YOffset() + 1)
		}
		row := min(max(mouse.Y-1, 0), m.view.Height()-1)
		m.sel.curLine = min(m.view.YOffset()+row, max(m.view.TotalLineCount()-1, 0))
		m.sel.curCol = max(mouse.X, 0)
		return nil, true
	case tea.MouseReleaseMsg:
		if m.sel == nil || !m.sel.dragging {
			return nil, false
		}
		m.sel.dragging = false
		if m.sel.empty() { // a click with no drag selects nothing
			m.sel = nil
			return nil, true
		}
		return m.copySelection(), true
	}
	return nil, false
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// wordAt is the columns of the word under col in a transcript line (the run of letters, digits and
// path or identifier characters around it), or just col when it is on a space.
func (m *tuiModel) wordAt(line, col int) (from, to int) {
	if line < 0 || line >= len(m.view.lines) {
		return col, col
	}
	text := []rune(ansi.Strip(m.view.lines[line]))
	// Columns are cells; this treats a rune as a cell, which holds for the text a transcript is made of
	// except wide characters, where a word's edge may be a cell off.
	if col >= len(text) || !wordRune(text[col]) {
		return col, col
	}
	from, to = col, col
	for from > 0 && wordRune(text[from-1]) {
		from--
	}
	for to+1 < len(text) && wordRune(text[to+1]) {
		to++
	}
	return from, to
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./~@:\\", r)
}

// selectedText is what the selection covers, as plain text: whole lines in between, the partial first
// and last, trailing spaces trimmed, and a leading "│ " of larp's notes dropped.
func (m *tuiModel) selectedText() string {
	if m.sel == nil {
		return ""
	}
	l0, c0, l1, c1 := m.sel.span()
	var out []string
	for l := l0; l <= l1 && l < len(m.view.lines); l++ {
		line := m.view.lines[l]
		from, to := 0, ansi.StringWidth(line)
		if l == l0 {
			from = c0
		}
		if l == l1 {
			to = min(c1+1, to)
		}
		text := ""
		if from < to {
			text = ansi.Strip(ansi.Cut(line, from, to))
		}
		if from == 0 {
			text = strings.TrimPrefix(text, "│ ")
		}
		out = append(out, strings.TrimRight(text, " "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n ")
}

// copySelection copies the selection to the clipboard (through the terminal, and the system's own when
// there is one) and says so in the status bar.
func (m *tuiModel) copySelection() tea.Cmd {
	text := m.selectedText()
	if text == "" {
		m.sel = nil
		return nil
	}
	copyFn := m.copyFn
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		var err error
		if copyFn != nil {
			err = copyFn(text)
		}
		return selectionCopiedMsg{chars: len([]rune(text)), err: err}
	})
}

var selectionStyle = lipgloss.NewStyle().Reverse(true)

// highlightSelection draws the selection over the visible rows of the transcript.
func (m *tuiModel) highlightSelection(body string) string {
	if m.sel == nil {
		return body
	}
	l0, c0, l1, c1 := m.sel.span()
	rows := strings.Split(body, "\n")
	for i, row := range rows {
		l := m.view.YOffset() + i
		if l < l0 || l > l1 {
			continue
		}
		width := ansi.StringWidth(row)
		from, to := 0, max(width, 1)
		if l == l0 {
			from = c0
		}
		if l == l1 {
			to = c1 + 1
		}
		to = min(to, max(width, from+1))
		if from >= to {
			continue
		}
		mid := ansi.Strip(ansi.Cut(row, from, to))
		if strings.TrimSpace(mid) == "" && from > 0 && l != l0 {
			continue
		}
		rows[i] = ansi.Cut(row, 0, from) + selectionStyle.Render(mid) + ansi.Cut(row, to, max(width, to))
	}
	return strings.Join(rows, "\n")
}
