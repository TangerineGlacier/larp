package bifrostx_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// fasthttp (inside Bifrost) keeps one idle-connection cleaner per host (per client for providers
// that use a HostClient, such as Ollama) that exits on its own about ten seconds after the last
// request; it is not ours to stop.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m,
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*Client).mCleaner"),
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*HostClient).connsCleaner"))
}

const model = "claude-fake"

// client returns a client that sends Anthropic requests to f.
func client(t *testing.T, f *fakeAnthropic) *bifrostx.Client {
	t.Helper()
	c := bifrostx.New(bifrostx.Config{
		Keys:     map[string]string{"anthropic": "sk-test"},
		BaseURLs: map[string]string{"anthropic": f.URL},
	})
	t.Cleanup(c.Close)
	return c
}

func open(t *testing.T, c *bifrostx.Client) contract.Provider {
	t.Helper()
	p, err := c.Open("anthropic", model)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func collect(t *testing.T, ch <-chan contract.ProviderEvent) []contract.ProviderEvent {
	t.Helper()
	var out []contract.ProviderEvent
	timeout := time.After(30 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, e)
		case <-timeout:
			t.Fatal("the stream did not end")
		}
	}
}

func types(events []contract.ProviderEvent) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.StreamEventType()
	}
	return out
}

func userRequest(text string) *contract.Request {
	return &contract.Request{Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: text}}}}}
}

// A thinking + tool call reply becomes numbered blocks: the signature arrives on the thinking
// block's block_end, the tool call's arguments in fragments, then usage and done(toolUse).
func TestStreamThinkingAndToolCall(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) {
		return http.StatusOK, thinkingToolReply("Use the tool.", "sig-123", "toolu_1", "get_weather", `{"city":"Singapore"}`)
	})
	events := collect(t, open(t, client(t, f)).Stream(context.Background(), userRequest("weather?")))
	want := []string{"start", "thinking_delta", "block_end", "tool_call_start", "tool_call_args_delta", "tool_call_args_delta", "block_end", "usage", "done"}
	if got := types(events); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if e := events[2].(*contract.StreamBlockEnd); e.Index != 0 || e.Signature != "sig-123" {
		t.Errorf("thinking end %+v", e)
	}
	if e := events[3].(*contract.StreamToolCallStart); e.Index != 1 || e.ID != "toolu_1" || e.Name != "get_weather" {
		t.Errorf("tool start %+v", e)
	}
	args := events[4].(*contract.StreamToolCallArgsDelta).Delta + events[5].(*contract.StreamToolCallArgsDelta).Delta
	if args != `{"city":"Singapore"}` {
		t.Errorf("args %q", args)
	}
	u := events[7].(*contract.StreamUsage).Usage
	if *u.InputTokens != 120 || *u.OutputTokens != 64 {
		t.Errorf("usage %+v", u)
	}
	if d := events[8].(*contract.StreamDone); d.StopReason != contract.StopToolUse {
		t.Errorf("done %+v", d)
	}
}

// Through the real agent loop: the tool runs, and the second request replays the signed thinking,
// the tool call and its result, with the system prompt and the tool declared.
func TestAgentRunsTurnsThroughBifrost(t *testing.T) {
	f := newFakeAnthropic(t, func(n int, _ map[string]any) (int, []sse) {
		if n == 1 {
			return http.StatusOK, thinkingToolReply("Use the tool.", "sig-123", "toolu_1", "get_weather", `{"city":"Singapore"}`)
		}
		return http.StatusOK, textReply("31°C in Singapore.")
	})
	type args struct {
		City string `json:"city"`
	}
	weather := tool.New(contract.ToolSpec{
		Name: "get_weather", Description: "Current weather.",
		InputSchema: []byte(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`),
	}, func(_ context.Context, a args, _ *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text("31°C in " + a.City), nil
	})
	reg, err := tool.NewRegistry(weather)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Options{
		Provider: open(t, client(t, f)), Tools: reg, Thinking: contract.ThinkingMedium,
		System: []contract.Section{{Name: "base", Text: "You are a weather bot."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	run, err := a.PromptText(context.Background(), "Weather in Singapore?")
	if err != nil {
		t.Fatal(err)
	}
	res := run.Wait()
	if res.Reason != contract.EndCompleted || res.Turns != 2 || res.FinalMessage.Content.Text() != "31°C in Singapore." {
		t.Fatalf("result %+v (err %v)", res, res.Err)
	}
	larptest.AssertConsistent(t, a.Messages())
	first := a.Messages()[1].(*contract.AssistantMessage)
	th, ok := first.Content[0].(*contract.ThinkingBlock)
	if !ok || th.Thinking != "Use the tool." || th.Signature != "sig-123" || first.Provider != "anthropic" || first.Model != model {
		t.Errorf("first reply %+v", first)
	}

	reqs := f.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	if s := systemText(reqs[1]); !strings.Contains(s, "You are a weather bot.") {
		t.Errorf("system %q", s)
	}
	if tools, _ := reqs[1]["tools"].([]any); len(tools) != 1 || tools[0].(map[string]any)["name"] != "get_weather" {
		t.Errorf("tools %v", reqs[1]["tools"])
	}
	msgs := messagesOf(reqs[1])
	if len(msgs) != 3 || msgs[1]["role"] != "assistant" || msgs[2]["role"] != "user" {
		t.Fatalf("messages %v", msgs)
	}
	var thinking, toolUse, toolResult bool
	for _, b := range blocksOf(msgs[1]) {
		switch b["type"] {
		case "thinking":
			thinking = b["thinking"] == "Use the tool." && b["signature"] == "sig-123"
		case "tool_use":
			toolUse = b["id"] == "toolu_1" && b["name"] == "get_weather"
		}
	}
	for _, b := range blocksOf(msgs[2]) {
		if b["type"] == "tool_result" && b["tool_use_id"] == "toolu_1" {
			toolResult = strings.Contains(fmt.Sprint(b["content"]), "31°C in Singapore")
		}
	}
	if !thinking || !toolUse || !toolResult {
		t.Errorf("replay: thinking %v, tool_use %v, tool_result %v in %v", thinking, toolUse, toolResult, msgs[1:])
	}
	if reqs[0]["thinking"] == nil {
		t.Errorf("thinking level medium sent no thinking config: %v", reqs[0])
	}
}

// Thinking from another model is not replayed: its signature would be rejected.
func TestOtherModelsThinkingIsLeftOut(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return http.StatusOK, textReply("ok") })
	req := userRequest("hi")
	req.Messages = append(req.Messages,
		&contract.AssistantMessage{Provider: "openai", Model: "gpt-x", StopReason: contract.StopEndTurn, Content: contract.Blocks{
			&contract.ThinkingBlock{Thinking: "secret", Signature: "other-sig"}, &contract.TextBlock{Text: "hello"},
		}},
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "again"}}},
	)
	collect(t, open(t, client(t, f)).Stream(context.Background(), req))
	for _, m := range messagesOf(f.requests()[0]) {
		for _, b := range blocksOf(m) {
			if b["type"] == "thinking" {
				t.Errorf("another model's thinking was sent: %v", b)
			}
		}
	}
}

// Section cache hints reach the provider as cache_control on their system block.
func TestSectionCacheHint(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return http.StatusOK, textReply("ok") })
	req := userRequest("hi")
	req.Messages = append(contract.Messages{&contract.SystemMessage{Sections: []contract.Section{
		{Name: "base", Text: "Stable prefix.", Cache: &contract.CacheHint{Breakpoint: true}},
		{Name: "env", Text: "Date: today."},
	}}}, req.Messages...)
	collect(t, open(t, client(t, f)).Stream(context.Background(), req))
	sys, _ := f.requests()[0]["system"].([]any)
	if len(sys) != 2 {
		t.Fatalf("system %v", f.requests()[0]["system"])
	}
	if sys[0].(map[string]any)["cache_control"] == nil || sys[1].(map[string]any)["cache_control"] != nil {
		t.Errorf("cache control on %v", sys)
	}
}

func TestErrorsAreClassified(t *testing.T) {
	cases := []struct {
		status int
		body   string
		code   contract.ErrorCode
	}{
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 213462 tokens > 200000 maximum"}}`, contract.ErrContextOverflow},
		{401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, contract.ErrAuth},
		{429, `{"type":"error","error":{"type":"rate_limit_error","message":"Number of requests has exceeded your rate limit"}}`, contract.ErrRateLimit},
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"messages: field required"}}`, contract.ErrInvalidRequest},
	}
	for _, tc := range cases {
		t.Run(string(tc.code), func(t *testing.T) {
			f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return tc.status, []sse{{"", tc.body}} })
			events := collect(t, open(t, client(t, f)).Stream(context.Background(), userRequest("hi")))
			last, ok := events[len(events)-1].(*contract.StreamError)
			if !ok {
				t.Fatalf("events %v", types(events))
			}
			if last.Error.Code != tc.code || last.Error.Status != tc.status {
				t.Errorf("error %+v, want code %s", last.Error, tc.code)
			}
		})
	}
}

// Cancelling stops the stream promptly and drops the HTTP request.
func TestCancelStopsTheStream(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) {
		return http.StatusOK, []sse{messageStart(10), blockStart(0, `{"type":"text","text":""}`), {event: "slow"}}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := open(t, client(t, f)).Stream(ctx, userRequest("count"))
	for e := range ch {
		if _, ok := e.(*contract.StreamTextDelta); ok {
			break
		}
	}
	cancel()
	done := make(chan struct{})
	go func() {
		for range ch { //nolint:revive // draining
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not close after cancel")
	}
	select {
	case <-f.gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the server never saw the client go away")
	}
}

func TestMissingKeyIsAnError(t *testing.T) {
	c := bifrostx.New(bifrostx.Config{Getenv: func(string) string { return "" }, BaseURLs: map[string]string{"anthropic": "http://127.0.0.1:1"}})
	defer c.Close()
	p, err := c.Open("anthropic", model)
	if err != nil {
		t.Fatal(err)
	}
	events := collect(t, p.Stream(context.Background(), userRequest("hi")))
	last, ok := events[len(events)-1].(*contract.StreamError)
	if !ok || !strings.Contains(last.Error.Message, "ANTHROPIC_API_KEY") {
		t.Errorf("events %v (last %+v)", types(events), events[len(events)-1])
	}
}

func TestRegisteredNamesAndOpen(t *testing.T) {
	registered := contract.Providers()
	for _, name := range bifrostx.Providers() {
		if !slices.Contains(registered, name) {
			t.Errorf("%s is not registered", name)
		}
		if (bifrostx.EnvVar(name) == "") != bifrostx.Keyless(name) {
			t.Errorf("%s: key variable %q, keyless %v", name, bifrostx.EnvVar(name), bifrostx.Keyless(name))
		}
	}
	p, err := contract.OpenProvider("anthropic", model)
	if err != nil || p.Info().Provider != "anthropic" || p.Info().ID != model {
		t.Errorf("open: %v %+v", err, p)
	}
	// The default client describes catalog models from pi's catalog, so the engine knows the
	// window, the limits and the prices (and computes cost from them).
	p, _ = contract.OpenProvider("anthropic", "claude-sonnet-5-5")
	if info := p.Info(); info.API != "anthropic-messages" || info.ContextWindow < 200000 || info.Pricing == nil || !info.SupportsThinking {
		t.Errorf("catalog model %+v", info)
	}
	prev := bifrostx.Default()
	if _, err := bifrostx.Default().Open("nope", "x"); err == nil {
		t.Error("an unknown provider opened")
	}
	if _, err := bifrostx.Default().Open("anthropic", ""); err == nil {
		t.Error("an empty model opened")
	}
	c := bifrostx.New(bifrostx.Config{Models: func(provider, id string) (contract.ModelInfo, bool) {
		return contract.ModelInfo{ContextWindow: 200000, SupportsThinking: true}, provider == "anthropic"
	}})
	defer c.Close()
	bifrostx.SetDefault(c)
	defer bifrostx.SetDefault(prev)
	p, _ = contract.OpenProvider("anthropic", model)
	if info := p.Info(); info.ContextWindow != 200000 || info.ID != model || info.Provider != "anthropic" {
		t.Errorf("catalog info %+v", info)
	}
}

func retryClient(t *testing.T, f *fakeAnthropic, retries int, base time.Duration) *bifrostx.Client {
	t.Helper()
	c := bifrostx.New(bifrostx.Config{
		Keys: map[string]string{"anthropic": "sk-test"}, BaseURLs: map[string]string{"anthropic": f.URL},
		MaxRetries: retries, RetryBaseDelay: base,
	})
	t.Cleanup(c.Close)
	return c
}

const overloaded = `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`

// A request that fails before producing anything is retried, and each retry is reported before
// it happens; the reply that follows is normal.
func TestRetriesAreReported(t *testing.T) {
	f := newFakeAnthropic(t, func(n int, _ map[string]any) (int, []sse) {
		switch n {
		case 1:
			return 529, []sse{{"", overloaded}}
		case 2: // an error as the stream's first event counts the same
			return http.StatusOK, []sse{{"error", overloaded}}
		}
		return http.StatusOK, textReply("ok")
	})
	events := collect(t, open(t, retryClient(t, f, 3, time.Millisecond)).Stream(context.Background(), userRequest("hi")))
	want := []string{"start", "retry", "retry", "text_delta", "block_end", "usage", "done"}
	if got := types(events); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	r := events[1].(*contract.StreamRetry)
	if r.Attempt != 1 || r.Error.Code != contract.ErrOverloaded || r.Error.Status != 529 || r.DelayMs < 0 {
		t.Errorf("retry %+v", r)
	}
	if r2 := events[2].(*contract.StreamRetry); r2.Attempt != 2 || r2.Error.Code != contract.ErrOverloaded {
		t.Errorf("second retry %+v", r2)
	}
	if n := len(f.requests()); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}

	// Out of retries: the last error is the result.
	g := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return 529, []sse{{"", overloaded}} })
	events = collect(t, open(t, retryClient(t, g, 1, time.Millisecond)).Stream(context.Background(), userRequest("hi")))
	if got := types(events); !slices.Equal(got, []string{"start", "retry", "error"}) || len(g.requests()) != 2 {
		t.Errorf("events %v after %d requests", got, len(g.requests()))
	}
	// Errors that cannot succeed on a retry are not retried.
	h := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) {
		return 400, []sse{{"", `{"type":"error","error":{"type":"invalid_request_error","message":"bad"}}`}}
	})
	collect(t, open(t, retryClient(t, h, 3, time.Millisecond)).Stream(context.Background(), userRequest("hi")))
	if n := len(h.requests()); n != 1 {
		t.Errorf("a 400 was sent %d times", n)
	}
}

// set_auto_retry and abort_retry reach the provider as contract.RetryController.
func TestRetryController(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return 529, []sse{{"", overloaded}} })
	p := open(t, retryClient(t, f, 5, time.Hour))
	rc, ok := p.(contract.RetryController)
	if !ok {
		t.Fatal("the provider is not a RetryController")
	}
	rc.SetAutoRetry(false)
	if got := types(collect(t, p.Stream(context.Background(), userRequest("hi")))); !slices.Equal(got, []string{"start", "error"}) {
		t.Errorf("without auto-retry: %v", got)
	}
	rc.SetAutoRetry(true)
	ch := p.Stream(context.Background(), userRequest("hi"))
	var got []string
	for e := range ch {
		got = append(got, e.StreamEventType())
		if _, isRetry := e.(*contract.StreamRetry); isRetry {
			rc.AbortRetry() // the backoff is an hour; this ends it
		}
	}
	if !slices.Equal(got, []string{"start", "retry", "error"}) {
		t.Errorf("abort during backoff: %v", got)
	}
	rc.AbortRetry() // nothing waiting: no effect
}

// Cancelling during a backoff ends the stream without an error event.
func TestCancelDuringBackoff(t *testing.T) {
	f := newFakeAnthropic(t, func(int, map[string]any) (int, []sse) { return 529, []sse{{"", overloaded}} })
	ctx, cancel := context.WithCancel(context.Background())
	ch := open(t, retryClient(t, f, 5, time.Hour)).Stream(ctx, userRequest("hi"))
	var got []string
	for e := range ch {
		got = append(got, e.StreamEventType())
		if _, isRetry := e.(*contract.StreamRetry); isRetry {
			cancel()
		}
	}
	cancel()
	if !slices.Equal(got, []string{"start", "retry"}) {
		t.Errorf("events %v", got)
	}
}

// Ollama needs no key: it is reached at OLLAMA_HOST (scheme optional, as Ollama reads it) through
// its OpenAI-compatible endpoint, without an Authorization header.
func TestOllamaIsKeyless(t *testing.T) {
	if !bifrostx.Keyless("ollama") || bifrostx.Keyless("anthropic") || bifrostx.EnvVar("ollama") != "" {
		t.Fatalf("keyless: ollama %v, anthropic %v", bifrostx.Keyless("ollama"), bifrostx.Keyless("anthropic"))
	}
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"id":"c","object":"chat.completion.chunk","model":"qwen","choices":[{"index":0,"delta":{"role":"assistant","content":"hel"}}]}`,
			`{"id":"c","object":"chat.completion.chunk","model":"qwen","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			`{"id":"c","object":"chat.completion.chunk","model":"qwen","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c := bifrostx.New(bifrostx.Config{Getenv: func(k string) string {
		if k == "OLLAMA_HOST" {
			return host
		}
		return ""
	}})
	defer c.Close()
	p, err := c.Open("ollama", "qwen")
	if err != nil {
		t.Fatal(err)
	}
	events := collect(t, p.Stream(context.Background(), userRequest("hi")))
	var text string
	for _, e := range events {
		if d, ok := e.(*contract.StreamTextDelta); ok {
			text += d.Delta
		}
	}
	done, ok := events[len(events)-1].(*contract.StreamDone)
	if !ok || done.StopReason != contract.StopEndTurn || text != "hello" {
		t.Errorf("events %v, text %q", types(events), text)
	}
	if path != "/v1/chat/completions" || auth != "" {
		t.Errorf("request to %q with Authorization %q", path, auth)
	}
}
