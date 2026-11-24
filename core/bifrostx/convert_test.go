package bifrostx

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/contract"
)

func chunkOf(d schemas.ChatStreamResponseChoiceDelta, finish string) *schemas.BifrostStreamChunk {
	choice := schemas.BifrostResponseChoice{ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{Delta: &d}}
	if finish != "" {
		choice.FinishReason = schemas.Ptr(finish)
	}
	return &schemas.BifrostStreamChunk{BifrostChatResponse: &schemas.BifrostChatResponse{Choices: []schemas.BifrostResponseChoice{choice}}}
}

func run(chunks ...*schemas.BifrostStreamChunk) []contract.ProviderEvent {
	in := make(chan *schemas.BifrostStreamChunk, len(chunks))
	for _, c := range chunks {
		in <- c
	}
	close(in)
	out := make(chan contract.ProviderEvent, 64)
	first, closed, berr, _ := firstChunk(context.Background(), in)
	if berr != nil {
		out <- &contract.StreamError{Error: providerError(berr)}
	} else {
		pump(context.Background(), first, closed, in, out)
	}
	close(out)
	var events []contract.ProviderEvent
	for e := range out {
		events = append(events, e)
	}
	return events
}

func kinds(events []contract.ProviderEvent) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.StreamEventType()
	}
	return out
}

func TestConverterRedactedThenText(t *testing.T) {
	events := run(
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ReasoningDetails: []schemas.ChatReasoningDetails{
			{Type: schemas.BifrostReasoningDetailsTypeEncrypted, Data: schemas.Ptr("opaque")},
		}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{Content: schemas.Ptr("hi")}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{}, "stop"),
	)
	want := []string{"thinking_delta", "block_end", "text_delta", "block_end", "done"}
	if got := kinds(events); !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if e := events[1].(*contract.StreamBlockEnd); !e.Redacted || e.Signature != "opaque" || e.Index != 0 {
		t.Errorf("redacted end %+v", e)
	}
	if e := events[2].(*contract.StreamTextDelta); e.Index != 1 {
		t.Errorf("text index %d", e.Index)
	}
	if d := events[4].(*contract.StreamDone); d.StopReason != contract.StopEndTurn {
		t.Errorf("stop %s", d.StopReason)
	}
}

// Two reasoning blocks (different reasoning_details indices) become two thinking blocks; plain
// reasoning text (no details) is thinking too.
func TestConverterThinkingBlocks(t *testing.T) {
	events := run(
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ReasoningDetails: []schemas.ChatReasoningDetails{
			{Index: 0, Type: schemas.BifrostReasoningDetailsTypeText, Text: schemas.Ptr("a")},
			{Index: 0, Type: schemas.BifrostReasoningDetailsTypeText, Signature: schemas.Ptr("s1")},
			{Index: 1, Type: schemas.BifrostReasoningDetailsTypeSummary, Summary: schemas.Ptr("b")},
		}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{}, "stop"),
	)
	want := []string{"thinking_delta", "block_end", "thinking_delta", "block_end", "done"}
	if got := kinds(events); !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if e := events[1].(*contract.StreamBlockEnd); e.Signature != "s1" {
		t.Errorf("first thinking end %+v", e)
	}
	plain := run(chunkOf(schemas.ChatStreamResponseChoiceDelta{Reasoning: schemas.Ptr("r")}, ""), chunkOf(schemas.ChatStreamResponseChoiceDelta{}, "stop"))
	if got := kinds(plain); !slices.Equal(got, []string{"thinking_delta", "block_end", "done"}) {
		t.Errorf("plain reasoning %v", got)
	}
	// A signature with no text first still opens a block.
	sigOnly := run(chunkOf(schemas.ChatStreamResponseChoiceDelta{ReasoningDetails: []schemas.ChatReasoningDetails{
		{Type: schemas.BifrostReasoningDetailsTypeText, Signature: schemas.Ptr("s")},
	}}, "stop"))
	if got := kinds(sigOnly); !slices.Equal(got, []string{"thinking_delta", "block_end", "done"}) || sigOnly[1].(*contract.StreamBlockEnd).Signature != "s" {
		t.Errorf("signature only %v", got)
	}
}

// A reply cut off at the output limit leaves its last tool call open (the engine reports it as
// truncated); parallel calls each get their own block.
func TestConverterToolCallsAndLength(t *testing.T) {
	call := func(i uint16, id, name, args string) schemas.ChatAssistantMessageToolCall {
		tc := schemas.ChatAssistantMessageToolCall{Index: i, Function: schemas.ChatAssistantMessageToolCallFunction{Arguments: args}}
		if id != "" {
			tc.ID, tc.Function.Name = schemas.Ptr(id), schemas.Ptr(name)
		}
		return tc
	}
	events := run(
		chunkOf(schemas.ChatStreamResponseChoiceDelta{Content: schemas.Ptr("calling")}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ToolCalls: []schemas.ChatAssistantMessageToolCall{call(7, "", "", "orphan")}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ToolCalls: []schemas.ChatAssistantMessageToolCall{call(0, "c1", "read", `{"path":`)}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ToolCalls: []schemas.ChatAssistantMessageToolCall{call(1, "c2", "ls", "{}")}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{ToolCalls: []schemas.ChatAssistantMessageToolCall{call(0, "", "", `"a"}`)}}, ""),
		chunkOf(schemas.ChatStreamResponseChoiceDelta{}, "length"),
	)
	want := []string{"text_delta", "block_end", "tool_call_start", "tool_call_args_delta", "tool_call_start", "tool_call_args_delta", "tool_call_args_delta", "block_end", "done"}
	if got := kinds(events); !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if e := events[6].(*contract.StreamToolCallArgsDelta); e.Index != 1 {
		t.Errorf("args went to block %d, want 1", e.Index)
	}
	if e := events[7].(*contract.StreamBlockEnd); e.Index != 1 {
		t.Errorf("closed block %d; the last call (block 2) must stay open", e.Index)
	}
	if d := events[8].(*contract.StreamDone); d.StopReason != contract.StopMaxTokens {
		t.Errorf("stop %s", d.StopReason)
	}
}

func TestConverterEndings(t *testing.T) {
	cut := run(chunkOf(schemas.ChatStreamResponseChoiceDelta{Content: schemas.Ptr("partial")}, ""))
	if e, ok := cut[len(cut)-1].(*contract.StreamError); !ok || e.Error.Code != contract.ErrNetwork || !e.Error.Retryable {
		t.Errorf("a stream without a finish reason ended with %v", kinds(cut))
	}
	failed := run(
		chunkOf(schemas.ChatStreamResponseChoiceDelta{Content: schemas.Ptr("x")}, ""),
		&schemas.BifrostStreamChunk{BifrostError: &schemas.BifrostError{StatusCode: schemas.Ptr(529), Error: &schemas.ErrorField{Message: "Overloaded"}}},
	)
	if e, ok := failed[len(failed)-1].(*contract.StreamError); !ok || e.Error.Code != contract.ErrOverloaded {
		t.Errorf("error chunk ended with %v", kinds(failed))
	}
	if got := stopReason("", true); got != contract.StopToolUse {
		t.Errorf("tool calls without a finish reason: %s", got)
	}
}

func TestUsagePatch(t *testing.T) {
	p := usagePatch(&schemas.BifrostLLMUsage{
		PromptTokens: 1000, CompletionTokens: 50, ReasoningTokens: 3,
		PromptTokensDetails: &schemas.ChatPromptTokensDetails{
			CachedReadTokens: 600, CachedWriteTokens: 300,
			CachedWriteTokenDetails: &schemas.ChatCachedWriteTokenDetails{CachedWriteTokens1h: 100},
		},
		CompletionTokensDetails: &schemas.ChatCompletionTokensDetails{ReasoningTokens: 20},
	})
	u := p.Apply(contract.Usage{})
	if u.InputTokens != 100 || u.OutputTokens != 50 || u.CacheReadTokens != 600 || u.CacheWriteTokens != 300 ||
		u.CacheWrite1hTokens != 100 || u.ReasoningTokens == nil || *u.ReasoningTokens != 20 {
		t.Errorf("usage %+v", u)
	}
	if u := usagePatch(&schemas.BifrostLLMUsage{PromptTokens: 5, CompletionTokens: 1}).Apply(contract.Usage{}); u.InputTokens != 5 || u.ReasoningTokens != nil {
		t.Errorf("plain usage %+v", u)
	}
}

func TestProviderErrorMapping(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		e    *schemas.BifrostError
		code contract.ErrorCode
	}{
		{nil, contract.ErrUnknown},
		{&schemas.BifrostError{StatusCode: schemas.Ptr(413), Error: &schemas.ErrorField{Message: "Request exceeds the maximum size"}}, contract.ErrContextOverflow},
		{&schemas.BifrostError{Error: &schemas.ErrorField{Message: "This model's maximum context length is 8192 tokens"}}, contract.ErrContextOverflow},
		{&schemas.BifrostError{StatusCode: schemas.Ptr(429), Error: &schemas.ErrorField{Message: "ThrottlingException: Too many tokens, please wait"}}, contract.ErrRateLimit},
		{&schemas.BifrostError{Type: str("overloaded_error"), Error: &schemas.ErrorField{Message: "busy"}}, contract.ErrOverloaded},
		{&schemas.BifrostError{StatusCode: schemas.Ptr(403), Error: &schemas.ErrorField{Message: "forbidden"}}, contract.ErrAuth},
		{&schemas.BifrostError{StatusCode: schemas.Ptr(502), Error: &schemas.ErrorField{Message: "bad gateway"}}, contract.ErrNetwork},
		{&schemas.BifrostError{Error: &schemas.ErrorField{Error: errors.New("dial tcp: connection refused")}}, contract.ErrNetwork},
		{&schemas.BifrostError{Error: &schemas.ErrorField{Error: context.Canceled}}, contract.ErrUnknown},
	}
	for i, tc := range cases {
		if got := providerError(tc.e); got.Code != tc.code {
			t.Errorf("case %d: %+v, want %s", i, got, tc.code)
		}
	}
	if !isOverflow("prompt is too long: 213462 tokens > 200000 maximum", 400) || isOverflow("rate limit: too many tokens", 400) {
		t.Error("overflow patterns")
	}
}

func TestReasoningEffortAndTools(t *testing.T) {
	for l, want := range map[contract.ThinkingLevel]string{
		contract.ThinkingOff: "", "": "", contract.ThinkingLow: "low", contract.ThinkingHigh: "high", contract.ThinkingMax: "high",
	} {
		if got := reasoningEffort(l); got != want {
			t.Errorf("%q: %q, want %q", l, got, want)
		}
	}
	if _, err := chatTool(contract.ToolSpec{Name: "bad", InputSchema: []byte(`[1]`)}); err == nil {
		t.Error("an invalid schema was accepted")
	}
	tool, err := chatTool(contract.ToolSpec{Name: "none", Cache: &contract.CacheHint{Breakpoint: true, TTL: "1h"}})
	if err != nil || tool.Function.Parameters.Type != "object" || tool.CacheControl == nil || *tool.CacheControl.TTL != "1h" {
		t.Errorf("%+v %v", tool, err)
	}
}

func TestMessageConversion(t *testing.T) {
	info := contract.ModelInfo{ID: "m", Provider: "anthropic", MaxOutputTokens: 777}
	req := &contract.Request{Messages: contract.Messages{
		&contract.UserMessage{Content: contract.Blocks{&contract.ImageBlock{MimeType: "image/png", Data: "AAAA"}}, Cache: &contract.CacheHint{Breakpoint: true}},
		&contract.UserMessage{Content: contract.Blocks{}},
		&contract.AssistantMessage{Provider: "anthropic", Model: "m", Content: contract.Blocks{
			&contract.ThinkingBlock{Redacted: true, Signature: "enc"}, &contract.ThinkingBlock{Thinking: " "},
			&contract.ToolCallBlock{ID: "c1", Name: "ls"},
		}},
		&contract.ToolResultMessage{ToolCallID: "c1", IsError: true, Content: contract.Blocks{}},
		&contract.AssistantMessage{Provider: "anthropic", Model: "m", StopReason: contract.StopAborted, Content: contract.Blocks{&contract.TextBlock{Text: ""}}},
	}}
	br, err := buildRequest(schemas.Anthropic, info, req)
	if err != nil {
		t.Fatal(err)
	}
	if *br.Params.MaxCompletionTokens != 777 || br.Params.Reasoning != nil {
		t.Errorf("params %+v", br.Params)
	}
	if len(br.Input) != 3 {
		t.Fatalf("%d messages: %+v", len(br.Input), br.Input)
	}
	img := br.Input[0].Content.ContentBlocks[0]
	if img.ImageURLStruct == nil || img.ImageURLStruct.URL != "data:image/png;base64,AAAA" || img.CacheControl == nil {
		t.Errorf("image %+v", img)
	}
	am := br.Input[1].ChatAssistantMessage
	if len(am.ReasoningDetails) != 1 || am.ReasoningDetails[0].Type != schemas.BifrostReasoningDetailsTypeEncrypted || am.ToolCalls[0].Function.Arguments != "{}" {
		t.Errorf("assistant %+v", am)
	}
	tr := br.Input[2]
	if *tr.IsError != true || *tr.Content.ContentBlocks[0].Text != "(no output)" {
		t.Errorf("tool result %+v", tr)
	}
}

// TestMaxOutputTokens: a request's cap below the model's limit is sent; one above it is clamped to
// the limit; none sends the limit; a model without a limit takes the cap as given.
func TestMaxOutputTokens(t *testing.T) {
	for _, c := range []struct {
		limit, cap int
		want       *int
	}{
		{1000, 0, ptr(1000)},
		{1000, 300, ptr(300)},
		{1000, 5000, ptr(1000)},
		{0, 300, ptr(300)},
		{0, 0, nil},
	} {
		br, err := buildRequest(schemas.OpenRouter, contract.ModelInfo{ID: "m", MaxOutputTokens: c.limit}, &contract.Request{MaxOutputTokens: c.cap})
		if err != nil {
			t.Fatal(err)
		}
		got := br.Params.MaxCompletionTokens
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("limit %d, cap %d: sent %v, want %v", c.limit, c.cap, deref(got), deref(c.want))
		}
	}
}

func ptr(n int) *int { return &n }

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
