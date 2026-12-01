package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/mcp"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/toolsearch"
)

// serverEnv makes the test binary run testServer on stdio instead of the tests.
const serverEnv = "LARP_MCP_TEST_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(serverEnv) != "" {
		if err := newServer().Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv("LARP_TOOL_EVAL_MODEL") != "" {
		// The live eval opens real providers, whose Bifrost workers live for the process.
		os.Exit(m.Run())
	}
	larptest.VerifyNoLeaks(m)
}

type echoArgs struct {
	Text string `json:"text" jsonschema:"what to repeat"`
}

// newServer is the test server: echo repeats text, sleep waits, crash exits the process (on
// stdio) and fail returns an error result.
func newServer() *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "echo", Description: "Repeat the text."}, func(_ context.Context, _ *sdk.CallToolRequest, in echoArgs) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo: " + in.Text}}}, nil, nil
	})
	sdk.AddTool(s, &sdk.Tool{Name: "sleep", Description: "Wait a long time."}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
		select {
		case <-time.After(time.Minute):
		case <-ctx.Done():
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "woke"}}}, nil, nil
	})
	sdk.AddTool(s, &sdk.Tool{Name: "crash", Description: "Stop the server process."}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		os.Exit(3)
		return nil, nil, nil
	})
	sdk.AddTool(s, &sdk.Tool{Name: "fail", Description: "Always fails."}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return nil, nil, errors.New("the repository does not exist")
	})
	return s
}

// stdio is a server entry that starts this test binary as the test server.
func stdio(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"command": exe, "env": map[string]string{serverEnv: "1"}})
	return string(data)
}

// inMemory dials an in-process test server for every connection, counting them.
type inMemory struct {
	mu    sync.Mutex
	dials int
	wg    sync.WaitGroup
}

func (m *inMemory) dial(ctx context.Context, _ mcp.Server) (sdk.Transport, error) {
	m.mu.Lock()
	m.dials++
	m.mu.Unlock()
	client, server := sdk.NewInMemoryTransports()
	ss, err := newServer().Connect(ctx, server, nil)
	if err != nil {
		return nil, err
	}
	m.wg.Add(1)
	go func() { defer m.wg.Done(); _ = ss.Wait() }()
	return client, nil
}

func (m *inMemory) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dials
}

type world struct {
	t       *testing.T
	home    string
	project string
	reg     *tool.Registry
	exts    []contract.Extension
	asked   []contract.ApprovalRequest
	answer  contract.ApprovalChoice
	dial    func(context.Context, mcp.Server) (sdk.Transport, error)
}

func newWorld(t *testing.T) *world {
	reg, err := tool.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return &world{t: t, home: t.TempDir(), project: t.TempDir(), reg: reg, answer: contract.AllowOnce}
}

func (w *world) global(servers string) {
	write(w.t, filepath.Join(w.home, mcp.FileName), `{"mcpServers": {`+servers+`}}`)
}

func (w *world) local(servers string) {
	write(w.t, filepath.Join(w.project, ".larp", mcp.FileName), `{"mcpServers": {`+servers+`}}`)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (w *world) approve(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	w.asked = append(w.asked, req)
	return contract.ApprovalResponse{Choice: w.answer, Rule: req.Rule}, nil
}

// agent builds an agent with the MCP extension (and any in w.exts) on provider p.
func (w *world) agent(p contract.Provider, withApprover bool) *agent.Agent {
	w.t.Helper()
	opts := mcp.Options{Home: w.home, Project: w.project, Dial: w.dial, ConnectWait: 20 * time.Second}
	if withApprover {
		opts.Approver = contract.ApproverFunc(w.approve)
	}
	exts := append([]contract.Extension{mcp.New(opts)}, w.exts...)
	a, err := agent.New(agent.Options{Provider: p, Tools: w.reg, CWD: w.project, Extensions: exts})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(a.Close)
	return a
}

func run(t *testing.T, a *agent.Agent, prompt string) {
	t.Helper()
	r, err := a.PromptText(context.Background(), prompt)
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
}

func declared(req *contract.Request) []string {
	var out []string
	for _, s := range contract.CurrentTools(req.Messages) {
		out = append(out, s.Name)
	}
	return out
}

func results(a *agent.Agent) []*contract.ToolResultMessage {
	var out []*contract.ToolResultMessage
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			out = append(out, tr)
		}
	}
	return out
}

func registered(reg *tool.Registry) []string {
	var out []string
	for _, s := range reg.Specs() {
		out = append(out, s.Name+":"+string(s.Exposure))
	}
	return out
}

// A stdio server's tools are registered hidden, found through tool_search and called; the
// process stops when the agent closes.
func TestStdioServerToolsAreFoundAndCalled(t *testing.T) {
	w := newWorld(t)
	w.global(`"test": ` + stdio(t))
	w.exts = []contract.Extension{toolsearch.New()}
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall(toolsearch.ToolName, `{"query":"repeat text"}`).Build(),
		larptest.Turn().ToolCall("mcp__test__echo", `{"text":"hi"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := w.agent(m, true)
	run(t, a, "go")
	got := registered(w.reg)
	slices.Sort(got)
	if !slices.Equal(got, []string{
		"mcp__test__crash:deferred", "mcp__test__echo:deferred", "mcp__test__fail:deferred", "mcp__test__sleep:deferred", "tool_search:deferred",
	}) {
		t.Errorf("registered %q", got)
	}
	reqs := m.Requests()
	if got := declared(reqs[0]); !slices.Equal(got, []string{toolsearch.ToolName}) {
		t.Errorf("first request declares %q", got)
	}
	if got := declared(reqs[1]); !slices.Contains(got, "mcp__test__echo") {
		t.Errorf("after the search %q", got)
	}
	res := results(a)
	if len(res) != 2 || res[1].Content.Text() != "echo: hi" || res[1].IsError || string(res[1].Details) != `{"server":"test","tool":"echo"}` {
		t.Fatalf("results %+v", res)
	}
	if len(w.asked) != 0 {
		t.Errorf("a global server was asked about: %+v", w.asked)
	}
}

// The tool's declaration is the server's: description and input schema.
func TestToolDeclaration(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"test": {"command": "unused", "exposure": "direct", "description": "Test tools"}`)
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	run(t, w.agent(m, true), "go")
	echo, ok := w.reg.Get("mcp__test__echo")
	if !ok {
		t.Fatal("not registered")
	}
	spec := echo.Spec()
	var schema map[string]any
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	props, _ := schema["properties"].(map[string]any)
	text, _ := props["text"].(map[string]any)
	if spec.Description != "Repeat the text." || schema["type"] != "object" || text["description"] != "what to repeat" || spec.Exposure != "" {
		t.Errorf("spec %s %s %q", spec.Description, spec.InputSchema, spec.Exposure)
	}
	// Direct tools are declared from the first request.
	if got := declared(m.Requests()[0]); !slices.Contains(got, "mcp__test__echo") {
		t.Errorf("declared %q", got)
	}
}

func TestHiddenAndDisabledServers(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"hidden": {"command": "x", "exposure": "hidden"}, "off": {"command": "x", "enabled": false}`)
	run(t, w.agent(larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), true), "go")
	if got := registered(w.reg); len(got) != 0 {
		t.Errorf("registered %q", got)
	}
	if mem.count() != 1 {
		t.Errorf("%d connections, want 1 (the hidden server only)", mem.count())
	}
}

// Every MCP call goes through the permission layer like any tool.
func TestCallsGoThroughThePermissionLayer(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"test": {"command": "x", "exposure": "direct"}`)
	layer, err := permission.New(permission.Options{Config: permission.Config{Mode: permission.ModeAsk, Deny: []string{"mcp__test__fail"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.exts = []contract.Extension{layer}
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("mcp__test__echo", `{"text":"a"}`).ToolCall("mcp__test__fail", `{}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	var asked []string
	opts := mcp.Options{Home: w.home, Project: w.project, Dial: w.dial, ConnectWait: 20 * time.Second}
	a, err := agent.New(agent.Options{
		Provider: m, Tools: w.reg, CWD: w.project, Extensions: []contract.Extension{mcp.New(opts), layer},
		Approver: contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			asked = append(asked, req.ToolName)
			return contract.ApprovalResponse{Choice: contract.Deny}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	run(t, a, "go")
	if !slices.Equal(asked, []string{"mcp__test__echo"}) {
		t.Errorf("asked about %q", asked)
	}
	res := results(a)
	if len(res) != 2 || !res[0].IsError || !res[1].IsError || strings.Contains(res[0].Content.Text(), "echo: a") {
		t.Errorf("results %+v", res)
	}
	if !strings.Contains(strings.ToLower(res[1].Content.Text()), "deny") && !strings.Contains(strings.ToLower(res[1].Content.Text()), "block") {
		t.Errorf("the deny rule: %q", res[1].Content.Text())
	}
}

// A server's error result is an error for the model, not a failed run.
func TestServerErrorIsAToolError(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"test": {"command": "x", "exposure": "direct"}`)
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("mcp__test__fail", `{}`).Build(), larptest.Turn().Text("done").Build())
	a := w.agent(m, true)
	run(t, a, "go")
	res := results(a)[0]
	if !res.IsError || !strings.Contains(res.Content.Text(), "the repository does not exist") {
		t.Errorf("%+v %q", res.IsError, res.Content.Text())
	}
}

// A call that takes longer than the server's timeout is an error; the server keeps working.
func TestTimeoutIsAToolError(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"test": {"command": "x", "exposure": "direct", "timeout": 0.3}`)
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("mcp__test__sleep", `{}`).Build(),
		larptest.Turn().ToolCall("mcp__test__echo", `{"text":"still here"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := w.agent(m, true)
	start := time.Now()
	run(t, a, "go")
	if time.Since(start) > 20*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	res := results(a)
	if !res[0].IsError || !strings.Contains(res[0].Content.Text(), "timed out after 300ms") {
		t.Errorf("timeout %q", res[0].Content.Text())
	}
	if res[1].IsError || res[1].Content.Text() != "echo: still here" {
		t.Errorf("after the timeout %q", res[1].Content.Text())
	}
	if mem.count() != 1 {
		t.Errorf("%d connections", mem.count())
	}
}

// A server process that dies makes that call an error; the next call starts it again.
func TestCrashedServerIsRestarted(t *testing.T) {
	w := newWorld(t)
	w.global(`"test": ` + strings.TrimSuffix(stdio(t), "}") + `, "exposure": "direct"}`)
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("mcp__test__crash", `{}`).Build(),
		larptest.Turn().ToolCall("mcp__test__echo", `{"text":"back"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := w.agent(m, true)
	run(t, a, "go")
	res := results(a)
	if len(res) != 2 || !res[0].IsError || !strings.Contains(res[0].Content.Text(), `MCP server "test"`) {
		t.Fatalf("crash result %+v", res)
	}
	if res[1].IsError || res[1].Content.Text() != "echo: back" {
		t.Errorf("after the restart %q", res[1].Content.Text())
	}
}

// A server that cannot start is reported, not a failed run, and its tools are simply absent.
func TestServerThatCannotStart(t *testing.T) {
	w := newWorld(t)
	w.global(`"missing": {"command": "larp-no-such-mcp-server-binary"}`)
	logs := &syncBuf{}
	opts := mcp.Options{Home: w.home, Project: w.project, Logger: slog.New(slog.NewTextHandler(logs, nil))}
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	a, err := agent.New(agent.Options{Provider: m, Tools: w.reg, CWD: w.project, Extensions: []contract.Extension{mcp.New(opts)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	run(t, a, "go")
	if len(w.reg.Specs()) != 0 || !strings.Contains(logs.String(), `MCP server \"missing\"`) && !strings.Contains(logs.String(), `MCP server "missing"`) {
		t.Errorf("logs %s", logs.String())
	}
}

func TestStreamableHTTPServer(t *testing.T) {
	var gotAuth string
	var mu sync.Mutex
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return newServer() }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		mu.Unlock()
		handler.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("LARP_MCP_TEST_TOKEN", "s3cret")
	w := newWorld(t)
	w.global(fmt.Sprintf(`"web": {"url": %q, "headers": {"Authorization": "Bearer ${LARP_MCP_TEST_TOKEN}"}, "exposure": "direct"}`, srv.URL))
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("mcp__web__echo", `{"text":"over http"}`).Build(), larptest.Turn().Text("done").Build())
	a := w.agent(m, true)
	run(t, a, "go")
	if res := results(a)[0]; res.IsError || res.Content.Text() != "echo: over http" {
		t.Errorf("%+v %q", res.IsError, res.Content.Text())
	}
	a.Close()
	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer s3cret" {
		t.Errorf("Authorization %q", gotAuth)
	}
}

// The project's own servers start only after the person approves them; "always" is
// remembered until the file changes.
func TestProjectServersNeedApproval(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.local(`"proj": {"command": "./tool", "args": ["--serve"], "exposure": "direct"}`)
	hi := func() *larptest.MockProvider { return larptest.NewMockProvider(larptest.Turn().Text("hi").Build()) }

	// Denied: nothing starts.
	w.answer = contract.Deny
	run(t, w.agent(hi(), true), "go")
	if len(w.asked) != 1 || mem.count() != 0 || len(w.reg.Specs()) != 0 {
		t.Fatalf("asked %d, %d connections, tools %q", len(w.asked), mem.count(), registered(w.reg))
	}
	req := w.asked[0]
	if req.Tier != "high" || !strings.Contains(req.Message, "proj: ./tool --serve") || !strings.Contains(req.Message, filepath.Join(".larp", "mcp.json")) ||
		!slices.Contains(req.Options, contract.AllowAlways) {
		t.Errorf("request %+v", req)
	}

	// Allowed always: started, and not asked again in the next session.
	w.answer = contract.AllowAlways
	w.reg, _ = tool.NewRegistry()
	run(t, w.agent(hi(), true), "go")
	w.reg, _ = tool.NewRegistry()
	run(t, w.agent(hi(), true), "go")
	if len(w.asked) != 2 || mem.count() != 2 {
		t.Errorf("asked %d times, %d connections", len(w.asked), mem.count())
	}

	// A changed file is asked about again.
	w.local(`"proj": {"command": "./other-tool", "exposure": "direct"}`)
	w.reg, _ = tool.NewRegistry()
	run(t, w.agent(hi(), true), "go")
	if len(w.asked) != 3 {
		t.Errorf("asked %d times after the change", len(w.asked))
	}

	// Without anyone to ask (print mode, larp-rpc), project servers are skipped.
	w.local(`"proj": {"command": "./third-tool", "exposure": "direct"}`)
	w.reg, _ = tool.NewRegistry()
	before := mem.count()
	run(t, w.agent(hi(), false), "go")
	if mem.count() != before {
		t.Error("a project server started without approval")
	}
}

// Global servers do not need approval even when a project file exists.
func TestOnlyProjectServersAreAskedAbout(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	w.global(`"global": {"command": "x", "exposure": "direct"}`)
	w.local(`"global": {"exposure": "deferred"}`) // an override starts nothing
	run(t, w.agent(larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), true), "go")
	if len(w.asked) != 0 || mem.count() != 1 {
		t.Errorf("asked %d, %d connections", len(w.asked), mem.count())
	}
	if spec, ok := w.reg.Get("mcp__global__echo"); !ok || spec.Spec().Exposure != contract.ExposureDeferred {
		t.Error("the override's exposure was not applied")
	}
}

// Tool names that clash get a hash suffix instead of failing.
func TestNameClashWithAnotherTool(t *testing.T) {
	w := newWorld(t)
	mem := &inMemory{}
	w.dial = mem.dial
	taken := tool.New(contract.ToolSpec{Name: "mcp__test__echo", Description: "Someone else's.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("other"), nil
		})
	if err := w.reg.Add(taken); err != nil {
		t.Fatal(err)
	}
	w.global(`"test": {"command": "x"}`)
	run(t, w.agent(larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), true), "go")
	var renamed bool
	for _, s := range w.reg.Specs() {
		if strings.HasPrefix(s.Name, "mcp__test__echo_") && s.Description == "Repeat the text." {
			renamed = true
		}
	}
	if !renamed {
		t.Errorf("registered %q", registered(w.reg))
	}
}

// syncBuf collects log output written from several goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The server process has exited once the agent is closed.
func TestServerProcessStopsWhenTheAgentCloses(t *testing.T) {
	w := newWorld(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var cmd *exec.Cmd
	w.dial = func(context.Context, mcp.Server) (sdk.Transport, error) {
		cmd = exec.Command(exe)
		cmd.Env = append(os.Environ(), serverEnv+"=1")
		return &sdk.CommandTransport{Command: cmd}, nil
	}
	w.global(`"test": {"command": "unused", "exposure": "direct"}`)
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("mcp__test__echo", `{"text":"x"}`).Build(), larptest.Turn().Text("done").Build())
	a := w.agent(m, true)
	run(t, a, "go")
	if cmd == nil || cmd.Process == nil || cmd.ProcessState != nil {
		t.Fatal("the server was not running during the session")
	}
	a.Close()
	if cmd.ProcessState == nil {
		t.Error("the server process is still running after Close")
	}
}

// A tool the server marks read-only or idempotent may be retried after a temporary failure.
func TestRetrySafeFollowsTheServersHints(t *testing.T) {
	w := newWorld(t)
	w.dial = func(ctx context.Context, _ mcp.Server) (sdk.Transport, error) {
		s := sdk.NewServer(&sdk.Implementation{Name: "hints", Version: "1"}, nil)
		handler := func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{}, nil, nil
		}
		sdk.AddTool(s, &sdk.Tool{Name: "read", Description: "Reads.", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, handler)
		sdk.AddTool(s, &sdk.Tool{Name: "put", Description: "Puts.", Annotations: &sdk.ToolAnnotations{IdempotentHint: true}}, handler)
		sdk.AddTool(s, &sdk.Tool{Name: "send", Description: "Sends."}, handler)
		client, server := sdk.NewInMemoryTransports()
		ss, err := s.Connect(ctx, server, nil)
		if err != nil {
			return nil, err
		}
		go func() { _ = ss.Wait() }()
		return client, nil
	}
	w.global(`"h": {"command": "x"}`)
	run(t, w.agent(larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), true), "go")
	for name, want := range map[string]bool{"mcp__h__read": true, "mcp__h__put": true, "mcp__h__send": false} {
		tl, ok := w.reg.Get(name)
		rs, isRS := tl.(interface{ RetrySafe() bool })
		if !ok || !isRS || rs.RetrySafe() != want {
			t.Errorf("%s: registered %v, RetrySafe %v", name, ok, isRS && rs.RetrySafe())
		}
	}
}
