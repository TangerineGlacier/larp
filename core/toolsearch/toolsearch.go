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

// searcher is one agent's tool_search.
type searcher struct {
	tools contract.ToolRegistry

	mu      sync.Mutex
	active  map[string]bool // the tools the last request declared
	pending []string        // tools found since then, declared from the next request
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

// Concurrency implements contract.Tool: searches only read the registry and add to a list.
func (searchTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyShared}
}

// Execute implements contract.Tool.
func (t searchTool) Execute(_ context.Context, args json.RawMessage, _ *contract.ToolContext) (contract.ToolResult, error) {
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
	found := t.s.search(p.Query, limit)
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

// search ranks the candidates and marks the matches to be declared.
func (s *searcher) search(query string, limit int) []contract.ToolSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	cands := s.candidates()
	docs := make([]Document, len(cands))
	byName := make(map[string]contract.ToolSpec, len(cands))
	for i, spec := range cands {
		docs[i] = NewDocument(spec, nil)
		byName[spec.Name] = spec
	}
	var out []contract.ToolSpec
	for _, m := range (Ranker{}).Rank(query, docs, limit) {
		s.pending = append(s.pending, m.Name)
		out = append(out, byName[m.Name])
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
