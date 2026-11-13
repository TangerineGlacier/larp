package bifrostx

import (
	"context"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/contract"
)

// converter turns Bifrost's chat stream chunks into larp provider events. Bifrost streams OpenAI-
// shaped deltas: reasoning in reasoning_details (text, then a separate signature), text in content,
// and tool calls by their index among the calls (ID and name first, then argument fragments).
// larp wants numbered blocks, each closed by a block_end, so the converter numbers them in order of
// appearance and closes text and thinking blocks when something else starts.
type converter struct {
	emit func(contract.ProviderEvent) bool

	next     int // the next block index
	text     int // the open text block, or -1
	thinking int // the open thinking block, or -1
	// thinkingKey identifies the open thinking block in reasoning_details (its index there).
	thinkingKey int
	signature   string
	tools       map[uint16]int // tool call index in the stream -> open block index
	toolOrder   []int
	finish      string
	usage       *schemas.BifrostLLMUsage
}

func newConverter(emit func(contract.ProviderEvent) bool) *converter {
	return &converter{emit: emit, text: -1, thinking: -1, tools: map[uint16]int{}}
}

// chunk handles one streamed chat response. It returns false when the consumer is gone.
func (c *converter) chunk(r *schemas.BifrostChatResponse) bool {
	if r.Usage != nil {
		c.usage = r.Usage
	}
	for _, choice := range r.Choices {
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			c.finish = *choice.FinishReason
		}
		if choice.ChatStreamResponseChoice == nil || choice.Delta == nil {
			continue
		}
		if !c.delta(choice.Delta) {
			return false
		}
	}
	return true
}

func (c *converter) delta(d *schemas.ChatStreamResponseChoiceDelta) bool {
	if len(d.ReasoningDetails) > 0 {
		for _, rd := range d.ReasoningDetails {
			if !c.reasoning(rd) {
				return false
			}
		}
	} else if d.Reasoning != nil && *d.Reasoning != "" { // reasoning without details (some OpenAI-compatible APIs)
		if !c.thinkingText(c.thinkingKey, *d.Reasoning) {
			return false
		}
	}
	if d.Content != nil && *d.Content != "" {
		if !c.closeThinking() {
			return false
		}
		if c.text < 0 {
			c.text = c.open()
		}
		if !c.emit(&contract.StreamTextDelta{Index: c.text, Delta: *d.Content}) {
			return false
		}
	}
	for _, tc := range d.ToolCalls {
		if !c.toolCall(tc) {
			return false
		}
	}
	return true
}

func (c *converter) reasoning(rd schemas.ChatReasoningDetails) bool {
	switch rd.Type {
	case schemas.BifrostReasoningDetailsTypeEncrypted:
		// Redacted (Anthropic) or encrypted (OpenAI) reasoning: a block with no text whose payload
		// is replayed as the signature.
		if rd.Data == nil || *rd.Data == "" {
			return true
		}
		if !c.closeThinking() || !c.closeText() {
			return false
		}
		i := c.open()
		return c.emit(&contract.StreamThinkingDelta{Index: i, Delta: ""}) &&
			c.emit(&contract.StreamBlockEnd{Index: i, Signature: *rd.Data, Redacted: true})
	case schemas.BifrostReasoningDetailsTypeSummary:
		if rd.Summary != nil && !c.thinkingText(rd.Index, *rd.Summary) {
			return false
		}
	default:
		if rd.Text != nil && !c.thinkingText(rd.Index, *rd.Text) {
			return false
		}
	}
	if rd.Signature != nil && *rd.Signature != "" {
		if c.thinking < 0 { // a signature before any text: the block holds no visible reasoning
			if !c.thinkingText(rd.Index, "") {
				return false
			}
		}
		c.signature += *rd.Signature
	}
	return true
}

// thinkingText adds reasoning text to the thinking block with key, opening it (and closing other
// blocks) when it is not the open one.
func (c *converter) thinkingText(key int, text string) bool {
	if c.thinking >= 0 && c.thinkingKey != key {
		if !c.closeThinking() {
			return false
		}
	}
	if c.thinking < 0 {
		if !c.closeText() {
			return false
		}
		c.thinking, c.thinkingKey = c.open(), key
	}
	return c.emit(&contract.StreamThinkingDelta{Index: c.thinking, Delta: text})
}

func (c *converter) toolCall(tc schemas.ChatAssistantMessageToolCall) bool {
	i, open := c.tools[tc.Index]
	if !open {
		if tc.ID == nil || *tc.ID == "" || tc.Function.Name == nil || *tc.Function.Name == "" {
			return true // a fragment before its call started; nothing to attach it to
		}
		if !c.closeThinking() || !c.closeText() {
			return false
		}
		i = c.open()
		c.tools[tc.Index] = i
		c.toolOrder = append(c.toolOrder, i)
		if !c.emit(&contract.StreamToolCallStart{Index: i, ID: *tc.ID, Name: *tc.Function.Name}) {
			return false
		}
	}
	if tc.Function.Arguments == "" {
		return true
	}
	return c.emit(&contract.StreamToolCallArgsDelta{Index: i, Delta: tc.Function.Arguments})
}

func (c *converter) open() int {
	i := c.next
	c.next++
	return i
}

func (c *converter) closeText() bool {
	if c.text < 0 {
		return true
	}
	i := c.text
	c.text = -1
	return c.emit(&contract.StreamBlockEnd{Index: i})
}

func (c *converter) closeThinking() bool {
	if c.thinking < 0 {
		return true
	}
	i, sig := c.thinking, c.signature
	c.thinking, c.signature = -1, ""
	return c.emit(&contract.StreamBlockEnd{Index: i, Signature: sig})
}

// finishStream closes every open block and sends usage and the terminal event. A stream that
// ended without a finish reason was cut off (the connection dropped), which is an error.
func (c *converter) finishStream() {
	if c.finish == "" {
		c.emit(&contract.StreamError{Error: contract.ProviderError{
			Message: "the provider's stream ended without a finish reason", Code: contract.ErrNetwork, Retryable: true,
		}})
		return
	}
	stop := stopReason(c.finish, len(c.toolOrder) > 0)
	// A response cut off at the output limit leaves its last tool call unfinished; the engine
	// reports it with ArgsError, so it stays open (D-037).
	if !c.closeThinking() || !c.closeText() {
		return
	}
	for k, i := range c.toolOrder {
		if stop == contract.StopMaxTokens && k == len(c.toolOrder)-1 {
			break
		}
		if !c.emit(&contract.StreamBlockEnd{Index: i}) {
			return
		}
	}
	if c.usage != nil && !c.emit(&contract.StreamUsage{Usage: usagePatch(c.usage)}) {
		return
	}
	c.emit(&contract.StreamDone{StopReason: stop})
}

// stopReason maps Bifrost's (OpenAI's) finish reasons, and Anthropic's in case one passes through.
func stopReason(finish string, hasTools bool) contract.StopReason {
	switch finish {
	case "tool_calls", "tool_use", "function_call":
		return contract.StopToolUse
	case "length", "max_tokens", "model_context_window_exceeded":
		return contract.StopMaxTokens
	}
	if hasTools {
		return contract.StopToolUse
	}
	return contract.StopEndTurn
}

// usagePatch converts Bifrost usage. Bifrost's prompt tokens include cache reads and writes; larp's
// input tokens (like pi's) do not.
func usagePatch(u *schemas.BifrostLLMUsage) contract.UsagePatch {
	ptr := func(n int) *int64 { v := int64(n); return &v }
	var read, write, write1h int
	if d := u.PromptTokensDetails; d != nil {
		read, write = d.CachedReadTokens, d.CachedWriteTokens
		if wd := d.CachedWriteTokenDetails; wd != nil {
			write1h = wd.CachedWriteTokens1h
		}
	}
	input := max(u.PromptTokens-read-write, 0)
	p := contract.UsagePatch{
		InputTokens: ptr(input), OutputTokens: ptr(u.CompletionTokens),
		CacheReadTokens: ptr(read), CacheWriteTokens: ptr(write),
	}
	if write1h > 0 {
		p.CacheWrite1hTokens = ptr(write1h)
	}
	reasoning := u.ReasoningTokens
	if d := u.CompletionTokensDetails; d != nil && d.ReasoningTokens > 0 {
		reasoning = d.ReasoningTokens
	}
	if reasoning > 0 {
		p.ReasoningTokens = ptr(reasoning)
	}
	return p
}

// drain empties an abandoned Bifrost stream in the background, so Bifrost's sender is never blocked.
func drain(ch <-chan *schemas.BifrostStreamChunk) {
	go func() {
		for range ch { //nolint:revive // draining
		}
	}()
}

// firstChunk waits for the first chunk of a stream. It returns the stream's error when that chunk
// is one (the request failed before producing anything, so it may be retried), and ok=false when
// ctx ended first. A stream that closes at once yields a nil chunk.
func firstChunk(ctx context.Context, ch <-chan *schemas.BifrostStreamChunk) (first *schemas.BifrostStreamChunk, closed bool, berr *schemas.BifrostError, ok bool) {
	for {
		select {
		case <-ctx.Done():
			drain(ch)
			return nil, false, nil, false
		case chunk, open := <-ch:
			switch {
			case !open:
				return nil, true, nil, true
			case chunk == nil:
				continue
			case chunk.BifrostError != nil:
				drain(ch)
				return nil, false, chunk.BifrostError, true
			}
			return chunk, false, nil, true
		}
	}
}

// pump reads a Bifrost stream into events, starting with first (already read; nil when the stream
// closed at once), until it ends, the consumer stops, or ctx is done. A stream left early is
// drained in the background.
func pump(ctx context.Context, first *schemas.BifrostStreamChunk, closed bool, ch <-chan *schemas.BifrostStreamChunk, out chan<- contract.ProviderEvent) {
	emit := func(e contract.ProviderEvent) bool {
		select {
		case out <- e:
			return true
		case <-ctx.Done():
			return false
		}
	}
	c := newConverter(emit)
	// handle processes one chunk; it returns false when the stream is over for us.
	handle := func(chunk *schemas.BifrostStreamChunk) bool {
		if chunk.BifrostError != nil {
			if ctx.Err() == nil {
				emit(&contract.StreamError{Error: providerError(chunk.BifrostError)})
			}
			return false
		}
		return chunk.BifrostChatResponse == nil || c.chunk(chunk.BifrostChatResponse)
	}
	if closed {
		c.finishStream()
		return
	}
	if first != nil && !handle(first) {
		drain(ch)
		return
	}
	for {
		select {
		case <-ctx.Done():
			drain(ch)
			return
		case chunk, ok := <-ch:
			if !ok {
				if ctx.Err() == nil {
					c.finishStream()
				}
				return
			}
			if chunk != nil && !handle(chunk) {
				drain(ch)
				return
			}
		}
	}
}
