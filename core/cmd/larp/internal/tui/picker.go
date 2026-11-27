package tui

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
)

// pickerKind is what a picker chooses.
type pickerKind int

const (
	pickModel pickerKind = iota
	pickProvider
	pickSession
	pickFork
	pickChild          // /children (TUI-023)
	pickJob            // /jobs
	pickRule           // /approvals (TUI-013)
	pickProviders      // /providers (TUI-033)
	pickProviderAction // what to do with one of them
)

// pickItem is one row of a picker.
type pickItem struct {
	value   string // "provider/id" or the provider name
	label   string
	detail  string
	ready   bool // the provider has a key
	current bool
	search  string // lower-case text the filter matches against

	// The model picker's extras (model_picker.go).
	header bool     // a section heading: shown, never selected
	group  string   // the section it belongs to ("Recent", a provider)
	cols   []string // aligned columns, drawn instead of label and detail
	note   string   // the line under the list while it is selected
	hidden bool     // an older or special-purpose model, shown with tab or when nothing else matches
	fuzzy  []string // compact names a filter word may match as a subsequence
	model  *contract.ModelInfo
}

// picker is a filterable list that replaces the transcript while it is open.
type picker struct {
	kind   pickerKind
	title  string
	filter textinput.Model
	all    []pickItem
	shown  []pickItem
	cursor int
	top    int // first shown row
	width  int
	height int

	// The model picker's state (model_picker.go).
	headers  map[string]string // a section's heading text, by group
	showAll  bool              // tab: show hidden models too
	hiddenN  int               // hidden models that match the filter
	fellBack bool              // nothing else matched, so hidden models are shown
	level    contract.ThinkingLevel
	levelSet bool  // ←/→ chose a thinking level
	colW     []int // column widths over the shown rows
}

func newPicker(kind pickerKind, title string, items []pickItem, width, height int) *picker {
	ti := textinput.New()
	ti.Prompt = "filter ❯ "
	ti.Placeholder = "type to filter"
	st := ti.Styles()
	st.Focused.Prompt = tuiBrandStyle
	st.Focused.Placeholder = tuiFaintStyle
	ti.SetStyles(st)
	ti.Focus()
	p := &picker{kind: kind, title: title, filter: ti, all: items, height: height}
	p.setWidth(width)
	for i := range p.all {
		it := &p.all[i]
		it.search = strings.ToLower(it.value + " " + it.label + " " + it.detail)
	}
	p.apply()
	for i, it := range p.shown {
		if it.current && !it.header {
			p.cursor = i
			break
		}
	}
	p.scroll()
	return p
}

func (p *picker) setWidth(w int) {
	if p != nil {
		p.width = w
		p.filter.SetWidth(max(w-12, 10)) // without a width, the placeholder shows one character
	}
}

func (p *picker) setHeight(h int) {
	if p != nil {
		p.height = h
		p.scroll()
	}
}

// rows is how many items fit: the height less the title, the filter and the footer (and, in the
// model picker, the selected model's line and its thinking level).
func (p *picker) rows() int {
	if p.kind == pickModel {
		return max(p.height-6, 1)
	}
	return max(p.height-4, 1)
}

// apply filters the items: every word of the filter must appear. The model picker has its own
// rules (applyModels).
func (p *picker) apply() {
	if p.kind == pickModel {
		p.applyModels()
		return
	}
	words := strings.Fields(strings.ToLower(p.filter.Value()))
	p.shown = p.shown[:0]
	for _, it := range p.all {
		ok := true
		for _, w := range words {
			if !strings.Contains(it.search, w) {
				ok = false
				break
			}
		}
		if ok {
			p.shown = append(p.shown, it)
		}
	}
	p.cursor = min(p.cursor, max(len(p.shown)-1, 0))
	p.scroll()
}

func (p *picker) scroll() {
	n := p.rows()
	if p.cursor < p.top {
		p.top = p.cursor
		if p.top > 0 && p.shown[p.top-1].header {
			p.top-- // keep the selected row's heading in view
		}
	}
	if p.cursor >= p.top+n {
		p.top = p.cursor - n + 1
	}
	p.top = max(min(p.top, len(p.shown)-n), 0)
}

// move moves the selection by d rows, skipping headings. A single step wraps at the ends; a page
// (pgup, pgdown) stops there.
func (p *picker) move(d int) {
	n := len(p.shown)
	if n == 0 || d == 0 {
		return
	}
	if d == 1 || d == -1 {
		at := p.cursor
		for range n {
			at = (at + d + n) % n
			if !p.shown[at].header {
				p.cursor = at
				break
			}
		}
		p.scroll()
		return
	}
	step := 1
	if d < 0 {
		step = -1
	}
	at := min(max(p.cursor+d, 0), n-1)
	for at >= 0 && at < n && p.shown[at].header {
		at += step
	}
	if at >= 0 && at < n {
		p.cursor = at
	}
	p.scroll()
}

// last selects the last row.
func (p *picker) last() {
	for i := len(p.shown) - 1; i >= 0; i-- {
		if !p.shown[i].header {
			p.cursor = i
			break
		}
	}
	p.scroll()
}

// first selects the first row that is not a heading.
func (p *picker) first() {
	p.cursor, p.top = 0, 0
	for i, it := range p.shown {
		if !it.header {
			p.cursor = i
			break
		}
	}
	p.scroll()
}

func (p *picker) selected() (pickItem, bool) {
	if p.cursor < len(p.shown) && !p.shown[p.cursor].header {
		return p.shown[p.cursor], true
	}
	return pickItem{}, false
}

func (p *picker) view() string {
	if p.kind == pickModel {
		return p.modelView()
	}
	out := []string{tuiBrandStyle.Render(" " + p.title), " " + p.filter.View()}
	n := p.rows()
	end := min(p.top+n, len(p.shown))
	for i := p.top; i < end; i++ {
		out = append(out, p.renderRow(p.shown[i], i == p.cursor))
	}
	if len(p.shown) == 0 {
		hint := "no match"
		if p.kind == pickModel && strings.Contains(p.filter.Value(), "/") {
			hint = fmt.Sprintf("no match: enter uses %q as typed (e.g. an Ollama model)", strings.TrimSpace(p.filter.Value()))
		}
		out = append(out, tuiFaintStyle.Render("   "+hint))
	}
	for len(out) < p.height-1 {
		out = append(out, "")
	}
	footer := fmt.Sprintf(" %d of %d", len(p.shown), len(p.all))
	if p.kind == pickModel {
		footer += " · dim: no API key yet (enter asks for one) · /login adds a provider"
	}
	out = append(out, tuiFaintStyle.Render(truncate(footer, p.width-1)))
	return strings.Join(out, "\n")
}

func (p *picker) renderRow(it pickItem, selected bool) string {
	mark := "  "
	if it.current {
		mark = tuiOkStyle.Render("● ")
	}
	cursor := "  "
	if selected {
		cursor = tuiBrandStyle.Render("❯ ")
	}
	labelStyle := lipgloss.NewStyle()
	if !it.ready {
		labelStyle = tuiFaintStyle
	}
	if selected {
		labelStyle = labelStyle.Bold(true)
	}
	label := labelStyle.Render(it.label)
	room := p.width - lipgloss.Width(label) - 7
	return " " + cursor + mark + label + "  " + tuiStatusStyle.Render(truncate(it.detail, room))
}

// openProviderPicker opens the provider list for /login.
func (m *tuiModel) openProviderPicker() {
	var items []pickItem
	for _, p := range m.rt.Providers() {
		var detail string
		switch p.Source {
		case app.KeyStored:
			detail = "key stored in auth.json"
		case app.KeyEnv:
			detail = "key from $" + p.EnvVar
		case app.KeyLocal:
			detail = "local server, no key needed"
		default:
			detail = "no key · $" + p.EnvVar
		}
		if p.Models > 0 {
			detail += fmt.Sprintf(" · %d models", p.Models)
		}
		items = append(items, pickItem{value: p.Name, label: p.Name, detail: detail, ready: p.Ready()})
	}
	m.picker = newPicker(pickProvider, "Add an API key", items, m.width, m.view.Height())
	m.layout()
}

func (m *tuiModel) closePicker() {
	m.picker = nil
	m.layout()
	m.refresh()
}

func (m *tuiModel) pickerKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.picker
	switch msg.String() {
	case "esc":
		m.closePicker()
		return nil
	case "up", "ctrl+p":
		p.move(-1)
		return nil
	case "down", "ctrl+n":
		p.move(1)
		return nil
	case "pgup":
		p.move(-p.rows())
		return nil
	case "pgdown":
		p.move(p.rows())
		return nil
	case "home":
		p.first()
		return nil
	case "end":
		p.last()
		return nil
	case "ctrl+x":
		if it, ok := p.selected(); ok && p.kind == pickJob {
			id, _ := strconv.Atoi(it.value)
			m.closePicker()
			m.askKillJob(id)
		}
		return nil
	case "tab":
		if p.kind == pickModel {
			p.showAll = !p.showAll
			p.apply()
		}
		return nil
	case "left", "right":
		if p.kind == pickModel {
			p.stepThinking(map[string]int{"left": -1, "right": 1}[msg.String()])
			return nil
		}
	case "enter":
		it, ok := p.selected()
		typed := strings.TrimSpace(p.filter.Value())
		kind := p.kind
		if kind == pickModel && ok {
			it.value = p.chosenRef(it)
		}
		m.closePicker()
		var cmd tea.Cmd
		switch {
		case kind == pickProvider && ok:
			m.openKeyEntry(it.value, "")
		case kind == pickModel && ok:
			m.switchModel(it.value)
		case kind == pickModel && typed != "":
			m.switchModel(typed)
		case kind == pickSession && ok:
			cmd = m.resume(it.value)
		case kind == pickFork && ok:
			cmd = m.fork(it.value)
		case kind == pickChild && ok:
			m.openChild(it.value, it.label)
		case kind == pickRule && ok:
			m.chooseRule(it.value)
		case kind == pickJob && ok:
			id, _ := strconv.Atoi(it.value)
			m.openJob(id)
		case kind == pickProviders && ok && it.value == "+add":
			m.openProviderForm("", stepName)
		case kind == pickProviders && ok:
			m.openProviderActions(it.value)
		case kind == pickProviderAction && ok:
			cmd = m.providerAction(it.value)
		}
		m.refresh()
		return cmd
	}
	return m.pickerInput(msg)
}

// pickerInput gives the filter a key press or a paste, and filters the list again if it changed.
func (m *tuiModel) pickerInput(msg tea.Msg) tea.Cmd {
	p := m.picker
	var cmd tea.Cmd
	before := p.filter.Value()
	p.filter, cmd = p.filter.Update(msg)
	if p.filter.Value() != before {
		p.cursor, p.top = 0, 0
		p.apply()
		p.first()
	}
	return cmd
}

// keyEntry asks for a provider's API key, then optionally switches to a model.
type keyEntry struct {
	provider string
	then     string // the model to switch to once the key is stored
	input    textinput.Model
	path     string
}

func (k *keyEntry) setWidth(w int) {
	if k != nil {
		k.input.SetWidth(max(w-8, 10))
	}
}

func (k *keyEntry) view(width int) string {
	title := tuiBrandStyle.Render("API key for "+k.provider) + tuiStatusStyle.Render("  stored in "+k.path+" (0600)")
	return tuiInputFrame.Width(max(width, 12)).Render(title + "\n" + k.input.View())
}

func (m *tuiModel) openKeyEntry(provider, then string) {
	ti := textinput.New()
	ti.Prompt = "🔑 "
	ti.Placeholder = "paste the key and press enter"
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.SetWidth(max(m.width-8, 10))
	ti.Focus()
	m.keyEntry = &keyEntry{provider: provider, then: then, input: ti, path: m.rt.CredentialsPath()}
	m.layout()
}

func (m *tuiModel) keyEntryKey(msg tea.KeyPressMsg) tea.Cmd {
	k := m.keyEntry
	switch msg.String() {
	case "esc":
		m.keyEntry = nil
		m.status = "no key stored"
		m.layout()
		return nil
	case "enter":
		key := strings.TrimSpace(k.input.Value())
		if key == "" {
			return nil
		}
		m.keyEntry = nil
		m.layout()
		if err := m.rt.SetAPIKey(k.provider, key); err != nil {
			m.appendError("login", err.Error())
			m.refresh()
			return nil
		}
		m.appendInfo(fmt.Sprintf("Stored an API key for %s.", k.provider))
		if k.then != "" {
			m.switchModel(k.then)
		} else if !m.rt.HasModel() || m.agent.Provider().Info().Provider != k.provider {
			m.openModelPicker(k.provider + "/")
		}
		m.refresh()
		return nil
	}
	var cmd tea.Cmd
	k.input, cmd = k.input.Update(msg)
	return cmd
}
