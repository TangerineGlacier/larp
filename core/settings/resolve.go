package settings

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/route"
)

// DefaultModels is pi's default model for each provider larp registers, in pi's order of
// preference: with no model given and none in the settings, the first one whose provider has a key
// is used.
var DefaultModels = []contract.ModelRef{
	{Provider: "anthropic", Model: "claude-opus-5-5"},
	{Provider: "openai", Model: "gpt-6.1-sol"},
	{Provider: "deepseek", Model: "deepseek-v4-pro"},
	{Provider: "google", Model: "gemini-4-argon"},
	{Provider: "openrouter", Model: "moonshotai/kimi-k2.7-code"},
	{Provider: "xai", Model: "grok-4.7"},
	{Provider: "groq", Model: "openai/gpt-oss-120b"},
	{Provider: "cerebras", Model: "gpt-oss-120b"},
	{Provider: "mistral", Model: "devstral-medium-latest"},
}

// Choice is a resolved model reference.
type Choice struct {
	Model contract.ModelInfo
	// Thinking is the level a ":level" suffix asked for, or "" when the reference had none.
	Thinking contract.ThinkingLevel
	// Warning explains a choice the user may not expect: an invalid suffix that was ignored, or a
	// model ID the catalog does not know.
	Warning string
}

// NotFoundError is a model reference that matches nothing; Suggestions are the closest
// "provider/id" references.
type NotFoundError struct {
	Ref         string
	Suggestions []string
}

func (e *NotFoundError) Error() string {
	if len(e.Suggestions) == 0 {
		return fmt.Sprintf("unknown model %q", e.Ref)
	}
	return fmt.Sprintf("unknown model %q; did you mean %s?", e.Ref, strings.Join(e.Suggestions, ", "))
}

// AmbiguousError is a model reference that matches models on several providers equally well.
type AmbiguousError struct {
	Ref        string
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("model %q is ambiguous: %s; name the provider (provider/id)", e.Ref, strings.Join(e.Candidates, ", "))
}

// Resolver resolves model references against a set of models.
type Resolver struct {
	// Models are the models that can be named.
	Models []contract.ModelInfo
	// Usable reports whether a provider can be used (it has an API key). It only breaks ties
	// between providers, as in pi; nil means every provider is usable.
	Usable func(provider string) bool
	// Providers are further provider names that "provider/id" may use, for providers the catalog
	// has no models for (a local Ollama serves whatever has been pulled).
	Providers []string
}

// NewResolver returns a resolver over the catalog's models of the given providers (typically
// contract.Providers()).
func NewResolver(providers []string, usable func(provider string) bool) Resolver {
	var models []contract.ModelInfo
	for _, p := range providers {
		models = append(models, catalog.Models(p)...)
	}
	return Resolver{Models: models, Usable: usable, Providers: providers}
}

func (r Resolver) usable(provider string) bool { return r.Usable == nil || r.Usable(provider) }

// Resolve resolves a model reference: "provider/id" or a bare "id", either optionally followed
// by ":thinking-level", or part of an ID or name ("sonnet"), which picks the newest matching alias.
// An ID the catalog does not know on a named provider resolves with that provider's limits and a
// warning, unless it looks like a typo of a known model, which is a NotFoundError with suggestions.
func (r Resolver) Resolve(ref string) (Choice, error) {
	text := strings.TrimSpace(ref)
	if text == "" {
		return Choice{}, &NotFoundError{Ref: ref}
	}
	if c, err, ok := r.resolveText(text); ok {
		return c, err
	}
	suggestions := r.suggest(text)
	if provider, id, ok := r.splitProvider(text); ok && !closeTo(text, suggestions) {
		level := contract.ThinkingLevel("")
		if base, l, has := splitThinking(id); has {
			id, level = base, l
		}
		pm := r.providerModels(provider)
		if len(pm) == 0 {
			// Nothing to borrow limits from: the provider serves models the catalog never lists.
			return Choice{Model: contract.ModelInfo{ID: id, Provider: provider, DisplayName: id}, Thinking: level}, nil
		}
		m := pm[0]
		m.ID, m.DisplayName, m.Pricing = id, id, nil
		return Choice{Model: m, Thinking: level, Warning: fmt.Sprintf(
			"%s/%s is not in the model catalog; using %s's limits and no pricing", provider, id, provider)}, nil
	}
	return Choice{}, &NotFoundError{Ref: ref, Suggestions: suggestions}
}

// resolveText tries the exact, provider-prefixed and fuzzy matches, then a thinking suffix. ok is
// false when nothing matched.
func (r Resolver) resolveText(text string) (Choice, error, bool) { //nolint:revive // three results read best here
	if c, err, ok := r.selectReference(text); ok {
		return c, err, true
	}
	if c, err, ok := r.selectFuzzy(r.fuzzyMatches(text, r.Models)); ok {
		return c, err, true
	}
	i := strings.LastIndex(text, ":")
	if i < 0 {
		return Choice{}, nil, false
	}
	base, suffix := text[:i], text[i+1:]
	c, err, ok := r.resolveText(base)
	if !ok || err != nil {
		return c, err, ok
	}
	if contract.ValidThinkingLevel(contract.ThinkingLevel(suffix)) {
		c.Thinking = contract.ThinkingLevel(suffix)
	} else {
		c.Thinking, c.Warning = "", fmt.Sprintf("invalid thinking level %q in %q; using the default", suffix, text)
	}
	return c, nil, true
}

// selectReference handles exact IDs: "provider/id", or a bare id that may exist on several
// providers. The named provider wins when usable; otherwise a sole usable raw match.
func (r Resolver) selectReference(text string) (Choice, error, bool) { //nolint:revive // see resolveText
	lower := strings.ToLower(text)
	var raw []contract.ModelInfo
	for _, m := range r.Models {
		if strings.ToLower(m.ID) == lower {
			raw = append(raw, m)
		}
	}
	var named *contract.ModelInfo
	if provider, rest, ok := r.splitProvider(text); ok {
		pm := r.providerModels(provider)
		for i := range pm {
			if strings.EqualFold(pm[i].ID, rest) {
				named = &pm[i]
				break
			}
		}
		if named == nil {
			if best, ok := bestFuzzy(r.fuzzyMatches(rest, pm)); ok {
				named = &best
			}
		}
	}
	var candidates, others []contract.ModelInfo
	if named != nil {
		candidates = append(candidates, *named)
	}
	for _, m := range raw {
		if named == nil || m.Provider != named.Provider || m.ID != named.ID {
			others = append(others, m)
			candidates = append(candidates, m)
		}
	}
	switch {
	case len(candidates) == 0:
		return Choice{}, nil, false
	case providerCount(candidates) == 1:
		return Choice{Model: candidates[0]}, nil, true
	case named != nil && r.usable(named.Provider):
		return Choice{Model: *named}, nil, true
	}
	var usableOthers []contract.ModelInfo
	for _, m := range others {
		if r.usable(m.Provider) {
			usableOthers = append(usableOthers, m)
		}
	}
	switch {
	case len(usableOthers) == 1:
		return Choice{Model: usableOthers[0]}, nil, true
	case len(usableOthers) == 0 && named != nil:
		return Choice{Model: *named}, nil, true
	}
	return Choice{}, &AmbiguousError{Ref: text, Candidates: refs(candidates)}, true
}

func (r Resolver) fuzzyMatches(text string, models []contract.ModelInfo) []contract.ModelInfo {
	lower := strings.ToLower(text)
	var out []contract.ModelInfo
	for _, m := range models {
		if strings.Contains(strings.ToLower(m.ID), lower) || strings.Contains(strings.ToLower(m.DisplayName), lower) {
			out = append(out, m)
		}
	}
	return out
}

// selectFuzzy picks among partial matches: usable providers first when there are several, then
// the newest alias; the same ID on several providers is ambiguous.
func (r Resolver) selectFuzzy(matches []contract.ModelInfo) (Choice, error, bool) { //nolint:revive // see resolveText
	if len(matches) == 0 {
		return Choice{}, nil, false
	}
	pool := matches
	if providerCount(matches) > 1 {
		var usable []contract.ModelInfo
		for _, m := range matches {
			if r.usable(m.Provider) {
				usable = append(usable, m)
			}
		}
		if len(usable) > 0 {
			pool = usable
		}
	}
	best, _ := bestFuzzy(pool)
	var tied []contract.ModelInfo
	for _, m := range pool {
		if m.ID == best.ID {
			tied = append(tied, m)
		}
	}
	if providerCount(tied) > 1 {
		return Choice{}, &AmbiguousError{Ref: best.ID, Candidates: refs(tied)}, true
	}
	return Choice{Model: best}, nil, true
}

var dated = regexp.MustCompile(`-\d{8}$`)

// bestFuzzy prefers aliases ("claude-sonnet-4-5") over dated versions, then the highest ID.
func bestFuzzy(ms []contract.ModelInfo) (contract.ModelInfo, bool) {
	if len(ms) == 0 {
		return contract.ModelInfo{}, false
	}
	var aliases []contract.ModelInfo
	for _, m := range ms {
		if strings.HasSuffix(m.ID, "-latest") || !dated.MatchString(m.ID) {
			aliases = append(aliases, m)
		}
	}
	if len(aliases) > 0 {
		ms = aliases
	}
	ms = slices.Clone(ms)
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].ID > ms[j].ID })
	return ms[0], true
}

// splitProvider splits "provider/rest" when provider is one of the resolver's providers (the
// longest matching name; IDs may contain slashes themselves).
func (r Resolver) splitProvider(text string) (provider, rest string, ok bool) {
	lower := strings.ToLower(text)
	names := slices.Clone(r.Providers)
	for _, m := range r.Models {
		names = append(names, m.Provider)
	}
	for _, name := range names {
		p := strings.ToLower(name)
		if len(p) <= len(provider) || !strings.HasPrefix(lower, p+"/") {
			continue
		}
		if r := strings.TrimSpace(text[len(p)+1:]); r != "" {
			provider, rest, ok = name, r, true
		}
	}
	return provider, rest, ok
}

func (r Resolver) providerModels(provider string) []contract.ModelInfo {
	var out []contract.ModelInfo
	for _, m := range r.Models {
		if m.Provider == provider {
			out = append(out, m)
		}
	}
	return out
}

func splitThinking(text string) (string, contract.ThinkingLevel, bool) {
	i := strings.LastIndex(text, ":")
	if i < 0 || !contract.ValidThinkingLevel(contract.ThinkingLevel(text[i+1:])) {
		return text, "", false
	}
	return text[:i], contract.ThinkingLevel(text[i+1:]), true
}

func providerCount(ms []contract.ModelInfo) int {
	seen := map[string]bool{}
	for _, m := range ms {
		seen[m.Provider] = true
	}
	return len(seen)
}

func refs(ms []contract.ModelInfo) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Provider + "/" + m.ID
	}
	return out
}

// suggest returns up to three "provider/id" references close to text (by edit distance to the
// reference or the bare ID).
func (r Resolver) suggest(text string) []string {
	lower := strings.ToLower(text)
	type scored struct {
		ref string
		d   int
	}
	var all []scored
	for _, m := range r.Models {
		ref := m.Provider + "/" + m.ID
		d := min(distance(lower, strings.ToLower(ref)), distance(lower, strings.ToLower(m.ID)))
		if d <= max(2, len(lower)/4) {
			all = append(all, scored{ref, d})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].d != all[j].d {
			return all[i].d < all[j].d
		}
		return all[i].ref < all[j].ref
	})
	var out []string
	for _, s := range all {
		if len(out) == 3 {
			break
		}
		out = append(out, s.ref)
	}
	return out
}

// closeTo reports whether text is a likely typo of one of the suggestions (within two edits).
func closeTo(text string, suggestions []string) bool {
	lower := strings.ToLower(text)
	for _, s := range suggestions {
		_, id, _ := strings.Cut(s, "/")
		if distance(lower, strings.ToLower(s)) <= 2 || distance(lower, strings.ToLower(id)) <= 2 {
			return true
		}
	}
	return false
}

// distance is the Levenshtein distance between a and b, in bytes.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// TierPrefix starts a model reference that names a tier from the settings ("tier:mid").
const TierPrefix = "tier:"

// Tiers resolves the tiers the settings name (models.tiers), with Resolve and its errors. The
// warnings are Resolve's (a model the catalog does not know, a bad thinking suffix), each naming
// the tier. Tiers left out are not in the set; they fall back to the session's model
// (route.Set.Pick).
func (r Resolver) Tiers(s Settings) (route.Set, []string, error) {
	refs := s.TierRefs()
	set := make(route.Set, len(refs))
	var warnings []string
	for _, t := range route.Tiers {
		ref, ok := refs[t]
		if !ok {
			continue
		}
		c, err := r.Resolve(ref)
		if err != nil {
			return nil, nil, fmt.Errorf("settings models.tiers.%s: %w", t, err)
		}
		if c.Warning != "" {
			warnings = append(warnings, fmt.Sprintf("models.tiers.%s: %s", t, c.Warning))
		}
		set[t] = route.Model{Info: c.Model, Thinking: c.Thinking}
	}
	return set, warnings, nil
}

// tierRef returns the model reference of "tier:<name>[:level]" from the settings; a level after
// the tier replaces the tier's own.
func tierRef(ref string, s Settings) (string, error) {
	name, level, hasLevel := strings.Cut(strings.TrimPrefix(strings.TrimSpace(ref), TierPrefix), ":")
	t, err := route.ParseTier(name)
	if err != nil {
		return "", err
	}
	out, ok := s.TierRefs()[t]
	if !ok {
		return "", fmt.Errorf("model tier %q is not set: add models.tiers.%s to %s", t, t, FileName)
	}
	if hasLevel {
		out += ":" + level // the last suffix wins (resolveText)
	}
	return out, nil
}

// Pick chooses the model for a run: ref when given ("tier:<name>" names a tier's model); otherwise the settings' default model when its
// provider is usable; otherwise the first of DefaultModels whose provider is usable. The thinking
// level is the reference's suffix, else the settings' default, else DefaultThinkingLevel.
func (r Resolver) Pick(ref string, s Settings) (Choice, error) {
	var c Choice
	switch {
	case strings.HasPrefix(strings.TrimSpace(ref), TierPrefix):
		tref, err := tierRef(ref, s)
		if err != nil {
			return Choice{}, err
		}
		if c, err = r.Resolve(tref); err != nil {
			return Choice{}, fmt.Errorf("settings models.tiers: %w", err)
		}
	case strings.TrimSpace(ref) != "":
		var err error
		if c, err = r.Resolve(ref); err != nil {
			return Choice{}, err
		}
	case s.DefaultModel != "" && (s.DefaultProvider == "" || r.usable(s.DefaultProvider)):
		def := s.DefaultModel
		if s.DefaultProvider != "" {
			def = s.DefaultProvider + "/" + def
		}
		var err error
		if c, err = r.Resolve(def); err != nil {
			return Choice{}, fmt.Errorf("settings defaultModel: %w", err)
		}
	default:
		found := false
		for _, d := range DefaultModels {
			if !r.usable(d.Provider) {
				continue
			}
			if m, ok := catalog.Lookup(d.Provider, d.Model); ok && len(r.providerModels(d.Provider)) > 0 {
				c, found = Choice{Model: m}, true
				break
			}
		}
		if !found {
			return Choice{}, fmt.Errorf("no model: pass --model provider/id, set defaultModel in %s, or set an API key such as ANTHROPIC_API_KEY", FileName)
		}
	}
	if c.Thinking == "" {
		c.Thinking = s.DefaultThinkingLevel
	}
	if c.Thinking == "" {
		c.Thinking = DefaultThinkingLevel
	}
	return c, nil
}
