package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// editorMaxRows is how tall the prompt editor grows before it scrolls.
const editorMaxRows = 8

// completionRows caps the completion menu.
const completionRows = 6

// editor is the prompt editor: a multi-line text area with prompt history and slash-command
// completion (TUI-008).
type editor struct {
	ta textarea.Model

	history []string // sent prompts, oldest first
	histAt  int      // index into history while browsing; len(history) means the draft
	draft   string   // what was typed before browsing started

	menu      []completion // completions for what is typed, if any
	menuSel   int
	mentionAt int // where the "@" of the mention being completed starts in the text, when the menu is of mentions

	images []*attachment // pasted images, sent with the next message
}

// completion is one entry of the completion menu.
type completion struct {
	text   string // what is inserted, without the leading "/"
	args   string // the command's arguments, for the menu
	help   string
	direct bool   // runs as soon as it is chosen (it takes no arguments)
	arg    bool   // a command's argument ("model anthropic/…"), matched anywhere in the argument
	group  string // the command's section, shown in the menu
	// mention marks a path for an @mention (text is the path, a directory's ending in "/").
	mention bool
}

func newEditor() *editor {
	ta := textarea.New()
	ta.Placeholder = "Ask anything · / for commands · shift+enter for a new line · ctrl+v pastes an image"
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = editorMaxRows
	ta.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "❯ "
		}
		return "  "
	})
	// enter sends, so a new line is shift+enter, or ctrl+j where the terminal cannot tell
	// shift+enter apart; alt+enter queues a follow-up while the agent works (see Update).
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "ctrl+j"))
	e := &editor{ta: ta}
	e.restyle()
	e.ta.Focus()
	return e
}

// restyle applies the current theme (TUI-016).
func (e *editor) restyle() {
	st := e.ta.Styles()
	st.Focused.Prompt = tuiBrandStyle
	st.Focused.Placeholder = tuiFaintStyle
	st.Focused.CursorLine = lipgloss.NewStyle()
	st.Blurred.Prompt = tuiFaintStyle
	st.Blurred.CursorLine = lipgloss.NewStyle()
	st.Cursor.Color = colAccent
	e.ta.SetStyles(st)
}

func (e *editor) value() string { return e.ta.Value() }

func (e *editor) setValue(s string) {
	e.ta.SetValue(s)
	e.ta.MoveToEnd()
}

func (e *editor) setWidth(w int) { e.ta.SetWidth(max(w-4, 10)) } // the frame's border and padding

// remember adds a sent prompt to the history and resets browsing.
func (e *editor) remember(text string) {
	if n := len(e.history); n == 0 || e.history[n-1] != text {
		e.history = append(e.history, text)
	}
	e.histAt, e.draft = len(e.history), ""
}

// browse moves through the history: d is -1 (older) or +1 (newer). It reports whether it moved.
func (e *editor) browse(d int) bool {
	at := e.histAt + d
	if at < 0 || at > len(e.history) {
		return false
	}
	if e.histAt == len(e.history) {
		e.draft = e.value()
	}
	e.histAt = at
	if at == len(e.history) {
		e.setValue(e.draft)
	} else {
		e.setValue(e.history[at])
	}
	return true
}

// onFirstLine and onLastLine say whether up and down should browse the history instead of moving
// the cursor.
func (e *editor) onFirstLine() bool { return e.ta.Line() == 0 && e.ta.LineInfo().RowOffset == 0 }

func (e *editor) onLastLine() bool {
	li := e.ta.LineInfo()
	return e.ta.Line() == e.ta.LineCount()-1 && li.RowOffset == li.Height-1
}

// complete recomputes the completion menu from what is typed: a "/" and a command name, before any
// space.
func (e *editor) complete(cands []completion) {
	v := e.value()
	e.menu = nil
	if !strings.HasPrefix(v, "/") || strings.Contains(v, "\n") {
		return
	}
	typed := strings.ToLower(v[1:])
	name, partial, hasArg := strings.Cut(typed, " ")
	if hasArg && strings.Contains(partial, " ") {
		return // past the first argument
	}
	var starts, contains []completion
	for _, c := range cands {
		switch {
		case !hasArg && !c.arg:
			if strings.HasPrefix(c.text, typed) && c.text != typed {
				starts = append(starts, c)
			}
		case hasArg && c.arg:
			cname, value, _ := strings.Cut(c.text, " ")
			lv := strings.ToLower(value)
			switch {
			case cname != name || lv == partial:
			case strings.HasPrefix(lv, partial):
				starts = append(starts, c)
			case strings.Contains(lv, partial):
				contains = append(contains, c)
			}
		}
	}
	starts = append(starts, contains...) // what begins with the typed text first
	e.menu = starts
	e.menuSel = min(e.menuSel, max(len(e.menu)-1, 0))
}

// moveMenu moves the menu selection, wrapping around.
func (e *editor) moveMenu(d int) {
	if n := len(e.menu); n > 0 {
		e.menuSel = (e.menuSel + d + n) % n
	}
}

// accept puts the selected completion in the editor. It returns the completion, and whether it
// should run now.
func (e *editor) accept() (completion, bool) {
	c := e.menu[e.menuSel]
	e.menu, e.menuSel = nil, 0
	if c.mention {
		v := e.value()[:e.mentionAt] + "@" + c.text
		if !strings.HasSuffix(c.text, "/") {
			v += " " // a file is done; a directory goes on to its entries
		}
		e.setValue(v)
		return c, false
	}
	if c.direct && c.args == "" {
		e.setValue("/" + c.text)
		return c, true
	}
	if c.direct {
		e.setValue("/" + c.text + " ") // optional arguments: room for them, but enter runs it as is
		return c, true
	}
	e.setValue("/" + c.text + " ")
	return c, false
}

// menuView renders the completion menu, or "" when it is closed.
func (e *editor) menuView(width int) string {
	if len(e.menu) == 0 {
		return ""
	}
	top := max(0, min(e.menuSel-completionRows+1, len(e.menu)-completionRows))
	end := min(top+completionRows, len(e.menu))
	var rows []string
	for i := top; i < end; i++ {
		c := e.menu[i]
		name := "/" + c.text
		if c.mention {
			name = "@" + c.text
		}
		if c.args != "" {
			name += " " + c.args
		}
		cursor, style := "  ", tuiStatusStyle
		if i == e.menuSel {
			cursor, style = tuiBrandStyle.Render("❯ "), lipgloss.NewStyle().Bold(true)
		}
		line := " " + cursor + style.Render(name)
		help := c.help
		if c.group != "" {
			help = c.group + " · " + help
		}
		if room := width - lipgloss.Width(line) - 3; help != "" && room > 8 {
			line += "  " + tuiFaintStyle.Render(truncate(help, room))
		}
		rows = append(rows, line)
	}
	if len(e.menu) > end-top {
		rows = append(rows, tuiFaintStyle.Render("   "+plural(len(e.menu), "match")+" · tab completes"))
	}
	return strings.Join(rows, "\n")
}

// completions are the slash commands and skills the menu offers.
func (m *tuiModel) completions() []completion {
	if name, _, ok := strings.Cut(strings.TrimPrefix(m.editor.value(), "/"), " "); ok && strings.HasPrefix(m.editor.value(), "/") {
		return m.argCompletions(name) // after "/name ": its arguments
	}
	var out []completion
	for _, c := range commands {
		if c.group == "" {
			continue // aliases such as /exit
		}
		out = append(out, completion{text: c.name, args: c.args, help: c.help, group: c.group, direct: c.args == "" || strings.HasPrefix(c.args, "[")})
	}
	for _, s := range m.rt.Skills() {
		out = append(out, completion{text: "skill:" + s.Name, args: "[args]", help: s.Description})
	}
	return out
}

// editorKey handles a key press for the editor: sending, follow-ups, history, completion and
// editing. It returns nil and false for keys it leaves to the caller.
func (m *tuiModel) editorKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	m.rt.UserActive() // typing: keep the prompt cache warm (CORE-115)
	e := m.editor
	switch msg.String() {
	case "tab":
		// tab only completes; enter runs.
		if len(e.menu) > 0 {
			e.accept()
			m.completeMentions()
		}
		return nil, true
	case "enter":
		if len(e.menu) > 0 {
			if _, now := e.accept(); !now {
				m.completeMentions() // into a directory: its entries
				return nil, true
			}
		}
		return m.handleSubmit(), true
	case "alt+enter":
		if m.running {
			return m.queueFollowUp(), true
		}
		e.ta.InsertString("\n")
		return nil, true
	case "ctrl+v", "super+v":
		return readClipboardImage(true), true
	case "backspace":
		if e.value() == "" && len(e.images) > 0 {
			e.images = e.images[:len(e.images)-1]
			m.status = fmt.Sprintf("removed an image (%d left)", len(e.images))
			return nil, true
		}
	case "esc":
		if len(e.menu) > 0 {
			e.menu = nil
			return nil, true
		}
		return nil, false
	case "up", "ctrl+p":
		switch {
		case len(e.menu) > 0:
			e.moveMenu(-1)
			return nil, true
		case e.onFirstLine() && e.browse(-1):
			e.menu = nil
			return nil, true
		}
	case "down", "ctrl+n":
		switch {
		case len(e.menu) > 0:
			e.moveMenu(1)
			return nil, true
		case e.onLastLine() && e.browse(1):
			e.menu = nil
			return nil, true
		}
	}
	var cmd tea.Cmd
	before := e.value()
	e.ta, cmd = e.ta.Update(msg)
	if e.value() != before {
		e.complete(m.completions())
		m.completeMentions()
	}
	return cmd, true
}

// completeMentions opens the menu of paths while the last word typed is an @mention, in a message that
// is not a slash command.
func (m *tuiModel) completeMentions() {
	e := m.editor
	v := e.value()
	i := mentionStart(v)
	if i < 0 || strings.HasPrefix(v, "/") {
		return
	}
	menu := m.mentionCompletions(v[i+1:])
	if len(menu) == 0 {
		return
	}
	if v[i+1:] != "" && len(menu) == 1 && menu[0].text == v[i+1:] {
		return // typed in full
	}
	e.menu, e.mentionAt = menu, i
	e.menuSel = min(e.menuSel, len(menu)-1)
}

func plural(n int, word string) string {
	switch {
	case n == 1:
		return "1 " + word
	case strings.HasSuffix(word, "ch"):
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
