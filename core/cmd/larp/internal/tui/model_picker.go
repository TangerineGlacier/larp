package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
)

// The model picker (/model, TUI-025): the models of the providers that have a key first, grouped
// by provider under a heading that says where the key comes from, newest first; the recent models
// above them; deprecated models, dated snapshots and previews hidden until tab; aligned columns;
// the selected model's details and thinking level under the list.

// recentGroup is the section of recently used models.
const recentGroup = "Recent"

// maxRecentShown caps the Recent section.
const maxRecentShown = 5

// hiddenModelID matches models the picker hides until tab (as well as the ones models.dev marks
// as deprecated): dated snapshots of an alias ("-20251001", "-2025-10-01"), previews,
// experiments and special-purpose variants.
var hiddenModelID = regexp.MustCompile(`-\d{8}$|-\d{4}-\d{2}-\d{2}$|preview|-exp(-|$)|customtools|computer-use|deep-research`)

// openModelPicker opens the model picker, optionally pre-filtered.
func (m *tuiModel) openModelPicker(filter string) {
	opts := m.rt.Models()
	byRef := make(map[string]app.ModelOption, len(opts))
	for _, o := range opts {
		byRef[o.Ref()] = o
	}

	var items []pickItem
	// Recent: the current model, then the ones last switched to.
	var recent []string
	for _, o := range opts {
		if o.Current {
			recent = append(recent, o.Ref())
		}
	}
	for _, ref := range m.rt.RecentModels() {
		if _, ok := byRef[ref]; ok && !slices.Contains(recent, ref) && len(recent) < maxRecentShown {
			recent = append(recent, ref)
		}
	}
	for _, ref := range recent {
		items = append(items, modelItem(byRef[ref], recentGroup))
	}
	for _, o := range opts {
		items = append(items, modelItem(o, o.Info.Provider))
	}

	m.picker = newPicker(pickModel, "Switch model", nil, m.width, m.view.Height())
	m.picker.all = items
	m.picker.level = m.thinkingLevel()
	m.picker.headers = map[string]string{recentGroup: ""}
	for _, p := range m.rt.Providers() {
		m.picker.headers[p.Name] = providerHeading(p)
	}
	m.picker.apply()
	for i, it := range m.picker.shown {
		if it.current && !it.header {
			m.picker.cursor = i
			break
		}
	}
	if filter != "" {
		m.picker.filter.SetValue(filter)
		m.picker.apply()
		m.picker.first()
	}
	m.picker.scroll()
	m.layout()
}

// modelItem is a model's row in group.
func modelItem(o app.ModelOption, group string) pickItem {
	info := o.Info
	name := strings.TrimSpace(strings.TrimSuffix(info.DisplayName, "(latest)"))
	if name == "" {
		name = info.ID
	}
	id := info.ID
	if group == recentGroup {
		id = o.Ref() // no provider heading above it
	}
	caps := ""
	if info.SupportsThinking {
		caps += "✦"
	} else {
		caps += " "
	}
	if info.SupportsImages {
		caps += " ▣"
	}
	if o.Status == "alpha" || o.Status == "beta" {
		name += " (" + o.Status + ")"
	}
	return pickItem{
		value: o.Ref(), label: name, ready: o.Ready, current: o.Current, group: group,
		cols:   []string{name, id, ctxShort(info.ContextWindow), priceShort(info.Pricing), caps},
		note:   modelNote(o),
		hidden: (o.Status == "deprecated" || hiddenModelID.MatchString(info.ID)) && !o.Current,
		search: strings.ToLower(o.Ref() + " " + name),
		fuzzy:  []string{compact(info.ID), compact(name)},
		model:  &info,
	}
}

// providerHeading says where a provider's key comes from.
func providerHeading(p app.ProviderStatus) string {
	switch p.Source {
	case app.KeyStored:
		return "✓ key stored"
	case app.KeyEnv:
		return "✓ key from $" + p.EnvVar
	case app.KeyLocal:
		return "✓ local, no key needed"
	}
	return "needs key · enter on a model asks for one"
}

// modelNote is the line under the list for the selected model.
func modelNote(o app.ModelOption) string {
	info := o.Info
	parts := []string{o.Ref()}
	if info.ContextWindow > 0 {
		parts = append(parts, thousands(info.ContextWindow)+" context")
	}
	if info.MaxOutputTokens > 0 {
		parts = append(parts, thousands(info.MaxOutputTokens)+" max output")
	}
	if o.ReleaseDate != "" {
		parts = append(parts, "released "+o.ReleaseDate)
	}
	if o.Status != "" {
		parts = append(parts, o.Status)
	}
	if pr := info.Pricing; pr != nil && (pr.InputPerMTok > 0 || pr.OutputPerMTok > 0) {
		price := fmt.Sprintf("$%.2f in / $%.2f out per Mtok", pr.InputPerMTok, pr.OutputPerMTok)
		if pr.CacheReadPerMTok > 0 {
			price += fmt.Sprintf(", cache read $%.2f", pr.CacheReadPerMTok)
		}
		parts = append(parts, price)
	}
	var caps []string
	if info.SupportsThinking {
		caps = append(caps, "thinking")
	}
	if info.SupportsImages {
		caps = append(caps, "images")
	}
	if len(caps) > 0 {
		parts = append(parts, strings.Join(caps, ", "))
	}
	return strings.Join(parts, " · ")
}

// applyModels filters the model picker: every word must appear in the model's reference or name
// ("@google" narrows to a provider). When no row matches every word as written, words may match
// as a subsequence of the ID or name ("son55" finds claude-sonnet-5-5). Hidden models are left out
// until tab, or when nothing else matches. The Recent section only shows with an empty filter.
func (p *picker) applyModels() {
	var words, providers []string
	for _, w := range strings.Fields(strings.ToLower(p.filter.Value())) {
		if strings.HasPrefix(w, "@") && len(w) > 1 {
			providers = append(providers, w[1:])
		} else {
			words = append(words, w)
		}
	}
	filtering := len(words)+len(providers) > 0

	pick := func(includeHidden, fuzzy bool) (out []pickItem, hidden int) {
		for _, it := range p.all {
			if it.group == recentGroup && filtering {
				continue
			}
			if len(providers) > 0 && !slices.ContainsFunc(providers, func(pr string) bool {
				return it.model != nil && strings.HasPrefix(it.model.Provider, pr)
			}) {
				continue
			}
			if !matchesAll(it, words, fuzzy) {
				continue
			}
			if it.hidden && it.group != recentGroup {
				hidden++
				if !includeHidden {
					continue
				}
			}
			out = append(out, it)
		}
		return out, hidden
	}
	rows, hidden := pick(p.showAll, false)
	if len(rows) == 0 && len(words) > 0 {
		rows, hidden = pick(p.showAll, true)
	}
	p.fellBack = false
	if len(rows) == 0 && hidden > 0 && !p.showAll {
		rows, _ = pick(true, len(words) > 0 && !anyMatch(p.all, words))
		p.fellBack = true
	}
	p.hiddenN = hidden

	// Headings between groups.
	p.shown = p.shown[:0]
	group := "\x00"
	for _, it := range rows {
		if it.group != group {
			group = it.group
			p.shown = append(p.shown, pickItem{header: true, group: group, label: group, detail: p.headers[group]})
		}
		p.shown = append(p.shown, it)
	}
	p.colW = columnWidths(p.shown)
	if p.cursor >= len(p.shown) || (p.cursor < len(p.shown) && p.shown[p.cursor].header) {
		p.first()
	}
	p.scroll()
}

// anyMatch reports whether some item matches words as written.
func anyMatch(items []pickItem, words []string) bool {
	for _, it := range items {
		if matchesAll(it, words, false) {
			return true
		}
	}
	return false
}

// matchesAll reports whether every word is in the item's search text, or (fuzzy) a subsequence
// of one of its compact names that starts where one of its words does.
func matchesAll(it pickItem, words []string, fuzzy bool) bool {
	for _, w := range words {
		if strings.Contains(it.search, w) {
			continue
		}
		if !fuzzy || !slices.ContainsFunc(it.fuzzy, func(name string) bool { return subsequence(compact(w), name) }) {
			return false
		}
	}
	return true
}

// subsequence reports whether the letters of w appear in s in order, starting where its first two
// letters appear together (so "son55" finds "claudesonnet55", and one letter alone matches nothing).
func subsequence(w, s string) bool {
	if w == "" {
		return true
	}
	if len(w) < 2 {
		return false
	}
	start := strings.Index(s, w[:2])
	if start < 0 {
		return false
	}
	i := 0
	for _, r := range s[start:] {
		if i < len(w) && r == rune(w[i]) {
			i++
		}
	}
	return i == len(w)
}

// compact lower-cases s and drops everything but letters and digits.
func compact(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// columnWidths sizes the columns to the rows shown, capping the name and ID columns.
func columnWidths(rows []pickItem) []int {
	caps := []int{30, 34, 5, 15, 3}
	w := make([]int, len(caps))
	for _, it := range rows {
		for i, c := range it.cols {
			if i < len(w) {
				w[i] = min(max(w[i], lipgloss.Width(c)), caps[i])
			}
		}
	}
	return w
}

// fitColumns shrinks the column widths to width: the ID first (to 12), then the name (to 14),
// then the ID goes. Context, price and capabilities always show.
func fitColumns(w []int, width int) []int {
	out := append([]int(nil), w...)
	if len(out) < 5 {
		return out
	}
	const overhead = 5 + 2*4 + 1 // margin, cursor and mark; four column gaps; the right edge
	over := func() int { return overhead + out[0] + out[1] + out[2] + out[3] + out[4] - width }
	if o := over(); o > 0 {
		out[1] = max(out[1]-o, min(out[1], 12))
	}
	if o := over(); o > 0 {
		out[0] = max(out[0]-o, min(out[0], 14))
	}
	if over() > 0 {
		out[1] = 0
	}
	return out
}

// stepThinking moves the thinking level chosen for the selected model by d.
func (p *picker) stepThinking(d int) {
	it, ok := p.selected()
	if !ok || it.model == nil {
		return
	}
	levels := contract.SupportedThinkingLevels(*it.model)
	cur := contract.ClampThinkingLevel(*it.model, p.level)
	i := slices.Index(levels, cur)
	if i < 0 {
		i = 0
	}
	i = min(max(i+d, 0), len(levels)-1)
	p.level, p.levelSet = levels[i], true
}

// chosenRef is what enter switches to: the model, with the thinking level chosen by ←/→.
func (p *picker) chosenRef(it pickItem) string {
	if !p.levelSet || it.model == nil {
		return it.value
	}
	return it.value + ":" + string(contract.ClampThinkingLevel(*it.model, p.level))
}

// modelView draws the model picker.
func (p *picker) modelView() string {
	title := tuiBrandStyle.Render(" " + p.title)
	switch {
	case p.showAll:
		title += tuiFaintStyle.Render("   tab hides older and preview models")
	case p.hiddenN > 0:
		title += tuiFaintStyle.Render(fmt.Sprintf("   tab shows %d older and preview %s", p.hiddenN, map[bool]string{true: "model", false: "models"}[p.hiddenN == 1]))
	}
	out := []string{title, " " + p.filter.View()}
	n := p.rows()
	end := min(p.top+n, len(p.shown))
	for i := p.top; i < end; i++ {
		it := p.shown[i]
		if it.header {
			out = append(out, p.headingRow(it))
		} else {
			out = append(out, p.modelRow(it, i == p.cursor))
		}
	}
	if len(p.shown) == 0 {
		hint := "no match"
		if strings.Contains(p.filter.Value(), "/") {
			hint = fmt.Sprintf("no match: enter uses %q as typed (e.g. an Ollama model)", strings.TrimSpace(p.filter.Value()))
		}
		out = append(out, tuiFaintStyle.Render("   "+hint))
	}
	for len(out) < p.height-3 {
		out = append(out, "")
	}

	// The selected model, and its thinking level.
	note, think := "", ""
	if it, ok := p.selected(); ok && it.model != nil {
		note = it.note
		if !it.ready {
			note += " · needs a key: enter asks for one"
		}
		think = p.thinkingRow(*it.model)
	}
	clip := func(s string) string { return ansi.Truncate(s, max(p.width-1, 1), "…") }
	out = append(out, clip(" "+tuiStatusStyle.Render(note)), clip(think))

	count := len(p.shown)
	for _, it := range p.shown {
		if it.header {
			count--
		}
	}
	footer := fmt.Sprintf(" %d shown · ✦ thinking  ▣ images · @provider filters · /login adds a key", count)
	if p.fellBack {
		footer = " nothing else matched, so older and preview models are shown ·" + footer
	}
	out = append(out, tuiFaintStyle.Render(truncate(footer, p.width-1)))
	return strings.Join(out, "\n")
}

// headingRow draws a group's heading: " ── anthropic · ✓ key stored ─────".
func (p *picker) headingRow(it pickItem) string {
	name := tuiToolName.Render(it.label)
	if it.label == recentGroup {
		name = tuiBrandStyle.Render(it.label)
	}
	line := " " + tuiFaintStyle.Render("── ") + name
	if it.detail != "" {
		style := tuiOkStyle
		if strings.HasPrefix(it.detail, "needs key") {
			style = tuiStatusStyle
		}
		line += tuiFaintStyle.Render(" · ") + style.Render(it.detail)
	}
	if rest := p.width - lipgloss.Width(line) - 2; rest > 0 {
		line += " " + tuiFaintStyle.Render(strings.Repeat("─", rest))
	}
	return line
}

// modelRow draws a model: name, ID, context, price and capabilities in aligned columns.
func (p *picker) modelRow(it pickItem, selected bool) string {
	cursor := "  "
	if selected {
		cursor = tuiBrandStyle.Render("❯ ")
	}
	mark := "  "
	if it.current {
		mark = tuiOkStyle.Render("● ")
	}
	nameStyle, colStyle := lipgloss.NewStyle(), tuiStatusStyle
	if !it.ready {
		nameStyle, colStyle = tuiStatusStyle, tuiFaintStyle
	}
	if selected {
		nameStyle = nameStyle.Bold(true)
	}
	widths := fitColumns(p.colW, p.width)
	cell := func(i int, right bool) string {
		w := widths[i]
		s := ansi.Truncate(it.cols[i], w, "…")
		pad := strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
		if right {
			return pad + s
		}
		return s + pad
	}
	line := " " + cursor + mark + nameStyle.Render(cell(0, false))
	if widths[1] > 0 {
		line += "  " + colStyle.Render(cell(1, false))
	}
	line += "  " + colStyle.Render(cell(2, true)) + "  " + colStyle.Render(cell(3, true)) + "  " + tuiToolStyle.Render(cell(4, false))
	return ansi.Truncate(line, max(p.width-1, 1), "…")
}

// thinkingRow shows the thinking levels of the selected model, the chosen one bracketed.
func (p *picker) thinkingRow(info contract.ModelInfo) string {
	if !info.SupportsThinking {
		return " " + tuiFaintStyle.Render("thinking: not supported by this model")
	}
	cur := contract.ClampThinkingLevel(info, p.level)
	var parts []string
	for _, l := range contract.SupportedThinkingLevels(info) {
		if l == cur {
			parts = append(parts, tuiBrandStyle.Render("["+string(l)+"]"))
		} else {
			parts = append(parts, tuiStatusStyle.Render(string(l)))
		}
	}
	return " " + tuiStatusStyle.Render("thinking ← ") + strings.Join(parts, " ") + tuiStatusStyle.Render(" →")
}

// ctxShort is a context window as "200k" or "1M".
func ctxShort(n int) string {
	switch {
	case n <= 0:
		return "—"
	case n >= 1_000_000:
		return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64), ".0") + "M"
	}
	return strconv.Itoa((n+500)/1000) + "k"
}

// priceShort is input and output prices per million tokens: "$3 / $15", "$0.10 / $0.40", "free".
func priceShort(pr *contract.ModelPricing) string {
	if pr == nil {
		return "—"
	}
	if pr.InputPerMTok == 0 && pr.OutputPerMTok == 0 {
		return "free"
	}
	return money(pr.InputPerMTok) + " / " + money(pr.OutputPerMTok)
}

func money(v float64) string {
	if v >= 1 && v == float64(int(v)) {
		return "$" + strconv.Itoa(int(v))
	}
	return "$" + strconv.FormatFloat(v, 'f', 2, 64)
}

// thousands writes n with comma separators.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
