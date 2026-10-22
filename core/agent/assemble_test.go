package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

type recorder struct {
	mu     sync.Mutex
	events []contract.Event
}

func (r *recorder) emit(e contract.Event) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
}

func (r *recorder) types() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ts := make([]string, len(r.events))
	for i, e := range r.events {
		ts[i] = string(e.Type())
	}
	return strings.Join(ts, " ")
}

func runAssemble(t *testing.T, ts larptest.TurnScript, info contract.ModelInfo) (assembled, *recorder) {
	t.Helper()
	m := larptest.NewMockProvider(ts).WithInfo(info)
	rec := &recorder{}
	res := assemble(context.Background(), m.Stream(context.Background(), &contract.Request{}), "msg_1", info, 42, rec.emit)
	return res, rec
}

func TestAssembleGoldenSequences(t *testing.T) {
	tests := []struct {
		name   string
		turn   *larptest.TurnBuilder
		events string
		stop   contract.StopReason
		kinds  string
	}{
		{"text only", larptest.Turn().Chunk(3).Text("Hello"), "text_delta text_delta", contract.StopEndTurn, "text"},
		{"thinking then text", larptest.Turn().Chunk(100).Thinking("plan", "sig").Text("ok"), "thinking_delta text_delta", contract.StopEndTurn, "thinking text"},
		{
			"text and two tool calls", larptest.Turn().Chunk(100).Text("Reading.").ToolCall("read", `{"path":"a"}`).ToolCall("read", `{"path":"b"}`),
			"text_delta tool_call_start tool_call_args_delta tool_call_end tool_call_start tool_call_args_delta tool_call_end",
			contract.StopToolUse, "text tool_call tool_call",
		},
		{"retry then success", larptest.Turn().Chunk(100).Retry(1, 1000, contract.ErrOverloaded).Text("ok"), "provider_retry text_delta", contract.StopEndTurn, "text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, rec := runAssemble(t, tt.turn.Build(), larptest.DefaultModel)
			if got := rec.types(); got != tt.events {
				t.Errorf("events:\n got %s\nwant %s", got, tt.events)
			}
			if res.msg.StopReason != tt.stop || res.err != nil {
				t.Errorf("stop %s err %v", res.msg.StopReason, res.err)
			}
			var ks []string
			for _, b := range res.msg.Content {
				ks = append(ks, string(b.BlockType()))
			}
			if strings.Join(ks, " ") != tt.kinds {
				t.Errorf("content kinds %v, want %s", ks, tt.kinds)
			}
			if res.msg.ID != "msg_1" || res.msg.Timestamp != 42 || res.msg.Provider != "mock" || res.msg.Model != "mock-1" {
				t.Errorf("header %+v", res.msg)
			}
		})
	}
}

func TestAssembleContent(t *testing.T) {
	res, rec := runAssemble(t, larptest.Turn().Chunk(2).Thinking("deep", "s1").Text("héllo 🚀").
		ToolCall("read", ` { "path" : "a.go" } `).Build(), larptest.DefaultModel)
	m := res.msg
	if th := m.Content[0].(*contract.ThinkingBlock); th.Thinking != "deep" || th.Signature != "s1" {
		t.Errorf("thinking = %+v", th)
	}
	if tx := m.Content[1].(*contract.TextBlock); tx.Text != "héllo 🚀" {
		t.Errorf("text = %q", tx.Text)
	}
	call := m.Content[2].(*contract.ToolCallBlock)
	if call.ID != "call_1_1" || call.Name != "read" || string(call.Args) != `{"path":"a.go"}` || call.ArgsError != "" {
		t.Errorf("call = %+v (args %s)", call, call.Args)
	}
	var end *contract.ToolCallEnd
	for _, e := range rec.events {
		if te, ok := e.(*contract.ToolCallEnd); ok {
			end = te
		}
	}
	if end == nil || string(end.Args) != `{"path":"a.go"}` || end.ToolCallID != "call_1_1" || end.MessageID != "msg_1" {
		t.Errorf("tool_call_end = %+v", end)
	}
}

func TestAssembleInterleavedIndices(t *testing.T) {
	events := []contract.ProviderEvent{
		&contract.StreamStart{},
		&contract.StreamToolCallStart{Index: 2, ID: "b", Name: "ls"},
		&contract.StreamTextDelta{Index: 0, Delta: "x"},
		&contract.StreamToolCallStart{Index: 1, ID: "a", Name: "ls"},
		&contract.StreamToolCallArgsDelta{Index: 2, Delta: `{"path":"2"}`},
		&contract.StreamToolCallArgsDelta{Index: 1, Delta: `{"path":"1"}`},
		&contract.StreamBlockEnd{Index: 1},
		&contract.StreamBlockEnd{Index: 0},
		&contract.StreamBlockEnd{Index: 2},
		&contract.StreamDone{StopReason: contract.StopToolUse},
	}
	res, _ := runAssemble(t, larptest.TurnScript{Events: events}, larptest.DefaultModel)
	calls := res.msg.ToolCalls()
	if len(res.msg.Content) != 3 || len(calls) != 2 || calls[0].ID != "a" || calls[1].ID != "b" || string(calls[1].Args) != `{"path":"2"}` {
		t.Errorf("content = %v", res.msg.Content)
	}
}

func TestAssembleInvalidToolArgs(t *testing.T) {
	for args, wantErr := range map[string]string{
		`{"path":`: "invalid JSON in tool arguments",
		`[1,2]`:    "invalid JSON in tool arguments",
		`null`:     "not a JSON object",
		``:         "",
	} {
		res, _ := runAssemble(t, larptest.Turn().ToolCall("read", args).Build(), larptest.DefaultModel)
		call := res.msg.ToolCalls()[0]
		if string(call.Args) != "{}" || !strings.Contains(call.ArgsError, wantErr) || (wantErr == "") != (call.ArgsError == "") {
			t.Errorf("args %q: call = %+v", args, call)
		}
	}
	long := `{"x":"` + strings.Repeat("a", 500)
	res, _ := runAssemble(t, larptest.Turn().ToolCall("read", long).Build(), larptest.DefaultModel)
	if e := res.msg.ToolCalls()[0].ArgsError; !strings.HasSuffix(e, "…") || len(e) > 400 {
		t.Errorf("args preview not truncated: %d bytes", len(e))
	}
}

func TestAssembleUsageAndCost(t *testing.T) {
	in, out, cache := int64(1_000_000), int64(1_000), int64(500_000)
	ts := larptest.Turn().Text("x").UsagePatch(contract.UsagePatch{InputTokens: &in}).Build()
	ts.Events = append(ts.Events[:len(ts.Events)-1],
		&contract.StreamUsage{Usage: contract.UsagePatch{OutputTokens: &out, CacheReadTokens: &cache}},
		&contract.StreamDone{StopReason: contract.StopEndTurn})
	res, _ := runAssemble(t, ts, larptest.DefaultModel)
	u := res.msg.Usage
	if u == nil || u.InputTokens != in || u.OutputTokens != out || u.CacheReadTokens != cache {
		t.Fatalf("usage = %+v", u)
	}
	// pricing: 3/M input, 15/M output, 0.3/M cache read
	if u.Cost == nil || u.Cost.Input != 3 || u.Cost.Output != 0.015 || u.Cost.CacheRead != 0.15 {
		t.Errorf("cost = %+v", u.Cost)
	}

	reported := &contract.Cost{Total: 9}
	res2, _ := runAssemble(t, larptest.Turn().Text("x").UsagePatch(contract.UsagePatch{InputTokens: &in, Cost: reported}).Build(), larptest.DefaultModel)
	if res2.msg.Usage.Cost.Total != 9 {
		t.Errorf("provider cost overwritten: %+v", res2.msg.Usage.Cost)
	}
	noPrice := larptest.DefaultModel
	noPrice.Pricing = nil
	res3, _ := runAssemble(t, larptest.Turn().Text("x").Usage(1, 1).Build(), noPrice)
	if res3.msg.Usage.Cost != nil {
		t.Error("cost invented without pricing")
	}
	res4, _ := runAssemble(t, larptest.Turn().Text("x").Build(), larptest.DefaultModel)
	if res4.msg.Usage != nil {
		t.Error("usage invented without usage events")
	}
}

func TestAssembleStartModelAndMaxTokens(t *testing.T) {
	res, _ := runAssemble(t, larptest.Turn().Model("mock-1-2026").Text("cut").MaxTokens().Build(), larptest.DefaultModel)
	if res.msg.Model != "mock-1-2026" || res.msg.StopReason != contract.StopMaxTokens {
		t.Errorf("msg = %+v", res.msg)
	}
}

func TestAssembleMaxTokensWithUnfinishedToolCall(t *testing.T) {
	events := []contract.ProviderEvent{
		&contract.StreamStart{},
		&contract.StreamToolCallStart{Index: 0, ID: "c1", Name: "write"},
		&contract.StreamToolCallArgsDelta{Index: 0, Delta: `{"path":"a","content":"lo`},
		&contract.StreamDone{StopReason: contract.StopMaxTokens},
	}
	res, rec := runAssemble(t, larptest.TurnScript{Events: events}, larptest.DefaultModel)
	calls := res.msg.ToolCalls()
	if len(calls) != 1 || !strings.Contains(calls[0].ArgsError, "output token limit") || string(calls[0].Args) != "{}" {
		t.Fatalf("calls = %+v", calls)
	}
	if !strings.HasSuffix(rec.types(), "tool_call_end") {
		t.Errorf("no tool_call_end for the truncated call: %s", rec.types())
	}
}

func TestAssembleProviderError(t *testing.T) {
	res, _ := runAssemble(t, larptest.Turn().Text("partial").ToolCall("ls", `{}`).Error(contract.ErrOverloaded, "busy").Build(), larptest.DefaultModel)
	if res.msg.StopReason != contract.StopError || res.err == nil || res.err.Code != contract.ErrOverloaded {
		t.Fatalf("res = %+v err %+v", res.msg, res.err)
	}
	if len(res.msg.ToolCalls()) != 0 {
		t.Error("failed response kept tool calls")
	}
	if res.msg.Content.Text() != "partial" || !strings.Contains(res.msg.ErrorMessage, "busy") {
		t.Errorf("content %q, errorMessage %q", res.msg.Content.Text(), res.msg.ErrorMessage)
	}
	// An error without a code is classified as unknown.
	res2, _ := runAssemble(t, larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamError{Error: contract.ProviderError{Message: "?"}}}}, larptest.DefaultModel)
	if res2.err.Code != contract.ErrUnknown {
		t.Errorf("code = %s", res2.err.Code)
	}
}

func TestAssembleProtocolViolations(t *testing.T) {
	tests := []struct {
		name string
		ts   larptest.TurnScript
		want string
	}{
		{"no terminal", larptest.Turn().Text("x").NoTerminal().Build(), "closed without a done or error"},
		{"event after done", larptest.Turn().Text("x").AfterTerminal(&contract.StreamTextDelta{Delta: "late"}).Build(), "text_delta event after the terminal"},
		{"bad index", larptest.Turn().Text("x").BadIndex().Build(), "block 42 was never closed"},
		{"nil channel", larptest.TurnScript{NilChannel: true}, "nil channel"},
		{"invalid stop", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamDone{StopReason: "aborted"}}}, "invalid stop reason"},
		{"kind clash", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: 0}, &contract.StreamThinkingDelta{Index: 0}}}, "is a text block"},
		{"delta after block end", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: 0}, &contract.StreamBlockEnd{Index: 0}, &contract.StreamTextDelta{Index: 0}}}, "ended=true"},
		{"unclosed block at done", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: 3}, &contract.StreamTextDelta{Index: 1}, &contract.StreamDone{StopReason: contract.StopEndTurn}}}, "block 1 was never closed"},
		{"negative index", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: -1}}}, "negative block index"},
		{"negative tool index", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamToolCallStart{Index: -1, ID: "a", Name: "b"}}}, "negative block index"},
		{"duplicate tool start", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamToolCallStart{Index: 0, ID: "a", Name: "b"}, &contract.StreamToolCallStart{Index: 0, ID: "c", Name: "d"}}}, "already open"},
		{"tool start without name", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamToolCallStart{Index: 0, ID: "a"}}}, "without an id or name"},
		{"args for text block", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: 0}, &contract.StreamToolCallArgsDelta{Index: 0}}}, "not an open tool call"},
		{"block end twice", larptest.TurnScript{Events: []contract.ProviderEvent{&contract.StreamTextDelta{Index: 0}, &contract.StreamBlockEnd{Index: 0}, &contract.StreamBlockEnd{Index: 0}}}, "not open"},
		{"empty stream", larptest.TurnScript{}, "closed without"},
		{"unknown event", larptest.TurnScript{Events: []contract.ProviderEvent{alienEvent{}}}, "unknown event"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, _ := runAssemble(t, tt.ts, larptest.DefaultModel)
			if res.msg.StopReason != contract.StopError || res.err == nil || !strings.Contains(res.err.Message, tt.want) {
				t.Fatalf("stop %s err %+v, want error containing %q", res.msg.StopReason, res.err, tt.want)
			}
			if !strings.HasPrefix(res.err.Message, "provider protocol violation") || res.err.Code != contract.ErrUnknown {
				t.Errorf("err = %+v", res.err)
			}
		})
	}
}

// alienEvent is a ProviderEvent the assembler does not know (only possible inside package
// contract in real code, but the assembler must still not panic).
type alienEvent struct{ contract.ProviderEvent }

func (alienEvent) StreamEventType() string { return "alien" }

func TestAssembleAbortMidStream(t *testing.T) {
	larptest.CheckNoLeaks(t)
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Thinking("think", "s").Text("abcdef").
		ToolCall("ls", `{"path":"."}`).ToolCall("ls", `{"path":"x"}`).Build())
	// Pause right before the second tool call's first args delta: text and call 1 are done.
	p := m.PauseAt(contract.StreamTypeToolCallArgs, len(`{"path":"."}`)+1)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Stream(ctx, &contract.Request{})
	go func() { <-p.Reached(); cancel() }()
	rec := &recorder{}
	res := assemble(ctx, ch, "m", larptest.DefaultModel, 1, rec.emit)
	if res.msg.StopReason != contract.StopAborted || res.err != nil {
		t.Fatalf("stop %s err %v", res.msg.StopReason, res.err)
	}
	calls := res.msg.ToolCalls()
	if len(calls) != 1 || string(calls[0].Args) != `{"path":"."}` {
		t.Errorf("complete calls kept: %+v", calls)
	}
	if res.msg.Content.Text() != "abcdef" {
		t.Errorf("partial text = %q", res.msg.Content.Text())
	}
	if _, ok := res.msg.Content[0].(*contract.ThinkingBlock); !ok {
		t.Error("completed thinking block dropped")
	}
}

func TestAssembleAbortDropsUnfinishedThinkingKeepsPartialText(t *testing.T) {
	larptest.CheckNoLeaks(t)
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abc").Thinking("xyz", "s").Build())
	p := m.PauseAt(contract.StreamTypeThinkingDelta, 2)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Stream(ctx, &contract.Request{})
	go func() { <-p.Reached(); cancel() }()
	res := assemble(ctx, ch, "m", larptest.DefaultModel, 1, func(contract.Event) {})
	if len(res.msg.Content) != 1 || res.msg.Content.Text() != "abc" {
		t.Errorf("content = %v", res.msg.Content)
	}
	// Partial, unended text is kept too.
	m2 := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build())
	p2 := m2.PauseAt(contract.StreamTypeTextDelta, 3)
	ctx2, cancel2 := context.WithCancel(context.Background())
	ch2 := m2.Stream(ctx2, &contract.Request{})
	go func() { <-p2.Reached(); cancel2() }()
	res2 := assemble(ctx2, ch2, "m", larptest.DefaultModel, 1, func(contract.Event) {})
	if res2.msg.Content.Text() != "ab" || res2.msg.StopReason != contract.StopAborted {
		t.Errorf("partial = %q %s", res2.msg.Content.Text(), res2.msg.StopReason)
	}
}

func TestAssembleCancelAfterTerminalKeepsResult(t *testing.T) {
	larptest.CheckNoLeaks(t)
	ch := make(chan contract.ProviderEvent, 3)
	ch <- &contract.StreamTextDelta{Index: 0, Delta: "done"}
	ch <- &contract.StreamBlockEnd{Index: 0}
	ch <- &contract.StreamDone{StopReason: contract.StopEndTurn}
	// The channel is never closed by this "provider" until later; cancel after done.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel(); time.Sleep(20 * time.Millisecond); close(ch) }()
	res := assemble(ctx, ch, "m", larptest.DefaultModel, 1, func(contract.Event) {})
	if res.msg.StopReason != contract.StopEndTurn || res.msg.Content.Text() != "done" {
		t.Errorf("msg = %+v", res.msg)
	}
}

func TestAssembleLateClose(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the close grace period")
	}
	larptest.CheckNoLeaks(t)
	ch := make(chan contract.ProviderEvent, 1)
	ch <- &contract.StreamDone{StopReason: contract.StopEndTurn}
	done := make(chan struct{})
	go func() { <-done; close(ch) }()
	res := assemble(context.Background(), ch, "m", larptest.DefaultModel, 1, func(contract.Event) {})
	close(done)
	if res.msg.StopReason != contract.StopEndTurn || !strings.Contains(res.lateNotice, "did not close") {
		t.Errorf("stop %s notice %q", res.msg.StopReason, res.lateNotice)
	}
}

func TestAssembleArgsDeltaEventsCarryCallID(t *testing.T) {
	_, rec := runAssemble(t, larptest.Turn().Chunk(4).ToolCall("ls", `{"path":"abc"}`).Build(), larptest.DefaultModel)
	var args strings.Builder
	for _, e := range rec.events {
		if d, ok := e.(*contract.ToolCallArgsDelta); ok {
			if d.ToolCallID != "call_1_1" || d.MessageID != "msg_1" {
				t.Errorf("delta = %+v", d)
			}
			args.WriteString(d.Delta)
		}
	}
	if !json.Valid([]byte(args.String())) {
		t.Errorf("deltas reassemble to %q", args.String())
	}
}
