package larptest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/contract"
)

func collect(t *testing.T, ch <-chan contract.ProviderEvent) []contract.ProviderEvent {
	t.Helper()
	var out []contract.ProviderEvent
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, e)
		case <-timeout:
			t.Fatal("stream did not close")
		}
	}
}

func kinds(events []contract.ProviderEvent) string {
	ks := make([]string, len(events))
	for i, e := range events {
		ks[i] = e.StreamEventType()
	}
	return strings.Join(ks, " ")
}

func TestBuildTextAndToolCalls(t *testing.T) {
	ts := Turn().Chunk(4).Thinking("hmm ok", "sig").Text("Hello!").ToolCall("read", `{"path":"a.go"}`).Usage(10, 2).Build()
	got := kinds(ts.Events)
	want := "start thinking_delta thinking_delta block_end text_delta text_delta block_end " +
		"tool_call_start tool_call_args_delta tool_call_args_delta tool_call_args_delta tool_call_args_delta block_end usage done"
	if got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	if d := ts.Events[len(ts.Events)-1].(*contract.StreamDone); d.StopReason != contract.StopToolUse {
		t.Errorf("stop = %s, want toolUse (inferred from tool call)", d.StopReason)
	}
	if be := ts.Events[3].(*contract.StreamBlockEnd); be.Signature != "sig" || be.Index != 0 {
		t.Errorf("thinking block end = %+v", be)
	}
	var args strings.Builder
	for _, e := range ts.Events {
		if a, ok := e.(*contract.StreamToolCallArgsDelta); ok {
			args.WriteString(a.Delta)
			if a.Index != 2 {
				t.Errorf("args index %d, want 2", a.Index)
			}
		}
	}
	if args.String() != `{"path":"a.go"}` {
		t.Errorf("args reassemble to %q", args.String())
	}
}

func TestBuildStopsAndErrors(t *testing.T) {
	last := func(ts TurnScript) contract.ProviderEvent { return ts.Events[len(ts.Events)-1] }
	if d := last(Turn().Text("x").Build()).(*contract.StreamDone); d.StopReason != contract.StopEndTurn {
		t.Errorf("text-only stop = %s", d.StopReason)
	}
	if d := last(Turn().Text("x").MaxTokens().Build()).(*contract.StreamDone); d.StopReason != contract.StopMaxTokens {
		t.Errorf("max tokens stop = %s", d.StopReason)
	}
	if e := last(Turn().Error(contract.ErrOverloaded, "busy").Build()).(*contract.StreamError); e.Error.Code != contract.ErrOverloaded {
		t.Errorf("error = %+v", e)
	}
	if k := kinds(Turn().Text("x").NoTerminal().Build().Events); strings.HasSuffix(k, "done") {
		t.Errorf("NoTerminal still ends with done: %s", k)
	}
	if k := kinds(Turn().Text("x").AfterTerminal(&contract.StreamTextDelta{Delta: "late"}).Build().Events); !strings.HasSuffix(k, "done text_delta") {
		t.Errorf("AfterTerminal: %s", k)
	}
	bad := Turn().Text("x").BadIndex().Build()
	if d, ok := bad.Events[len(bad.Events)-2].(*contract.StreamTextDelta); !ok || d.Index < 40 {
		t.Errorf("BadIndex: %s", kinds(bad.Events))
	}
	r := Turn().Retry(1, 500, contract.ErrRateLimit).Retry(2, 1000, contract.ErrRateLimit).Text("ok").Build()
	if k := kinds(r.Events); !strings.HasPrefix(k, "start retry retry text_delta") {
		t.Errorf("retries: %s", k)
	}
	red := Turn().RedactedThinking("enc").Build()
	if be := red.Events[2].(*contract.StreamBlockEnd); !be.Redacted || be.Signature != "enc" {
		t.Errorf("redacted: %s %+v", kinds(red.Events), be)
	}
	if s := Turn().Model("mock-2").Build().Events[0].(*contract.StreamStart); s.Model != "mock-2" {
		t.Errorf("model = %q", s.Model)
	}
	patch := Turn().UsagePatch(contract.UsagePatch{CacheReadTokens: new(int64)}).Build()
	if u := patch.Events[1].(*contract.StreamUsage); u.Usage.CacheReadTokens == nil {
		t.Error("UsagePatch not sent")
	}
}

func TestChunksNeverSplitRunes(t *testing.T) {
	for _, s := range []string{"héllo wörld", "🚀🚀🚀", "日本語のテキスト", "a", ""} {
		for n := 1; n <= 6; n++ {
			parts := chunks(s, n)
			if strings.Join(parts, "") != s {
				t.Fatalf("chunks(%q, %d) lost data: %q", s, n, parts)
			}
			for _, p := range parts {
				if !utf8.ValidString(p) || p == "" {
					t.Fatalf("chunks(%q, %d) produced invalid piece %q", s, n, p)
				}
			}
		}
	}
	if got := Turn().Chunk(0).chunk; got != 1 {
		t.Errorf("Chunk(0) = %d, want 1", got)
	}
}

func TestMockProviderReplaysTurnsAndRecordsRequests(t *testing.T) {
	m := NewMockProvider(
		Turn().ToolCall("ls", `{}`).ToolCall("ls", `{"path":"x"}`).Build(),
		Turn().Text("done").Build(),
	)
	req := &contract.Request{Messages: contract.Messages{&contract.UserMessage{ID: "u", Content: contract.Blocks{&contract.TextBlock{Text: "hi", Cache: &contract.CacheHint{Breakpoint: true}}}}}}
	first := collect(t, m.Stream(context.Background(), req))
	var ids []string
	for _, e := range first {
		if s, ok := e.(*contract.StreamToolCallStart); ok {
			ids = append(ids, s.ID)
		}
	}
	if strings.Join(ids, ",") != "call_1_1,call_1_2" {
		t.Errorf("auto IDs = %v", ids)
	}
	second := collect(t, m.Stream(context.Background(), req))
	if kinds(second) != "start text_delta block_end done" {
		t.Errorf("second turn: %s", kinds(second))
	}
	third := collect(t, m.Stream(context.Background(), req))
	if e, ok := third[len(third)-1].(*contract.StreamError); !ok || !strings.Contains(e.Error.Message, "no scripted turn 3") {
		t.Errorf("exhausted script: %s", kinds(third))
	}
	if m.Calls() != 3 || len(m.Requests()) != 3 {
		t.Fatalf("calls=%d requests=%d", m.Calls(), len(m.Requests()))
	}
	// Requests are deep copies: mutating the original does not change the record.
	req.Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock).Text = "changed"
	rec := m.Requests()[0].Messages[0].(*contract.UserMessage).Content[0].(*contract.TextBlock)
	if rec.Text != "hi" || rec.Cache == nil || !rec.Cache.Breakpoint {
		t.Errorf("recorded request = %+v", rec)
	}
	if m.Info() != DefaultModel {
		t.Error("default info")
	}
	custom := contract.ModelInfo{ID: "tiny", Provider: "mock", ContextWindow: 100}
	if NewMockProvider().WithInfo(custom).Info().ID != "tiny" {
		t.Error("WithInfo")
	}
}

func TestMockProviderUnclonableRequestIsStillRecorded(t *testing.T) {
	m := NewMockProvider(Turn().Text("x").Build())
	req := &contract.Request{Metadata: json.RawMessage(`{bad`)}
	collect(t, m.Stream(context.Background(), req))
	if got := m.Requests(); len(got) != 1 || got[0] != req {
		t.Errorf("requests = %v", got)
	}
}

func TestMockProviderHonoursCancellation(t *testing.T) {
	CheckNoLeaks(t)
	m := NewMockProvider(Turn().Text(strings.Repeat("x", 100)).Chunk(1).Delay(time.Millisecond).Build())
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Stream(ctx, &contract.Request{})
	<-ch
	cancel()
	rest := collect(t, ch) // must close promptly
	if len(rest) > 3 {
		t.Errorf("got %d events after cancel", len(rest))
	}
}

func TestMockProviderCancelWhileBlockedOnSend(t *testing.T) {
	CheckNoLeaks(t)
	m := NewMockProvider(Turn().Text("abc").Build())
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Stream(ctx, &contract.Request{})
	cancel() // nobody reads, so the goroutine is blocked on send and must still exit
	for range ch {
	}
}

func TestPauseAt(t *testing.T) {
	CheckNoLeaks(t)
	m := NewMockProvider(Turn().Text("abcdefghijkl").Chunk(4).Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	ch := m.Stream(context.Background(), &contract.Request{})
	var got []contract.ProviderEvent
	got = append(got, <-ch, <-ch) // start, first delta
	select {
	case <-p.Reached():
	case <-time.After(5 * time.Second):
		t.Fatal("pause not reached")
	}
	select {
	case e := <-ch:
		t.Fatalf("stream continued while paused: %s", e.StreamEventType())
	case <-time.After(20 * time.Millisecond):
	}
	p.Resume()
	p.Resume() // idempotent
	got = append(got, collect(t, ch)...)
	if kinds(got) != "start text_delta text_delta text_delta block_end done" {
		t.Errorf("events: %s", kinds(got))
	}
}

func TestPauseThenCancel(t *testing.T) {
	CheckNoLeaks(t)
	m := NewMockProvider(Turn().Text("abc").Build())
	p := m.PauseAt(contract.StreamTypeDone, 1)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Stream(ctx, &contract.Request{})
	go func() { <-p.Reached(); cancel() }()
	if got := kinds(collect(t, ch)); got != "start text_delta block_end" {
		t.Errorf("events: %s", got)
	}
	// Resume after cancel must not send anything either.
	m2 := NewMockProvider(Turn().Text("abc").Build())
	p2 := m2.PauseAt(contract.StreamTypeTextDelta, 1)
	ctx2, cancel2 := context.WithCancel(context.Background())
	ch2 := m2.Stream(ctx2, &contract.Request{})
	<-ch2
	<-p2.Reached()
	cancel2()
	p2.Resume()
	if rest := collect(t, ch2); len(rest) != 0 {
		t.Errorf("sent %s after cancel", kinds(rest))
	}
}

func TestContractViolationsOnDemand(t *testing.T) {
	m := NewMockProvider(TurnScript{NilChannel: true}, TurnScript{Panic: true})
	if ch := m.Stream(context.Background(), &contract.Request{}); ch != nil {
		t.Error("NilChannel returned a channel")
	}
	defer func() {
		if recover() == nil {
			t.Error("Panic did not panic")
		}
	}()
	m.Stream(context.Background(), &contract.Request{})
}

func TestScriptFunc(t *testing.T) {
	m := NewMockProviderFunc(func(req *contract.Request, call int) TurnScript {
		return Turn().Text(strings.Repeat("!", call+len(req.Messages))).Build()
	})
	got := collect(t, m.Stream(context.Background(), &contract.Request{Messages: contract.Messages{&contract.UserMessage{}}}))
	if d := got[1].(*contract.StreamTextDelta); d.Delta != "!" {
		t.Errorf("delta = %q", d.Delta)
	}
}

func TestParseScript(t *testing.T) {
	script := `{
	  "model": {"id": "scripted", "name": "Scripted", "api": "mock", "provider": "mock", "contextWindow": 1000, "maxTokens": 100,
	            "input": ["text"], "reasoning": false, "cost": {"input": 1, "output": 2, "cacheRead": 0, "cacheWrite": 0}},
	  "turns": [
	    {"thinking": "plan", "text": "Reading.", "toolCalls": [{"name": "read", "args": {"path": "a.go"}}, {"id": "x1", "name": "ls"}],
	     "usage": {"input": 5, "output": 1}, "chunk": 3, "delayMs": 1},
	    {"text": "cut", "stop": "length"},
	    {"error": {"code": "overloaded", "message": "busy"}},
	    {"events": [{"type": "start"}, {"type": "text_delta", "index": 0, "delta": "raw"}, {"type": "block_end", "index": 0},
	                {"type": "done", "stopReason": "stop"}]}
	  ]}`
	m, err := ParseScript([]byte(script))
	if err != nil {
		t.Fatal(err)
	}
	if m.Info().ID != "scripted" {
		t.Errorf("model = %s", m.Info().ID)
	}
	t1 := collect(t, m.Stream(context.Background(), &contract.Request{}))
	var names, ids []string
	for _, e := range t1 {
		if s, ok := e.(*contract.StreamToolCallStart); ok {
			names, ids = append(names, s.Name), append(ids, s.ID)
		}
	}
	if strings.Join(names, ",") != "read,ls" || strings.Join(ids, ",") != "call_1_1,x1" {
		t.Errorf("tool calls %v %v", names, ids)
	}
	if !strings.HasPrefix(kinds(t1), "start thinking_delta thinking_delta block_end text_delta") || !strings.HasSuffix(kinds(t1), "usage done") {
		t.Errorf("turn 1: %s", kinds(t1))
	}
	t2 := collect(t, m.Stream(context.Background(), &contract.Request{}))
	if d := t2[len(t2)-1].(*contract.StreamDone); d.StopReason != contract.StopMaxTokens {
		t.Errorf("turn 2 stop %s", d.StopReason)
	}
	t3 := collect(t, m.Stream(context.Background(), &contract.Request{}))
	if e := t3[len(t3)-1].(*contract.StreamError); e.Error.Code != contract.ErrOverloaded {
		t.Errorf("turn 3: %+v", e)
	}
	t4 := collect(t, m.Stream(context.Background(), &contract.Request{}))
	if kinds(t4) != "start text_delta block_end done" {
		t.Errorf("turn 4: %s", kinds(t4))
	}
}

func TestParseScriptErrors(t *testing.T) {
	for script, want := range map[string]string{
		`{"turns": [{"bogus": 1}]}`:                                      "unknown field",
		`{"turns": [{"stop": "toolUse"}, {"stop": "error"}]}`:            "turn 2: stop must be",
		`{"turns": [{"toolCalls": [{"args": {}}]}]}`:                     "tool call without a name",
		`{"turns": [{"text": "x", "events": [{"type": "start"}]}]}`:      "cannot be combined",
		`{"turns": [{"events": [{"type": "start"}, {"type": "warp"}]}]}`: "event 2",
		`not json`: "mock script",
	} {
		if _, err := ParseScript([]byte(script)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseScript(%s) err = %v, want %q", script, err, want)
		}
	}
}

func TestLoadScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(path, []byte(`{"turns":[{"text":"hi","stop":"stop"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadScript(path)
	if err != nil {
		t.Fatal(err)
	}
	got := collect(t, m.Stream(context.Background(), &contract.Request{}))
	want := []contract.ProviderEvent{&contract.StreamStart{}, &contract.StreamTextDelta{Delta: "hi"}, &contract.StreamBlockEnd{}, &contract.StreamDone{StopReason: contract.StopEndTurn}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if _, err := LoadScript(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("loaded a missing file")
	}
}
