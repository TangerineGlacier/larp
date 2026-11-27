package tui

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
)

// /providers (TUI-033): add, edit and remove the OpenAI-compatible providers of settings.json's
// "providers" (TUI-014) without editing the file. A provider is set up in a few steps under the
// transcript: its name, its address, whether it needs a key and the key, then the models, which
// larp asks the server for. It is saved, registered and in /model at once.

// providerStep is where the provider form is.
type providerStep int

const (
	stepName     providerStep = iota // its name
	stepURL                          // its base URL
	stepNeedsKey                     // y/n: does it take an API key
	stepKey                          // the key (hidden)
	stepListing                      // waiting for the server's model list
	stepModels                       // choosing from the list
	stepManual                       // typing model IDs (the server did not list them)
)

// maxFormRows is how many models the form shows at once.
const maxFormRows = 10

// providerForm sets up one provider.
type providerForm struct {
	editing bool // an existing provider: its name is fixed
	step    providerStep
	name    string
	baseURL string
	keyless bool
	key     string // typed; "" keeps a stored one when editing
	hasKey  bool   // editing a provider whose key is stored or in its variable
	input   textinput.Model
	err     string // why the last step was not taken

	found    []contract.ModelInfo // what the server listed
	listErr  string               // why it could not list them
	selected map[string]bool      // chosen model IDs
	askEach  bool                 // keyless: every model, asked at each start (no list saved)
	cursor   int                  // in the model list; 0 is "ask at each start" for a keyless server
	top      int
	gen      int // which listing a providerModelsMsg answers
}

// providerModelsMsg is a server's model list, or why there is none.
type providerModelsMsg struct {
	gen    int
	models []contract.ModelInfo
	err    error
}

// cmdProviders opens the list of settings.json's providers, with "add a provider" first.
func (m *tuiModel) cmdProviders(string) tea.Cmd {
	m.openProvidersPicker()
	return nil
}

func (m *tuiModel) openProvidersPicker() {
	items := []pickItem{{
		value: "+add", label: "+ Add a provider", ready: true,
		detail: "an OpenAI-compatible server: a proxy, vLLM, LM Studio, a company gateway",
	}}
	custom := m.rt.CustomProviders()
	names := make([]string, 0, len(custom))
	for n := range custom {
		names = append(names, n)
	}
	slices.Sort(names)
	cur := m.agent.Provider().Info().Provider
	for _, n := range names {
		p := custom[n]
		models := plural(len(p.Models), "model")
		if p.Keyless && len(p.Models) == 0 {
			models = "models asked at start"
		}
		detail := fmt.Sprintf("%s · %s · %s", p.BaseURL, models, m.providerKeyText(n))
		if n == cur {
			detail += " · in use" // not marked current: the list opens on "add a provider"
		}
		items = append(items, pickItem{value: n, label: n, ready: true, detail: detail})
	}
	m.picker = newPicker(pickProviders, "Providers in settings.json", items, m.width, m.view.Height())
	m.layout()
}

// providerKeyText says where a custom provider's key comes from.
func (m *tuiModel) providerKeyText(name string) string {
	switch src, env := m.rt.ProviderKeySource(name); src {
	case app.KeyLocal:
		return "no key (local)"
	case app.KeyStored:
		return "key stored"
	case app.KeyEnv:
		return "key from $" + env
	default:
		return "needs a key: /providers → edit, or $" + env
	}
}

// openProviderActions offers what can be done with provider name.
func (m *tuiModel) openProviderActions(name string) {
	items := []pickItem{
		{value: "edit:" + name, label: "Edit", detail: "its address, key and models", ready: true},
		{value: "models:" + name, label: "Refresh its models", detail: "ask the server again which models it serves", ready: true},
		{value: "remove:" + name, label: "Remove", detail: "from settings.json, with its stored key", ready: true},
	}
	m.picker = newPicker(pickProviderAction, "Provider "+name, items, m.width, m.view.Height())
	m.layout()
}

// providerAction runs an action chosen in openProviderActions.
func (m *tuiModel) providerAction(value string) tea.Cmd {
	action, name, _ := strings.Cut(value, ":")
	switch action {
	case "edit":
		m.openProviderForm(name, stepURL)
	case "models":
		m.openProviderForm(name, stepListing)
		return m.listProviderModels()
	case "remove":
		m.confirm = &confirm{
			question: fmt.Sprintf("Remove provider %s from settings.json, with its stored key?", name),
			yes: func() {
				if err := m.rt.RemoveCustomProvider(name); err != nil {
					m.appendError("providers", err.Error())
				} else {
					m.appendInfo("Removed provider " + name + ".")
				}
				m.refresh()
			},
		}
		m.layout()
	}
	return nil
}

// openProviderForm starts setting up a provider: a new one ("") from its name, an existing one
// from step.
func (m *tuiModel) openProviderForm(name string, step providerStep) {
	f := &providerForm{step: stepName, selected: map[string]bool{}}
	if p, ok := m.rt.CustomProviders()[name]; ok {
		f.editing, f.name, f.baseURL, f.keyless = true, name, p.BaseURL, p.Keyless
		src, _ := m.rt.ProviderKeySource(name)
		f.hasKey = src == app.KeyStored || src == app.KeyEnv
		for _, mo := range p.Models {
			f.selected[mo.ID] = true
		}
		f.askEach = p.Keyless && len(p.Models) == 0
		f.step = step
	}
	m.providerForm = f
	m.startProviderStep()
	m.layout()
}

// startProviderStep sets the form's input up for its step.
func (m *tuiModel) startProviderStep() {
	f := m.providerForm
	ti := textinput.New()
	ti.SetWidth(max(m.width-8, 10))
	switch f.step {
	case stepName:
		ti.Prompt, ti.Placeholder = "name ❯ ", "lower-case, as in name/model: myproxy, vllm, work-gateway"
		ti.SetValue(f.name)
	case stepURL:
		ti.Prompt, ti.Placeholder = "base URL ❯ ", "http://localhost:8000/v1"
		ti.SetValue(f.baseURL)
	case stepKey:
		ti.Prompt = "🔑 "
		ti.Placeholder = "paste the API key"
		if f.hasKey {
			ti.Placeholder = "enter keeps the current key; paste a new one to replace it"
		}
		ti.EchoMode, ti.EchoCharacter = textinput.EchoPassword, '•'
	case stepManual:
		ti.Prompt, ti.Placeholder = "models ❯ ", "model IDs, separated by commas"
		var ids []string
		for id := range f.selected {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		ti.SetValue(strings.Join(ids, ", "))
	}
	ti.CursorEnd()
	ti.Focus()
	f.input = ti
}

// listProviderModels asks the server for its models, in the background.
func (m *tuiModel) listProviderModels() tea.Cmd {
	f := m.providerForm
	f.step, f.err = stepListing, ""
	f.gen++
	gen, name, base, key, keyless := f.gen, f.name, f.baseURL, f.key, f.keyless
	rt, ctx := m.rt, m.ctx
	return func() tea.Msg {
		models, err := rt.ListServerModels(ctx, name, base, key, keyless)
		return providerModelsMsg{gen: gen, models: models, err: err}
	}
}

// providerModels shows the server's models to choose from, or asks for the IDs.
func (m *tuiModel) providerModels(msg providerModelsMsg) {
	f := m.providerForm
	if f == nil || msg.gen != f.gen || f.step != stepListing {
		return // closed, or an older listing
	}
	if msg.err != nil {
		f.listErr = msg.err.Error()
		f.step = stepManual
		m.startProviderStep()
		m.layout()
		return
	}
	f.found, f.listErr = msg.models, ""
	if !f.editing && !f.keyless {
		for _, mo := range f.found { // a new hosted provider: every model it serves, to start with
			f.selected[mo.ID] = true
		}
	}
	if !f.editing && f.keyless {
		f.askEach = true
	}
	f.step, f.cursor, f.top = stepModels, 0, 0
	m.layout()
}

// providerFormKey handles a key press while the form is open.
func (m *tuiModel) providerFormKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.providerForm
	key := msg.String()
	if key == "esc" {
		m.providerForm = nil
		m.status = "provider not saved"
		m.layout()
		return nil
	}
	switch f.step {
	case stepNeedsKey:
		switch key {
		case "y", "Y":
			f.keyless = false
		case "n", "N":
			f.keyless, f.key = true, ""
		case "enter": // the default shown
		default:
			return nil
		}
		f.err = ""
		if f.keyless {
			return m.listProviderModels()
		}
		f.step = stepKey
		m.startProviderStep()
		m.layout()
		return nil
	case stepListing:
		return nil // waiting for the server; esc cancels
	case stepModels:
		return m.providerModelsKey(key)
	}
	if key != "enter" {
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(msg)
		return cmd
	}
	value := strings.TrimSpace(f.input.Value())
	f.err = ""
	switch f.step {
	case stepName:
		if err := bifrostx.CheckCustom(value, bifrostx.Custom{BaseURL: "http://localhost", Keyless: true}); err != nil {
			f.err = err.Error()
			return nil
		}
		if _, ok := m.rt.CustomProviders()[value]; ok {
			f.err = value + " is set up already: choose it in /providers to edit it"
			return nil
		}
		f.name, f.step = value, stepURL
	case stepURL:
		if !strings.Contains(value, "://") && value != "" {
			value = "http://" + value // "localhost:8000/v1"
		}
		if err := bifrostx.CheckCustom(f.name, bifrostx.Custom{BaseURL: value, Keyless: true}); err != nil {
			f.err = err.Error()
			return nil
		}
		f.baseURL = value
		if !f.editing {
			f.keyless = isLocalURL(value) // the default the y/n question offers
		}
		f.step = stepNeedsKey
	case stepKey:
		if value == "" && !f.hasKey {
			f.err = "paste the key (esc cancels), or go back and answer n for a server that takes none"
			return nil
		}
		f.key = value
		return m.listProviderModels()
	case stepManual:
		ids := splitIDs(value)
		if len(ids) == 0 && !f.keyless {
			f.err = "name at least one model"
			return nil
		}
		return m.saveProviderForm(ids, len(ids) == 0)
	}
	m.startProviderStep()
	m.layout()
	return nil
}

// providerModelsKey moves through and ticks the server's models; enter saves.
func (m *tuiModel) providerModelsKey(key string) tea.Cmd {
	f := m.providerForm
	rows := len(f.found)
	first := 0
	if f.keyless {
		rows++ // the "ask at each start" row
		first = 1
	}
	switch key {
	case "up", "k", "ctrl+p":
		f.cursor = (f.cursor + rows - 1) % rows
	case "down", "j", "ctrl+n":
		f.cursor = (f.cursor + 1) % rows
	case "space", " ":
		if f.keyless && f.cursor == 0 {
			f.askEach = !f.askEach
		} else {
			id := f.found[f.cursor-first].ID
			f.selected[id] = !f.selected[id]
			f.askEach = false
		}
	case "a":
		all := true
		for _, mo := range f.found {
			all = all && f.selected[mo.ID]
		}
		for _, mo := range f.found {
			f.selected[mo.ID] = !all
		}
		f.askEach = false
	case "t": // type the IDs instead
		f.step = stepManual
		m.startProviderStep()
		m.layout()
		return nil
	case "enter":
		if f.askEach {
			return m.saveProviderForm(nil, true)
		}
		var ids []string
		for _, mo := range f.found {
			if f.selected[mo.ID] {
				ids = append(ids, mo.ID)
			}
		}
		for id := range f.selected { // chosen before, not listed now: kept
			if f.selected[id] && !slices.ContainsFunc(f.found, func(mo contract.ModelInfo) bool { return mo.ID == id }) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			f.err = "tick at least one model (space), or press t to type them"
			return nil
		}
		return m.saveProviderForm(ids, false)
	}
	f.err = ""
	if f.cursor < f.top {
		f.top = f.cursor
	} else if f.cursor >= f.top+maxFormRows {
		f.top = f.cursor - maxFormRows + 1
	}
	return nil
}

// saveProviderForm saves the provider with models ids (none and askEach: a keyless server asked
// at each start), and offers its models.
func (m *tuiModel) saveProviderForm(ids []string, askEach bool) tea.Cmd {
	f := m.providerForm
	if askEach {
		ids = nil
	}
	setup := app.ProviderSetup{Name: f.name, BaseURL: f.baseURL, Key: f.key, Keyless: f.keyless, Models: ids, Found: f.found}
	if err := m.rt.SaveCustomProvider(setup); err != nil {
		f.err = err.Error()
		return nil
	}
	m.providerForm = nil
	verb := "Added"
	if f.editing {
		verb = "Updated"
	}
	n := len(ids)
	what := plural(n, "model")
	if askEach {
		n, what = len(f.found), "every model it serves, asked at each start"
	}
	m.appendInfo(fmt.Sprintf("%s provider %s (%s, %s) in settings.json.", verb, f.name, f.baseURL, what))
	if n > 0 && !m.running {
		m.openModelPicker(f.name + "/")
	}
	m.layout()
	m.refresh()
	return nil
}

// view draws the form in the input's place.
func (f *providerForm) view(width int) string {
	title := "Add a provider"
	if f.editing {
		title = "Provider " + f.name
	}
	head := tuiBrandStyle.Render(title) + tuiStatusStyle.Render("  saved to settings.json · esc cancels")
	var body []string
	switch f.step {
	case stepName:
		body = append(body, tuiStatusStyle.Render("Its name, used in model references (name/model)."), f.input.View())
	case stepURL:
		body = append(body, tuiStatusStyle.Render("The server's OpenAI-compatible address."), f.input.View())
	case stepNeedsKey:
		q := "Does it need an API key? [Y/n]"
		if f.keyless {
			q = "Does it need an API key? [y/N]"
		}
		body = append(body, f.baseURL, tuiKeyStyle.Render(q)+tuiStatusStyle.Render("  (a local server usually takes none)"))
	case stepKey:
		body = append(body, tuiStatusStyle.Render("Stored in auth.json (0600), not in settings.json."), f.input.View())
	case stepListing:
		body = append(body, tuiStatusStyle.Render("Asking "+f.baseURL+" which models it serves…"))
	case stepModels:
		body = append(body, f.modelRows(width-6)...)
		body = append(body, keyHints("space", "tick", "a", "all", "t", "type IDs", "enter", "save"))
	case stepManual:
		if f.listErr != "" {
			body = append(body, tuiErrorStyle.Render(truncate(f.listErr, width-6)))
		}
		body = append(body, tuiStatusStyle.Render("Type the model IDs it serves, separated by commas."), f.input.View())
	}
	if f.err != "" {
		body = append(body, tuiErrorStyle.Render("✗ "+truncate(f.err, width-8)))
	}
	return tuiInputFrame.Width(max(width, 12)).Render(head + "\n" + strings.Join(body, "\n"))
}

// modelRows are the model list's visible rows.
func (f *providerForm) modelRows(width int) []string {
	type row struct {
		on    bool
		label string
	}
	var rows []row
	if f.keyless {
		rows = append(rows, row{f.askEach, "Every model it serves, asked at each start"})
	}
	for _, mo := range f.found {
		label := mo.ID
		if mo.ContextWindow > 0 {
			label += tuiFaintStyle.Render("  " + shortTokens(int64(mo.ContextWindow)) + " context")
		}
		rows = append(rows, row{f.selected[mo.ID] && !f.askEach, label})
	}
	var out []string
	for i := f.top; i < len(rows) && i < f.top+maxFormRows; i++ {
		box := "[ ] "
		if rows[i].on {
			box = tuiOkStyle.Render("[x] ")
		}
		lead := "  "
		if i == f.cursor {
			lead = tuiBrandStyle.Render("❯ ")
		}
		out = append(out, lead+box+truncate(rows[i].label, width-6))
	}
	if more := len(rows) - (f.top + maxFormRows); more > 0 {
		out = append(out, tuiFaintStyle.Render(fmt.Sprintf("  … %d more", more)))
	}
	return out
}

// isLocalURL reports whether u is on this machine, where a server usually takes no key.
func isLocalURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch h := p.Hostname(); h {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	}
	return false
}

// splitIDs splits typed model IDs at commas and spaces.
func splitIDs(s string) []string {
	var out []string
	for _, id := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
