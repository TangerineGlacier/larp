// Package toolsearch adds tool_search, pi's tool discovery: tools registered with deferred
// exposure (MCP tools, for example) are not declared to the model; it finds them with a BM25
// search over their names, descriptions and parameters, and the matches are declared from the
// next request on.
//
// tool_search is itself deferred: it is declared only while there are hidden tools to find, so
// an agent without any is unchanged. Loaded tools are declared through the transcript (a
// toolsAdded patch), so they survive a resume, and the set only grows within a session, which
// keeps the cached prompt prefix.
package toolsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/TangerineGlacier/larp/core/contract"
)

const (
	// ToolName is the tool's name.
	ToolName = "tool_search"
	// DefaultLimit is how many tools a search loads unless it asks for another number.
	DefaultLimit = 8
)

// description stays the same whatever tools are registered, so the declaration (and the
// cached prompt) does not change when MCP servers connect. It is pi's.
const description = "# Tool discovery\n\nSearches over deferred tool metadata with BM25 and exposes matching tools for the next model call.\n\n" +
	"Some of the tools, such as tools of MCP servers, may not have been provided to you upfront, and you should use this tool (`" +
	ToolName + "`) to search for the required tools. For MCP tool discovery, always use `" + ToolName + "`."

var schema = json.RawMessage(`{"type":"object","properties":{` +
	`"query":{"type":"string","description":"Search query for deferred tools."},` +
	`"limit":{"type":"number","description":"Maximum number of tools to return. Defaults to 8."}},` +
	`"required":["query"]}`)

// Extension registers tool_search. One value can serve several agents: each gets its own
// state in Setup.
type Extension struct{}

// New returns the extension.
func New() *Extension { return &Extension{} }

// Name implements contract.Extension.
func (*Extension) Name() string { return "toolsearch" }

// Setup implements contract.Extension: it registers the tool and the PrepareRequest hook that
// declares what searches loaded.
func (*Extension) Setup(api contract.ExtensionAPI) error {
	s := &searcher{tools: api.Tools()}
	if err := api.Tools().Add(s.tool()); err != nil {
		return err
	}
	api.PrepareRequest(s.prepare)
	return nil
}

// Query is one search a Selector is asked to answer.
type Query struct {
	// Text is the model's query.
	Text string
	// Candidates are the hidden tools not declared or loaded yet, in registry order.
	Candidates []contract.ToolSpec
	// Limit is the most tools the search may load.
	Limit int
	// CallID is the tool_search call's ID.
	CallID string
}

// Selector chooses the tools for a search by what they do rather than by the words they share
// with the query: the decision layer's tools hook asks its classifier about each candidate
// (D-110). It returns the names to load, best first, and ok false to leave the search to the
// BM25 ranking (the hook is in shadow mode, its backend failed, or it found nothing). Names that
// are not candidates are ignored.
type Selector func(ctx context.Context, q Query) (names []string, ok bool)

// searcher is one agent's tool_search.
type searcher struct {
	tools contract.ToolRegistry

	mu      sync.Mutex
	active  map[string]bool // the tools the last request declared
	pending []string        // tools found since then, declared from the next request
	sel     Selector        // nil: BM25 only
}

// details is the result's structured data.
type details struct {
	// Loaded are the tools this call loaded.
	Loaded []string `json:"loaded"`
}

type params struct {
	Query string   `json:"query"`
	Limit *float64 `json:"limit,omitempty"`
}

// searchTool is tool_search as a contract.Tool. It implements the interface itself, without
// the tool package, so this package stays below the decision hooks (decide/tools) that rank
// with it.
type searchTool struct{ s *searcher }

func (s *searcher) tool() contract.Tool { return searchTool{s} }

// Spec implements contract.Tool.
func (searchTool) Spec() contract.ToolSpec {
	return contract.ToolSpec{Name: ToolName, Description: description, InputSchema: schema, Exposure: contract.ExposureDeferred}
}

// SetSelector makes searches ask sel first (D-110). The decision layer, which this package may
// not import, finds the tool in the registry and calls it; nil goes back to BM25 only.
func (t searchTool) SetSelector(sel Selector) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.s.sel = sel
}

// Concurrency implements contract.Tool: searches only read the registry and add to a list.
func (searchTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyShared}
}

// Execute implements contract.Tool.
func (t searchTool) Execute(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
	var p params
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return contract.ToolResult{}, fmt.Errorf("invalid arguments for %s: %w", ToolName, err)
	}
	if strings.TrimSpace(p.Query) == "" {
		return contract.ToolResult{}, errors.New("query must not be empty")
	}
	limit := DefaultLimit
	if p.Limit != nil {
		if *p.Limit <= 0 || *p.Limit != math.Trunc(*p.Limit) || *p.Limit > math.MaxInt32 {
			return contract.ToolResult{}, errors.New("limit must be a positive integer")
		}
		limit = int(*p.Limit)
	}
	callID := ""
	if tc != nil {
		callID = tc.ToolCallID
	}
	found := t.s.search(ctx, p.Query, limit, callID)
	loaded := make([]string, len(found))
	text := "No matching tools found."
	if len(found) > 0 {
		var b strings.Builder
		plural := "s"
		if len(found) == 1 {
			plural = ""
		}
		fmt.Fprintf(&b, "Loaded %d tool%s. They are available from your next call:", len(found), plural)
		for i, spec := range found {
			loaded[i] = spec.Name
			first, _, _ := strings.Cut(strings.TrimSpace(spec.Description), "\n")
			fmt.Fprintf(&b, "\n- %s: %s", spec.Name, strings.TrimSuffix(first, "\r"))
		}
		text = b.String()
	}
	data, err := json.Marshal(details{Loaded: loaded})
	if err != nil {
		return contract.ToolResult{}, err
	}
	return contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: text}}, Details: data}, nil
}

// candidates are the hidden tools not declared or loaded yet. The caller holds s.mu.
func (s *searcher) candidates() []contract.ToolSpec {
	var out []contract.ToolSpec
	for _, spec := range s.tools.Specs() {
		if spec.Exposure == contract.ExposureDeferred && spec.Name != ToolName && !s.active[spec.Name] && !slices.Contains(s.pending, spec.Name) {
			out = append(out, spec)
		}
	}
	return out
}

// search finds the candidates for the query, with the Selector when there is one and it answers,
// else with the BM25 ranking, and marks them to be declared. The Selector is called without the
// lock held: it may ask a classifier over the network.
func (s *searcher) search(ctx context.Context, query string, limit int, callID string) []contract.ToolSpec {
	s.mu.Lock()
	cands := s.candidates()
	sel := s.sel
	s.mu.Unlock()

	byName := make(map[string]contract.ToolSpec, len(cands))
	for _, spec := range cands {
		byName[spec.Name] = spec
	}
	var names []string
	if sel != nil && len(cands) > 0 {
		if got, ok := sel(ctx, Query{Text: query, Candidates: cands, Limit: limit, CallID: callID}); ok {
			for _, name := range got {
				if _, ok := byName[name]; ok && !slices.Contains(names, name) && len(names) < limit {
					names = append(names, name)
				}
			}
		}
	}
	if len(names) == 0 {
		docs := make([]Document, len(cands))
		for i, spec := range cands {
			docs[i] = NewDocument(spec, nil)
		}
		for _, m := range (Ranker{}).Rank(query, docs, limit) {
			names = append(names, m.Name)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contract.ToolSpec
	for _, name := range names {
		if s.active[name] || slices.Contains(s.pending, name) { // loaded by a search that ran meanwhile
			continue
		}
		s.pending = append(s.pending, name)
		out = append(out, byName[name])
	}
	return out
}

// prepare declares the tools searches loaded, and tool_search itself while there are hidden
// tools left to find. It only adds.
func (s *searcher) prepare(_ context.Context, st *contract.RequestState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range s.pending {
		if _, ok := s.tools.Get(name); ok && !slices.Contains(st.ActiveTools, name) {
			st.ActiveTools = append(st.ActiveTools, name)
		}
	}
	s.pending = nil
	s.active = make(map[string]bool, len(st.ActiveTools))
	for _, name := range st.ActiveTools {
		s.active[name] = true
	}
	if !s.active[ToolName] && len(s.candidates()) > 0 {
		st.ActiveTools = append(st.ActiveTools, ToolName)
		s.active[ToolName] = true
	}
	return nil
}
