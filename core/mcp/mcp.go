// Package mcp connects larp to MCP servers (PLAN D3): stdio programs and streamable HTTP
// endpoints listed in $LARP_HOME/mcp.json and a project's .larp/mcp.json, in the mcpServers
// shape pi and other MCP clients share. Each server's tools are registered as
// mcp__<server>__<tool>, deferred by default so tool_search finds them, and run like any tool:
// through the permission layer, with a server's failure or timeout as an error result.
//
// A project's own servers start programs the repository chose, so they start only after the
// person approves them; "always" is remembered until the file changes. Servers connect when
// the first request is prepared and stop when the agent's session ends.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultConnectWait is how long the first request waits for servers to connect. Slower
// servers keep connecting; their tools appear in a later request.
const DefaultConnectWait = 10 * time.Second

// Options configures the extension.
type Options struct {
	// Home is $LARP_HOME: mcp.json and the remembered project approvals.
	Home string
	// Project is the project directory, whose .larp/mcp.json may add servers. Empty reads none.
	Project string
	// Approver asks the person about the project's servers. Nil skips them, with a warning.
	Approver contract.Approver
	// Logger receives configuration problems and connection failures. Nil discards them.
	Logger *slog.Logger
	// ConnectWait bounds how long the first request waits for servers; 0 means
	// DefaultConnectWait.
	ConnectWait time.Duration
	// Dial makes the transport for a server. Nil starts the command or reaches the URL; tests
	// and hosts with their own transports set it.
	Dial func(ctx context.Context, s Server) (sdk.Transport, error)
}

// Extension connects the configured MCP servers. One value can serve several agents: each
// gets its own connections.
type Extension struct{ opts Options }

// New returns the extension.
func New(opts Options) *Extension {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.ConnectWait <= 0 {
		opts.ConnectWait = DefaultConnectWait
	}
	if opts.Dial == nil {
		logger := opts.Logger
		opts.Dial = func(_ context.Context, s Server) (sdk.Transport, error) { return dial(s, logger), nil }
	}
	return &Extension{opts: opts}
}

// Name implements contract.Extension.
func (*Extension) Name() string { return "mcp" }

// Setup implements contract.Extension. It reads the configuration; servers connect when the
// first request is prepared.
func (e *Extension) Setup(api contract.ExtensionAPI) error {
	cfg := Load(e.opts.Home, e.opts.Project)
	for _, msg := range cfg.Errors {
		e.opts.Logger.Warn("mcp.json: " + msg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &manager{opts: e.opts, cfg: cfg, tools: api.Tools(), cwd: api.CWD(), ctx: ctx, cancel: cancel}
	api.PrepareRequest(m.prepare)
	api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error { m.close(); return nil })
	return nil
}

// manager holds one agent's connections.
type manager struct {
	opts   Options
	cfg    Config
	tools  contract.ToolRegistry
	cwd    string
	ctx    context.Context // cancelled when the session ends
	cancel context.CancelFunc

	start     sync.Once
	project   sync.Once
	projectOK bool
	wg        sync.WaitGroup
	mu        sync.Mutex
	servers   []*server
	closed    bool
}

// prepare connects the servers before the first request, waiting at most ConnectWait. That
// request was put together before the servers connected, so the direct tools registered by
// then are added to it; later requests declare them on their own.
func (m *manager) prepare(ctx context.Context, st *contract.RequestState) error {
	first := false
	m.start.Do(func() {
		first = true
		var started []*server
		for _, s := range m.cfg.Servers {
			if !s.Enabled || (s.Project && !m.projectAllowed(ctx)) {
				continue
			}
			if s.Command != "" && s.Dir == "" {
				s.Dir = m.cwd // stdio servers start in the session's directory
			}
			srv := &server{cfg: s, m: m, ready: make(chan struct{})}
			m.mu.Lock()
			if m.closed {
				m.mu.Unlock()
				return
			}
			m.servers = append(m.servers, srv)
			m.wg.Add(1)
			m.mu.Unlock()
			started = append(started, srv)
			go func() {
				defer m.wg.Done()
				srv.connectAndRegister()
			}()
		}
		timer := time.NewTimer(m.opts.ConnectWait)
		defer timer.Stop()
		for _, srv := range started {
			select {
			case <-srv.ready:
			case <-timer.C:
				return
			case <-ctx.Done():
				return
			}
		}
	})
	if first {
		for _, spec := range m.tools.Specs() {
			if t, ok := m.tools.Get(spec.Name); ok && spec.Exposure != contract.ExposureDeferred && !slices.Contains(st.ActiveTools, spec.Name) {
				if _, ours := t.(*mcpTool); ours {
					st.ActiveTools = append(st.ActiveTools, spec.Name)
				}
			}
		}
	}
	return nil
}

// projectAllowed reports, deciding once per agent, whether the project's servers may start:
// allowed for good before (for this content of the file), or approved by the person now.
func (m *manager) projectAllowed(ctx context.Context) bool {
	m.project.Do(func() { m.projectOK = m.askProject(ctx) })
	return m.projectOK
}

func (m *manager) askProject(ctx context.Context) bool {
	if m.cfg.ProjectFile == "" {
		return false
	}
	if trusted(m.opts.Home, m.opts.Project, m.cfg.ProjectDigest) {
		return true
	}
	if m.opts.Approver == nil {
		m.opts.Logger.Warn("the project's MCP servers need your approval and no one can be asked here; they are not started", "file", m.cfg.ProjectFile)
		return false
	}
	var lines []string
	for _, s := range m.cfg.Servers {
		if s.Project && s.Enabled {
			what := s.URL
			if s.Command != "" {
				what = strings.Join(append([]string{s.Command}, s.Args...), " ")
			}
			lines = append(lines, s.Name+": "+what)
		}
	}
	resp, err := m.opts.Approver.Approve(ctx, contract.ApprovalRequest{
		ToolName: "mcp",
		Title:    "Start the MCP servers this project defines?",
		Message:  "The repository chose these programs and addresses (" + m.cfg.ProjectFile + "):\n" + strings.Join(lines, "\n"),
		Tier:     "high",
		Options:  []contract.ApprovalChoice{contract.AllowOnce, contract.AllowAlways, contract.Deny},
		Rule:     "MCP servers of this project",
	})
	switch {
	case err != nil:
		m.opts.Logger.Warn("the project's MCP servers could not be approved; they are not started", "err", err)
		return false
	case resp.Choice == contract.AllowAlways:
		if err := trust(m.opts.Home, m.opts.Project, m.cfg.ProjectDigest); err != nil {
			m.opts.Logger.Warn("could not remember the approval of the project's MCP servers", "err", err)
		}
		return true
	}
	return resp.Choice == contract.AllowOnce
}

// close stops every server.
func (m *manager) close() {
	m.mu.Lock()
	m.closed = true
	servers := slices.Clone(m.servers)
	m.mu.Unlock()
	m.cancel()
	m.wg.Wait()
	for _, srv := range servers {
		srv.disconnect()
	}
}

// server is one connection, made again after the server dies.
type server struct {
	cfg   Server
	m     *manager
	ready chan struct{} // closed after the first connection attempt

	mu      sync.Mutex
	session *sdk.ClientSession
	dead    chan struct{} // closed when the session ends
}

// connectAndRegister connects and registers the server's tools.
func (s *server) connectAndRegister() {
	defer close(s.ready)
	s.mu.Lock()
	cs, err := s.connectLocked(s.m.ctx)
	s.mu.Unlock()
	if err != nil {
		if s.m.ctx.Err() == nil {
			s.m.opts.Logger.Warn(fmt.Sprintf("MCP server %q did not start: %v", s.cfg.Name, err))
		}
		return
	}
	if s.cfg.Exposure == ExposureHidden {
		return
	}
	for t, err := range cs.Tools(s.m.ctx, nil) {
		if err != nil {
			s.m.opts.Logger.Warn(fmt.Sprintf("MCP server %q: listing its tools failed: %v", s.cfg.Name, err))
			return
		}
		s.register(t)
	}
}

func (s *server) register(t *sdk.Tool) {
	reg := s.m.tools
	name := ToolName(s.cfg.Name, t.Name, func(n string) bool { _, ok := reg.Get(n); return ok })
	schema, err := inputSchema(t.InputSchema)
	if err != nil {
		s.m.opts.Logger.Warn(fmt.Sprintf("MCP server %q: tool %q skipped: %v", s.cfg.Name, t.Name, err))
		return
	}
	desc := strings.TrimSpace(t.Description)
	if desc == "" {
		desc = t.Title
	}
	if desc == "" && t.Annotations != nil {
		desc = t.Annotations.Title
	}
	if desc == "" {
		desc = fmt.Sprintf("MCP tool %s from server %s", t.Name, s.cfg.Name)
	}
	spec := contract.ToolSpec{Name: name, Description: desc, InputSchema: schema}
	if s.cfg.Exposure == ExposureDeferred {
		spec.Exposure = contract.ExposureDeferred
	}
	safe := t.Annotations != nil && (t.Annotations.ReadOnlyHint || t.Annotations.IdempotentHint)
	if err := reg.Add(&mcpTool{spec: spec, srv: s, tool: t.Name, retrySafe: safe}); err != nil {
		s.m.opts.Logger.Warn(fmt.Sprintf("MCP server %q: tool %q skipped: %v", s.cfg.Name, t.Name, err))
	}
}

// inputSchema is the tool's schema as an object schema (pi's normalizeMcpInputSchema).
func inputSchema(raw any) (json.RawMessage, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		m = map[string]any{}
	}
	if _, ok := m["type"]; !ok {
		m["type"] = "object"
	}
	if _, ok := m["properties"]; !ok {
		m["properties"] = map[string]any{}
	}
	return json.Marshal(m)
}

// connectLocked starts a session. The caller holds s.mu.
func (s *server) connectLocked(ctx context.Context) (*sdk.ClientSession, error) {
	t, err := s.m.opts.Dial(ctx, s.cfg)
	if err != nil {
		return nil, err
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "larp", Version: contract.ContractVersion}, nil)
	cctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	cs, err := client.Connect(cctx, t, nil)
	if err != nil {
		return nil, err
	}
	dead := make(chan struct{})
	go func() { _ = cs.Wait(); close(dead) }()
	s.session, s.dead = cs, dead
	return cs, nil
}

// current returns a live session, connecting again when the last one ended.
func (s *server) current(ctx context.Context) (*sdk.ClientSession, chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		select {
		case <-s.dead:
			_ = s.session.Close()
			s.session = nil
		default:
			return s.session, s.dead, nil
		}
	}
	if s.m.ctx.Err() != nil {
		return nil, nil, errors.New("the session has ended")
	}
	cs, err := s.connectLocked(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cs, s.dead, nil
}

func (s *server) disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		_ = s.session.Close()
		<-s.dead
		s.session = nil
	}
}

// mcpTool is one server tool as a contract.Tool.
type mcpTool struct {
	spec contract.ToolSpec
	srv  *server
	tool string // the name the server knows
	// retrySafe is the server's word that the tool only reads, or gives the same result when
	// repeated (its readOnlyHint or idempotentHint).
	retrySafe bool
}

// RetrySafe reports whether a call may be repeated after a temporary failure (decide's errors
// hook retries such calls once).
func (t *mcpTool) RetrySafe() bool { return t.retrySafe }

// Spec implements contract.Tool.
func (t *mcpTool) Spec() contract.ToolSpec { return t.spec }

// Concurrency lets calls run side by side: MCP servers answer requests concurrently.
func (t *mcpTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyShared}
}

// Execute calls the tool. A server that cannot be reached, dies or times out is an error
// result; the next call connects again.
func (t *mcpTool) Execute(ctx context.Context, args json.RawMessage, _ *contract.ToolContext) (contract.ToolResult, error) {
	name := t.srv.cfg.Name
	cs, dead, err := t.srv.current(ctx)
	if err != nil {
		return contract.ToolResult{}, fmt.Errorf("MCP server %q is not available: %w", name, err)
	}
	callCtx, cancel := context.WithTimeout(ctx, t.srv.cfg.Timeout)
	defer cancel()
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	res, err := cs.CallTool(callCtx, &sdk.CallToolParams{Name: t.tool, Arguments: args})
	if err == nil {
		return convert(name, t.tool, res), nil
	}
	switch {
	case ctx.Err() != nil:
		return contract.ToolResult{}, ctx.Err()
	case errors.Is(callCtx.Err(), context.DeadlineExceeded):
		return contract.ToolResult{}, fmt.Errorf("MCP tool %s/%s timed out after %s", name, t.tool, t.srv.cfg.Timeout)
	}
	select {
	case <-dead:
		return contract.ToolResult{}, fmt.Errorf("MCP server %q stopped during the call (%w); it is started again on the next call", name, err)
	case <-time.After(100 * time.Millisecond): // a dying connection can fail the call just before it ends
	}
	select {
	case <-dead:
		return contract.ToolResult{}, fmt.Errorf("MCP server %q stopped during the call (%w); it is started again on the next call", name, err)
	default:
	}
	return contract.ToolResult{}, fmt.Errorf("MCP tool %s/%s failed: %w", name, t.tool, err)
}

// dial starts the server's command or reaches its URL, with ${NAME} variables expanded.
func dial(s Server, logger *slog.Logger) sdk.Transport {
	var missing []string
	exp := func(v string) string {
		out, m := expand(v)
		missing = append(missing, m...)
		return out
	}
	defer func() {
		if len(missing) > 0 {
			logger.Warn(fmt.Sprintf("MCP server %q: variables not set (used as empty): %s", s.Name, strings.Join(missing, ", ")))
		}
	}()
	if s.URL != "" {
		headers := http.Header{}
		for k, v := range s.Headers {
			headers.Set(k, exp(v))
		}
		return &sdk.StreamableClientTransport{
			Endpoint:   s.URL,
			HTTPClient: &http.Client{Transport: headerTransport{headers: headers, next: http.DefaultTransport}},
		}
	}
	cmd := exec.Command(s.Command, s.Args...) //nolint:gosec // the person configured this command
	cmd.Dir = s.Dir
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, k+"="+exp(v))
	}
	return &sdk.CommandTransport{Command: cmd}
}

// headerTransport adds the configured headers to every request.
type headerTransport struct {
	headers http.Header
	next    http.RoundTripper
}

// RoundTrip implements http.RoundTripper.
func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.headers {
		r.Header[k] = v
	}
	return h.next.RoundTrip(r)
}
