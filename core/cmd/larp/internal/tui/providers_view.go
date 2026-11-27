package tui

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
)

// /providers (TUI-033, TUI-034): add, edit and remove the OpenAI-compatible providers of
// settings.json's "providers" (TUI-014) without editing the file. A provider is set up in a few
// steps under the transcript: its name, its address, whether it needs a key and the key, the
// model (optional: left empty, every model the server lists is taken and one is chosen in /model),
// then options for its models. An empty answer keeps larp's default. It is saved, registered and
// in /model at once.

// providerStep is where the provider form is.
type providerStep int

const (
	stepName     providerStep = iota // its name
	stepURL                          // its base URL
	stepNeedsKey                     // y/n: does it take an API key
	stepKey                          // the key (hidden)
	stepModel                        // the model IDs, optional
	stepOption                       // one of the options (providerForm.opts[optAt])
)

// providerOption is one of the questions after the model.
type providerOption int

const (
	optWindow    providerOption = iota // context window
	optMaxTokens                       // output limit
	optReasoning                       // does it think
	optImages                          // does it take images
	optKeyEnv                          // the key's environment variable (providers that take a key)
)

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
	err     string // why the last answer was not taken

	// The server's model list, asked for in the background while the model is typed.
	gen      int // which listing a providerModelsMsg answers
	listing  bool
	found    []contract.ModelInfo
	listErr  string
	waiting  bool     // enter was pressed on an empty model before the list came
	oldIDs   []string // when editing: the models it lists now
	ids      []string // the models chosen
	typed    bool     // ids were typed, not taken from the server's list
	everyRun bool     // keyless and no model typed: every model it serves, asked at each start

	opts  []providerOption
	optAt int
	set   app.ProviderOptions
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
		{value: "edit:" + name, label: "Edit", detail: "its address, key, models and their options", ready: true},
		{value: "models:" + name, label: "Change its models", detail: "type them, or take every model the server lists", ready: true},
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
		m.openProviderForm(name, stepModel)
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
	f := &providerForm{step: stepName}
	if p, ok := m.rt.CustomProviders()[name]; ok {
		f.editing, f.name, f.baseURL, f.keyless = true, name, p.BaseURL, p.Keyless
		src, _ := m.rt.ProviderKeySource(name)
		f.hasKey = src == app.KeyStored || src == app.KeyEnv
		for _, mo := range p.Models {
			f.oldIDs = append(f.oldIDs, mo.ID)
		}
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
	case stepModel:
		ti.Prompt = "model ❯ "
		ti.Placeholder = "its ID, or several separated by commas; enter: every model the server lists"
		ti.SetValue(strings.Join(f.oldIDs, ", "))
	case stepOption:
		ti.Prompt, ti.Placeholder = f.optionPrompt()
	}
	ti.CursorEnd()
	ti.Focus()
	f.input = ti
}

// optionPrompt is the input's prompt and placeholder for the option being asked.
func (f *providerForm) optionPrompt() (prompt, placeholder string) {
	keep := "enter: larp's default, "
	if f.editing {
		keep = "enter keeps each model's setting; new ones: "
	}
	switch f.opts[f.optAt] {
	case optWindow:
		return "context window ❯ ", "tokens, as 32000, 32k or 1M; " + keep + "the server's size, else 128k"
	case optMaxTokens:
		return "output limit ❯ ", "tokens per reply; " + keep + "8,192, or a quarter of a small window"
	case optReasoning:
		return "thinks (reasoning) ❯ ", "y or n; " + keep + "no"
	case optImages:
		return "takes images ❯ ", "y or n; " + keep + "no"
	default:
		if f.editing {
			return "key variable ❯ ", "enter keeps the one set before (else LARP_" + envSuffix(f.name) + "_API_KEY)"
		}
		return "key variable ❯ ", "the environment variable holding its key; enter: LARP_" + envSuffix(f.name) + "_API_KEY"
	}
}

func envSuffix(name string) string { return strings.ToUpper(strings.ReplaceAll(name, "-", "_")) }

// listProviderModels asks the server for its models, in the background, while the model is typed.
func (m *tuiModel) listProviderModels() tea.Cmd {
	f := m.providerForm
	f.gen++
	f.listing, f.found, f.listErr = true, nil, ""
	gen, name, base, key, keyless := f.gen, f.name, f.baseURL, f.key, f.keyless
	rt, ctx := m.rt, m.ctx
	return func() tea.Msg {
		models, err := rt.ListServerModels(ctx, name, base, key, keyless)
		return providerModelsMsg{gen: gen, models: models, err: err}
	}
}

// providerModels takes the server's model list; an enter that was waiting for it goes on.
func (m *tuiModel) providerModels(msg providerModelsMsg) {
	f := m.providerForm
	if f == nil || msg.gen != f.gen {
		return // closed, or an older listing
	}
	f.listing = false
	if msg.err != nil {
		f.listErr = msg.err.Error()
	} else {
		f.found = msg.models
	}
	if f.waiting {
		f.waiting = false
		m.chooseModels("")
	}
	m.layout()
}

// chooseModels takes the model step's answer: typed IDs, or (empty) every model the server lists.
func (m *tuiModel) chooseModels(typed string) {
	f := m.providerForm
	f.ids, f.everyRun = splitIDs(typed), false
	f.typed = len(f.ids) > 0
	if len(f.ids) == 0 {
		switch {
		case f.keyless:
			f.everyRun = true // asked at each start; nothing to set options for
			m.saveProviderForm()
			return
		case len(f.found) == 0:
			f.err = "the server did not list its models (" + f.listErr + "): type a model ID"
			return
		}
		for _, mo := range f.found {
			f.ids = append(f.ids, mo.ID)
		}
	}
	f.opts = []providerOption{optWindow, optMaxTokens, optReasoning, optImages}
	if !f.keyless {
		f.opts = append(f.opts, optKeyEnv)
	}
	f.step, f.optAt = stepOption, 0
	m.startProviderStep()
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
	if f.step == stepNeedsKey {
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
			f.step = stepModel
			m.startProviderStep()
			m.layout()
			return m.listProviderModels()
		}
		f.step = stepKey
		m.startProviderStep()
		m.layout()
		return nil
	}
	if key != "enter" {
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(msg)
		return cmd
	}
	if f.waiting {
		return nil // the server's list is on its way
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
			f.err = "paste the key (esc cancels), or answer n to the key question for a server that takes none"
			return nil
		}
		f.key, f.step = value, stepModel
		m.startProviderStep()
		m.layout()
		return m.listProviderModels()
	case stepModel:
		if value == "" && f.listing {
			f.waiting = true
			return nil
		}
		m.chooseModels(value)
		m.layout()
		return nil
	case stepOption:
		if err := f.takeOption(value); err != nil {
			f.err = err.Error()
			return nil
		}
		if f.optAt++; f.optAt == len(f.opts) {
			m.saveProviderForm()
			return nil
		}
	}
	m.startProviderStep()
	m.layout()
	return nil
}

// takeOption records the answer to the option being asked; "" keeps the default.
func (f *providerForm) takeOption(v string) error {
	if v == "" {
		return nil
	}
	switch f.opts[f.optAt] {
	case optWindow, optMaxTokens:
		n, err := parseTokens(v)
		if err != nil {
			return err
		}
		if f.opts[f.optAt] == optWindow {
			f.set.ContextWindow = n
		} else {
			if f.set.ContextWindow > 0 && n >= f.set.ContextWindow {
				return fmt.Errorf("%s does not fit the context window of %s", shortTokens(int64(n)), shortTokens(int64(f.set.ContextWindow)))
			}
			f.set.MaxTokens = n
		}
	case optReasoning, optImages:
		yes, err := parseYesNo(v)
		if err != nil {
			return err
		}
		if f.opts[f.optAt] == optReasoning {
			f.set.Reasoning = &yes
		} else {
			f.set.Images = &yes
		}
	case optKeyEnv:
		f.set.KeyEnv = v
	}
	return nil
}

// saveProviderForm saves the provider, then switches to the one model typed, or offers its models.
func (m *tuiModel) saveProviderForm() {
	f := m.providerForm
	ids := f.ids
	if f.everyRun {
		ids = nil
	}
	setup := app.ProviderSetup{Name: f.name, BaseURL: f.baseURL, Key: f.key, Keyless: f.keyless, Models: ids, Found: f.found, Options: f.set}
	if err := m.rt.SaveCustomProvider(setup); err != nil {
		f.err = err.Error()
		if f.step == stepOption {
			f.optAt = len(f.opts) - 1 // stay on the last question; esc cancels
		}
		return
	}
	m.providerForm = nil
	verb := "Added"
	if f.editing {
		verb = "Updated"
	}
	what := plural(len(ids), "model")
	if f.everyRun {
		what = "every model it serves, asked at each start"
	}
	m.appendInfo(fmt.Sprintf("%s provider %s (%s, %s) in settings.json.", verb, f.name, f.baseURL, what))
	switch {
	case m.running: // the model can change once the agent is idle
	case f.typed && len(ids) == 1 && !f.editing:
		m.switchModel(f.name + "/" + ids[0]) // the model named: use it
	case len(ids) > 0 || (f.everyRun && len(f.found) > 0):
		m.openModelPicker(f.name + "/") // none named: choose one
	}
	m.layout()
	m.refresh()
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
	case stepModel:
		body = append(body, tuiStatusStyle.Render("The model to use, if you know it. Left empty, larp takes every model the server lists, and you choose in /model."),
			f.input.View(), f.listLine(width-6))
	case stepOption:
		label := fmt.Sprintf("Options for %s (%d of %d) · an empty answer keeps the default", plural(len(f.ids), "model"), f.optAt+1, len(f.opts))
		body = append(body, tuiStatusStyle.Render(label), f.input.View())
	}
	if f.err != "" {
		body = append(body, tuiErrorStyle.Render("✗ "+truncate(f.err, width-8)))
	}
	return tuiInputFrame.Width(max(width, 12)).Render(head + "\n" + strings.Join(body, "\n"))
}

// listLine says what the server listed, under the model input.
func (f *providerForm) listLine(width int) string {
	switch {
	case f.waiting:
		return tuiStatusStyle.Render("Waiting for the server's list…")
	case f.listing:
		return tuiFaintStyle.Render("Asking " + f.baseURL + " which models it serves…")
	case f.listErr != "":
		return tuiErrorStyle.Render(truncate("The server did not list its models: "+f.listErr, width))
	case len(f.found) > 0:
		ids := make([]string, len(f.found))
		for i, mo := range f.found {
			ids[i] = mo.ID
		}
		return tuiFaintStyle.Render(truncate(fmt.Sprintf("It lists %s: %s", plural(len(ids), "model"), strings.Join(ids, ", ")), width))
	}
	return ""
}

// parseTokens reads a token count: 32000, 32,000, 32k, 1.5M.
func parseTokens(s string) (int, error) {
	t := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), "_", ""))
	mult := 1.0
	switch {
	case strings.HasSuffix(t, "k"):
		mult, t = 1_000, strings.TrimSuffix(t, "k")
	case strings.HasSuffix(t, "m"):
		mult, t = 1_000_000, strings.TrimSuffix(t, "m")
	}
	v, err := strconv.ParseFloat(t, 64)
	n := int(v * mult)
	if err != nil || v <= 0 || n < 256 || n > 100_000_000 {
		return 0, fmt.Errorf("%q is not a token count: try 32000, 32k or 1M", s)
	}
	return n, nil
}

// parseYesNo reads y, yes, n or no.
func parseYesNo(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes":
		return true, nil
	case "n", "no":
		return false, nil
	}
	return false, errors.New("answer y or n (enter keeps the default)")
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
