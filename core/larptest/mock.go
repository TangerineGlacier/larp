package larptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultModel is the ModelInfo a MockProvider reports unless configured otherwise.
var DefaultModel = contract.ModelInfo{
	ID:               "mock-1",
	Provider:         "mock",
	API:              "mock",
	DisplayName:      "Mock Model",
	ContextWindow:    200_000,
	MaxOutputTokens:  8_192,
	SupportsImages:   true,
	SupportsThinking: true,
	Pricing:          &contract.ModelPricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3.75},
}

// TurnScript is the scripted response to one provider call.
type TurnScript struct {
	// Events are sent in order. Tool-call starts with an empty ID get "call_<call>_<n>".
	Events []contract.ProviderEvent
	// Delay is waited before each event.
	Delay time.Duration
	// NilChannel makes Stream return a nil channel (a contract violation, for testing).
	NilChannel bool
	// Panic makes Stream panic synchronously (a contract violation, for testing).
	Panic bool
}

// MockProvider is a contract.Provider that replays scripted turns. It is safe for
// concurrent use. When the script runs out it answers with an invalid_request error.
type MockProvider struct {
	info   contract.ModelInfo
	script func(req *contract.Request, call int) TurnScript

	mu       sync.Mutex
	calls    int
	requests []*contract.Request
	counts   map[string]int // events sent so far, by StreamEventType
	pauses   []*Pause
	// Retry control, as a provider that retries on its own would offer (contract.RetryController).
	retrySet     bool
	retryOn      bool
	retryAborted int
}

// NewMockProvider replays turns in order, one per Stream call.
func NewMockProvider(turns ...TurnScript) *MockProvider {
	return NewMockProviderFunc(func(_ *contract.Request, call int) TurnScript {
		if call < len(turns) {
			return turns[call]
		}
		return Turn().Error(contract.ErrInvalidRequest, fmt.Sprintf("mock: no scripted turn %d (script has %d)", call+1, len(turns))).Build()
	})
}

// NewMockProviderFunc computes each turn from the request and the 0-based call index.
func NewMockProviderFunc(fn func(req *contract.Request, call int) TurnScript) *MockProvider {
	return &MockProvider{info: DefaultModel, script: fn, counts: map[string]int{}}
}

// WithInfo sets the reported ModelInfo and returns m.
func (m *MockProvider) WithInfo(info contract.ModelInfo) *MockProvider {
	m.info = info
	return m
}

// SetAutoRetry implements contract.RetryController by recording the setting.
func (m *MockProvider) SetAutoRetry(enabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retrySet, m.retryOn = true, enabled
}

// AbortRetry implements contract.RetryController by counting the calls.
func (m *MockProvider) AbortRetry() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retryAborted++
}

// AutoRetry returns the last SetAutoRetry value, and whether it was ever called.
func (m *MockProvider) AutoRetry() (enabled, set bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retryOn, m.retrySet
}

// RetryAborts returns how many times AbortRetry was called.
func (m *MockProvider) RetryAborts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retryAborted
}

// Info implements contract.Provider.
func (m *MockProvider) Info() contract.ModelInfo { return m.info }

// Calls returns how many times Stream was called.
func (m *MockProvider) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// Requests returns deep copies of every request received, in order.
func (m *MockProvider) Requests() []*contract.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*contract.Request(nil), m.requests...)
}

// Pause is a point at which a MockProvider stream stops until resumed.
type Pause struct {
	kind    string
	n       int
	reached chan struct{}
	resume  chan struct{}
	once    sync.Once
	rOnce   sync.Once
}

// Reached is closed when the stream arrives at the pause point.
func (p *Pause) Reached() <-chan struct{} { return p.reached }

// Resume lets the paused stream continue. It is safe to call more than once.
func (p *Pause) Resume() { p.rOnce.Do(func() { close(p.resume) }) }

// PauseAt makes the stream stop just before sending the n-th (1-based) event of kind
// (a contract.StreamType* value), counted across all calls. Use it to cancel at a precise
// point: wait on Reached, cancel, then (optionally) Resume.
func (m *MockProvider) PauseAt(kind string, n int) *Pause {
	p := &Pause{kind: kind, n: n, reached: make(chan struct{}), resume: make(chan struct{})}
	m.mu.Lock()
	m.pauses = append(m.pauses, p)
	m.mu.Unlock()
	return p
}

// Stream implements contract.Provider.
func (m *MockProvider) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	m.mu.Lock()
	call := m.calls
	m.calls++
	if c, err := req.Clone(); err == nil {
		m.requests = append(m.requests, c)
	} else {
		m.requests = append(m.requests, req)
	}
	m.mu.Unlock()

	turn := m.script(req, call)
	if turn.Panic {
		panic("mock provider: scripted panic")
	}
	if turn.NilChannel {
		return nil
	}
	events := assignToolCallIDs(turn.Events, call)
	ch := make(chan contract.ProviderEvent)
	go func() {
		defer close(ch)
		for _, e := range events {
			if !m.waitPause(ctx, e.StreamEventType()) {
				return
			}
			if turn.Delay > 0 {
				t := time.NewTimer(turn.Delay)
				select {
				case <-t.C:
				case <-ctx.Done():
					t.Stop()
					return
				}
			}
			select {
			case ch <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

// waitPause counts the event and blocks at a matching pause. It returns false if ctx
// ended while paused.
func (m *MockProvider) waitPause(ctx context.Context, kind string) bool {
	m.mu.Lock()
	m.counts[kind]++
	n := m.counts[kind]
	var hit *Pause
	for _, p := range m.pauses {
		if p.kind == kind && p.n == n {
			hit = p
			break
		}
	}
	m.mu.Unlock()
	if hit == nil {
		return true
	}
	hit.once.Do(func() { close(hit.reached) })
	select {
	case <-hit.resume:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

func assignToolCallIDs(events []contract.ProviderEvent, call int) []contract.ProviderEvent {
	out := make([]contract.ProviderEvent, len(events))
	n := 0
	for i, e := range events {
		if s, ok := e.(*contract.StreamToolCallStart); ok && s.ID == "" {
			n++
			cp := *s
			cp.ID = fmt.Sprintf("call_%d_%d", call+1, n)
			out[i] = &cp
			continue
		}
		out[i] = e
	}
	return out
}

// TurnBuilder builds a TurnScript from content blocks. Create one with Turn.
type TurnBuilder struct {
	chunk    int
	delay    time.Duration
	blocks   []scriptBlock
	usage    *contract.UsagePatch
	retries  []contract.StreamRetry
	stop     contract.StopReason
	err      *contract.ProviderError
	noEnd    bool
	extra    []contract.ProviderEvent
	badIndex bool
	model    string
}

type scriptBlock struct {
	kind      contract.BlockType
	text      string
	signature string
	redacted  bool
	id, name  string
	rawArgs   string
}

// Turn starts a TurnScript builder. Text and arguments stream in 8-byte chunks by default.
func Turn() *TurnBuilder { return &TurnBuilder{chunk: 8} }

// Chunk sets the delta size in bytes (minimum 1). Chunks never split a UTF-8 sequence.
func (b *TurnBuilder) Chunk(n int) *TurnBuilder { b.chunk = max(n, 1); return b }

// Delay waits d before each event.
func (b *TurnBuilder) Delay(d time.Duration) *TurnBuilder { b.delay = d; return b }

// Model sets the model reported in StreamStart.
func (b *TurnBuilder) Model(id string) *TurnBuilder { b.model = id; return b }

// Text adds a text block.
func (b *TurnBuilder) Text(s string) *TurnBuilder {
	b.blocks = append(b.blocks, scriptBlock{kind: contract.BlockText, text: s})
	return b
}

// Thinking adds a thinking block with a replay signature.
func (b *TurnBuilder) Thinking(s, signature string) *TurnBuilder {
	b.blocks = append(b.blocks, scriptBlock{kind: contract.BlockThinking, text: s, signature: signature})
	return b
}

// RedactedThinking adds a redacted thinking block.
func (b *TurnBuilder) RedactedThinking(signature string) *TurnBuilder {
	b.blocks = append(b.blocks, scriptBlock{kind: contract.BlockThinking, signature: signature, redacted: true})
	return b
}

// ToolCall adds a tool call with an automatic ID (call_<call>_<n>). args is raw JSON text
// and is streamed as-is, so invalid JSON produces an args error in the engine.
func (b *TurnBuilder) ToolCall(name, args string) *TurnBuilder {
	return b.ToolCallID("", name, args)
}

// ToolCallID adds a tool call with an explicit ID.
func (b *TurnBuilder) ToolCallID(id, name, args string) *TurnBuilder {
	b.blocks = append(b.blocks, scriptBlock{kind: contract.BlockToolCall, id: id, name: name, rawArgs: args})
	return b
}

// Usage reports input and output tokens before the terminal event.
func (b *TurnBuilder) Usage(input, output int64) *TurnBuilder {
	b.usage = &contract.UsagePatch{InputTokens: &input, OutputTokens: &output}
	return b
}

// UsagePatch reports an arbitrary usage patch before the terminal event.
func (b *TurnBuilder) UsagePatch(p contract.UsagePatch) *TurnBuilder { b.usage = &p; return b }

// Retry emits a StreamRetry right after StreamStart.
func (b *TurnBuilder) Retry(attempt int, delayMs int64, code contract.ErrorCode) *TurnBuilder {
	b.retries = append(b.retries, contract.StreamRetry{
		Attempt: attempt, DelayMs: delayMs,
		Error: contract.ProviderError{Message: "transient " + string(code), Code: code, Retryable: true},
	})
	return b
}

// MaxTokens ends with StopMaxTokens.
func (b *TurnBuilder) MaxTokens() *TurnBuilder { b.stop = contract.StopMaxTokens; return b }

// Error ends the stream with a StreamError instead of StreamDone.
func (b *TurnBuilder) Error(code contract.ErrorCode, message string) *TurnBuilder {
	b.err = &contract.ProviderError{Message: message, Code: code}
	return b
}

// NoTerminal closes the channel without StreamDone or StreamError (a contract violation).
func (b *TurnBuilder) NoTerminal() *TurnBuilder { b.noEnd = true; return b }

// AfterTerminal sends extra events after the terminal event (a contract violation).
func (b *TurnBuilder) AfterTerminal(events ...contract.ProviderEvent) *TurnBuilder {
	b.extra = append(b.extra, events...)
	return b
}

// BadIndex sends a delta for a block index that was never opened (a contract violation).
func (b *TurnBuilder) BadIndex() *TurnBuilder { b.badIndex = true; return b }

// Build returns the TurnScript.
func (b *TurnBuilder) Build() TurnScript {
	var evs []contract.ProviderEvent
	evs = append(evs, &contract.StreamStart{Model: b.model})
	for i := range b.retries {
		r := b.retries[i]
		evs = append(evs, &r)
	}
	hasToolCall := false
	for i, blk := range b.blocks {
		switch blk.kind {
		case contract.BlockText:
			for _, c := range chunks(blk.text, b.chunk) {
				evs = append(evs, &contract.StreamTextDelta{Index: i, Delta: c})
			}
			evs = append(evs, &contract.StreamBlockEnd{Index: i})
		case contract.BlockThinking:
			for _, c := range chunks(blk.text, b.chunk) {
				evs = append(evs, &contract.StreamThinkingDelta{Index: i, Delta: c})
			}
			if blk.text == "" { // a redacted block still needs to be opened
				evs = append(evs, &contract.StreamThinkingDelta{Index: i})
			}
			evs = append(evs, &contract.StreamBlockEnd{Index: i, Signature: blk.signature, Redacted: blk.redacted})
		case contract.BlockToolCall:
			hasToolCall = true
			evs = append(evs, &contract.StreamToolCallStart{Index: i, ID: blk.id, Name: blk.name})
			for _, c := range chunks(blk.rawArgs, b.chunk) {
				evs = append(evs, &contract.StreamToolCallArgsDelta{Index: i, Delta: c})
			}
			evs = append(evs, &contract.StreamBlockEnd{Index: i})
		}
	}
	if b.badIndex {
		evs = append(evs, &contract.StreamTextDelta{Index: len(b.blocks) + 41, Delta: "?"})
	}
	if b.usage != nil {
		evs = append(evs, &contract.StreamUsage{Usage: *b.usage})
	}
	if !b.noEnd {
		switch {
		case b.err != nil:
			evs = append(evs, &contract.StreamError{Error: *b.err})
		default:
			stop := b.stop
			if stop == "" {
				stop = contract.StopEndTurn
				if hasToolCall {
					stop = contract.StopToolUse
				}
			}
			evs = append(evs, &contract.StreamDone{StopReason: stop})
		}
	}
	evs = append(evs, b.extra...)
	return TurnScript{Events: evs, Delay: b.delay}
}

// chunks splits s into pieces of at most n bytes without splitting UTF-8 sequences.
func chunks(s string, n int) []string {
	var out []string
	for len(s) > 0 {
		end := min(n, len(s))
		for end < len(s) && end > 0 && !utf8Start(s[end]) {
			end--
		}
		if end == 0 { // a single rune longer than n bytes
			end = n
			for end < len(s) && !utf8Start(s[end]) {
				end++
			}
		}
		out = append(out, s[:end])
		s = s[end:]
	}
	return out
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// Script is the JSON format read by LoadScript and `larp-rpc --mock`.
//
//	{"model": {…ModelInfo…},                     // optional
//	 "turns": [
//	   {"thinking": "…", "text": "…",
//	    "toolCalls": [{"name": "read", "args": {"path": "a.go"}}],
//	    "usage": {"input": 100, "output": 20},
//	    "stop": "length",                        // optional; inferred otherwise
//	    "error": {"code": "overloaded", "message": "busy"},
//	    "chunk": 8, "delayMs": 20},
//	   {"events": [{"type": "start"}, …]}         // raw provider events
//	 ]}
type Script struct {
	Model *contract.ModelInfo `json:"model,omitempty"`
	Turns []ScriptTurn        `json:"turns"`
}

// ScriptTurn is one turn of a Script.
type ScriptTurn struct {
	Thinking  string                  `json:"thinking,omitempty"`
	Text      string                  `json:"text,omitempty"`
	ToolCalls []ScriptToolCall        `json:"toolCalls,omitempty"`
	Usage     *contract.UsagePatch    `json:"usage,omitempty"`
	Stop      contract.StopReason     `json:"stop,omitempty"`
	Error     *contract.ProviderError `json:"error,omitempty"`
	Chunk     int                     `json:"chunk,omitempty"`
	DelayMs   int64                   `json:"delayMs,omitempty"`
	Events    []json.RawMessage       `json:"events,omitempty"`
}

// ScriptToolCall is a tool call in a ScriptTurn.
type ScriptToolCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// ParseScript decodes a Script and builds a MockProvider from it.
func ParseScript(data []byte) (*MockProvider, error) {
	var s Script
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("mock script: %w", err)
	}
	turns := make([]TurnScript, 0, len(s.Turns))
	for i, t := range s.Turns {
		ts, err := t.build()
		if err != nil {
			return nil, fmt.Errorf("mock script: turn %d: %w", i+1, err)
		}
		turns = append(turns, ts)
	}
	m := NewMockProvider(turns...)
	if s.Model != nil {
		m.WithInfo(*s.Model)
	}
	return m, nil
}

func (t ScriptTurn) build() (TurnScript, error) {
	if len(t.Events) > 0 {
		if t.Text != "" || t.Thinking != "" || len(t.ToolCalls) > 0 || t.Error != nil || t.Usage != nil || t.Stop != "" {
			return TurnScript{}, fmt.Errorf("\"events\" cannot be combined with other turn fields")
		}
		ts := TurnScript{Delay: time.Duration(t.DelayMs) * time.Millisecond}
		for j, raw := range t.Events {
			e, err := contract.UnmarshalProviderEvent(raw)
			if err != nil {
				return TurnScript{}, fmt.Errorf("event %d: %w", j+1, err)
			}
			ts.Events = append(ts.Events, e)
		}
		return ts, nil
	}
	b := Turn().Delay(time.Duration(t.DelayMs) * time.Millisecond)
	if t.Chunk > 0 {
		b.Chunk(t.Chunk)
	}
	if t.Thinking != "" {
		b.Thinking(t.Thinking, "mock-signature")
	}
	if t.Text != "" {
		b.Text(t.Text)
	}
	for _, c := range t.ToolCalls {
		if c.Name == "" {
			return TurnScript{}, fmt.Errorf("tool call without a name")
		}
		args := string(c.Args)
		if args == "" {
			args = "{}"
		}
		b.ToolCallID(c.ID, c.Name, args)
	}
	if t.Usage != nil {
		b.UsagePatch(*t.Usage)
	}
	switch t.Stop {
	case "", contract.StopEndTurn, contract.StopToolUse:
		b.stop = t.Stop
	case contract.StopMaxTokens:
		b.MaxTokens()
	default:
		return TurnScript{}, fmt.Errorf("stop must be stop, toolUse, or length, not %q", t.Stop)
	}
	if t.Error != nil {
		b.Error(t.Error.Code, t.Error.Message)
	}
	return b.Build(), nil
}

// LoadScript reads a Script file (see Script) and builds a MockProvider from it.
func LoadScript(path string) (*MockProvider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mock script: %w", err)
	}
	return ParseScript(data)
}
