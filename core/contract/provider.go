package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"sync"
)

// ModelPricing is the price of a model in US dollars per million tokens.
// Its JSON is pi's ModelCost: input, output, cacheRead and cacheWrite.
type ModelPricing struct {
	InputPerMTok      float64 `json:"input"`
	OutputPerMTok     float64 `json:"output"`
	CacheReadPerMTok  float64 `json:"cacheRead"`
	CacheWritePerMTok float64 `json:"cacheWrite"`
}

// Cost prices the token counts in u.
func (p ModelPricing) Cost(u Usage) Cost {
	const perM = 1e6
	c := Cost{
		Input:      float64(u.InputTokens) * p.InputPerMTok / perM,
		Output:     float64(u.OutputTokens) * p.OutputPerMTok / perM,
		CacheRead:  float64(u.CacheReadTokens) * p.CacheReadPerMTok / perM,
		CacheWrite: float64(u.CacheWriteTokens) * p.CacheWritePerMTok / perM,
	}
	c.Total = c.Input + c.Output + c.CacheRead + c.CacheWrite
	return c
}

// ModelInfo describes the model behind a Provider. Its JSON is pi's Model (id, name, api,
// provider, contextWindow, maxTokens, reasoning, input, cost); the Go names kept their earlier
// spelling. A nil Pricing is written as a cost of zeros and read back as nil.
type ModelInfo struct {
	// ID is the provider's model identifier, e.g. "claude-sonnet-5-5".
	ID string
	// Provider names the provider, e.g. "anthropic". It matches the registry name.
	Provider string
	// DisplayName is the human-readable name (JSON "name").
	DisplayName string
	// API names the wire API the model is reached through, pi's "api" (for example
	// "anthropic-messages"). The engine copies it into every AssistantMessage, and providers use
	// it to decide whether thinking blocks can be replayed to another model.
	API string
	// ContextWindow is the maximum input plus output tokens per request.
	ContextWindow int
	// MaxOutputTokens is the maximum output tokens per response (JSON "maxTokens").
	MaxOutputTokens int
	// SupportsImages is true when the model takes image input (JSON "input" lists "image").
	SupportsImages bool
	// SupportsThinking is true when the model reasons (JSON "reasoning").
	SupportsThinking bool
	Pricing          *ModelPricing
}

// modelWire is the JSON form of a ModelInfo.
type modelWire struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	API           string       `json:"api"`
	Provider      string       `json:"provider"`
	Input         []string     `json:"input"`
	Cost          ModelPricing `json:"cost"`
	Reasoning     bool         `json:"reasoning"`
	ContextWindow int          `json:"contextWindow"`
	MaxTokens     int          `json:"maxTokens"`
}

// MarshalJSON writes pi's Model.
func (m ModelInfo) MarshalJSON() ([]byte, error) {
	w := modelWire{
		ID: m.ID, Name: m.DisplayName, API: m.API, Provider: m.Provider, Input: []string{"text"},
		Reasoning: m.SupportsThinking, ContextWindow: m.ContextWindow, MaxTokens: m.MaxOutputTokens,
	}
	if m.SupportsImages {
		w.Input = append(w.Input, "image")
	}
	if m.Pricing != nil {
		w.Cost = *m.Pricing
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads pi's Model. An all-zero cost reads as nil Pricing. Fields pi has that
// this contract does not model (baseUrl, headers, compat, …) are ignored.
func (m *ModelInfo) UnmarshalJSON(data []byte) error {
	var w modelWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*m = ModelInfo{
		ID: w.ID, Provider: w.Provider, DisplayName: w.Name, API: w.API, ContextWindow: w.ContextWindow,
		MaxOutputTokens: w.MaxTokens, SupportsThinking: w.Reasoning,
	}
	for _, in := range w.Input {
		if in == "image" {
			m.SupportsImages = true
		}
	}
	if w.Cost != (ModelPricing{}) {
		c := w.Cost
		m.Pricing = &c
	}
	return nil
}

// ToolSpec is a tool declaration sent to the model. It is pi's Tool: its JSON name for the
// schema is "parameters".
type ToolSpec struct {
	Name string `json:"name"`
	// Description is written for the model.
	Description string `json:"description"`
	// InputSchema is the JSON Schema of the tool's arguments (a JSON object schema), JSON
	// "parameters".
	InputSchema json.RawMessage `json:"parameters"`
	// Cache is an optional caching hint (a larp extra).
	Cache *CacheHint `json:"cacheHint,omitempty"`
	// Exposure says whether the tool is declared to the model by default (a larp extra; the
	// zero value means active). It is not part of what the model is sent.
	Exposure ToolExposure `json:"exposure,omitempty"`
}

// ToolExposure says whether a tool is declared to the model.
type ToolExposure string

// Tool exposures.
const (
	// ExposureActive tools are declared to the model. This is the default.
	ExposureActive ToolExposure = "active"
	// ExposureDeferred tools are registered and can run, but the model is not told about
	// them until a PrepareRequest hook activates them (adding their names to
	// RequestState.ActiveTools). Once declared they stay declared until a hook drops them.
	ExposureDeferred ToolExposure = "deferred"
)

// ThinkingLevel requests an amount of model reasoning. Providers map it to their own
// settings and ignore it for models without thinking support.
type ThinkingLevel string

// Thinking levels.
const (
	ThinkingOff     ThinkingLevel = "off"
	ThinkingMinimal ThinkingLevel = "minimal"
	ThinkingLow     ThinkingLevel = "low"
	ThinkingMedium  ThinkingLevel = "medium"
	ThinkingHigh    ThinkingLevel = "high"
	ThinkingXHigh   ThinkingLevel = "xhigh"
	ThinkingMax     ThinkingLevel = "max"
)

// thinkingOrder lists the levels from least to most reasoning.
var thinkingOrder = []ThinkingLevel{ThinkingOff, ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh, ThinkingMax}

// ValidThinkingLevel reports whether l is one of the defined levels.
func ValidThinkingLevel(l ThinkingLevel) bool {
	return slices.Contains(thinkingOrder, l)
}

// SupportedThinkingLevels lists the levels a model accepts: only "off" for a model that does not
// reason, otherwise "off" to "high". ("xhigh" and "max" need a per-model level map, which
// ModelInfo does not carry yet.)
func SupportedThinkingLevels(m ModelInfo) []ThinkingLevel {
	if !m.SupportsThinking {
		return []ThinkingLevel{ThinkingOff}
	}
	return slices.Clone(thinkingOrder[:5])
}

// ClampThinkingLevel returns l when the model supports it and otherwise the nearest supported
// level, preferring a higher one, as pi does.
func ClampThinkingLevel(m ModelInfo, l ThinkingLevel) ThinkingLevel {
	avail := SupportedThinkingLevels(m)
	if slices.Contains(avail, l) {
		return l
	}
	at := slices.Index(thinkingOrder, l)
	if at < 0 {
		return avail[0]
	}
	for _, c := range thinkingOrder[at:] {
		if slices.Contains(avail, c) {
			return c
		}
	}
	for i := at - 1; i >= 0; i-- {
		if slices.Contains(avail, thinkingOrder[i]) {
			return thinkingOrder[i]
		}
	}
	return avail[0]
}

// Request is one provider call. The system prompt and the tools travel inside Messages, as
// system messages (see SystemMessage); read them with the Tools and SystemPrompt methods, or
// with CollapseSystemMessages for an API that has no mid-conversation system messages.
type Request struct {
	Messages Messages `json:"messages"`
	// MaxOutputTokens caps the response; 0 means the model's maximum.
	MaxOutputTokens int           `json:"maxOutputTokens,omitempty"`
	Thinking        ThinkingLevel `json:"thinking,omitempty"`
	// Metadata is passed through to the provider untouched (session ID, run ID, …).
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

// Clone returns a deep copy of r. Hooks receive clones so they can modify requests freely.
func (r *Request) Clone() (*Request, error) {
	data, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("clone request: %w", err)
	}
	var c Request
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("clone request: %w", err)
	}
	return &c, nil
}

// ErrorCode classifies provider failures.
type ErrorCode string

// Provider error codes.
const (
	ErrRateLimit       ErrorCode = "rate_limit"
	ErrOverloaded      ErrorCode = "overloaded"
	ErrAuth            ErrorCode = "auth"
	ErrContextOverflow ErrorCode = "context_overflow"
	ErrInvalidRequest  ErrorCode = "invalid_request"
	ErrNetwork         ErrorCode = "network"
	ErrUnknown         ErrorCode = "unknown"
)

// ProviderError describes a provider failure. It implements error.
type ProviderError struct {
	Message string    `json:"message"`
	Code    ErrorCode `json:"code"`
	// Retryable reports whether retrying the same request might succeed.
	Retryable bool `json:"retryable"`
	// Status is the HTTP status, when there was one.
	Status int `json:"status,omitempty"`
}

func (e *ProviderError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s (%s, HTTP %d)", e.Message, e.Code, e.Status)
	}
	return fmt.Sprintf("%s (%s)", e.Message, e.Code)
}

// ProviderEvent is one event of a provider stream. The variants are StreamStart,
// StreamTextDelta, StreamThinkingDelta, StreamToolCallStart, StreamToolCallArgsDelta,
// StreamBlockEnd, StreamUsage, StreamRetry, StreamDone, and StreamError (all as pointers).
//
// Index fields are content-block indices within the assistant message being built. A
// block's deltas all carry the same index; blocks may interleave; each block is closed
// with StreamBlockEnd.
type ProviderEvent interface {
	// StreamEventType returns the event's JSON discriminator.
	StreamEventType() string
	isProviderEvent()
}

// StreamStart opens the response.
type StreamStart struct {
	// Model is the concrete model that answered, if it differs from the requested one.
	Model string `json:"model,omitempty"`
}

// StreamTextDelta appends text to the text block at Index.
type StreamTextDelta struct {
	Index int    `json:"index"`
	Delta string `json:"delta"`
}

// StreamThinkingDelta appends reasoning to the thinking block at Index.
type StreamThinkingDelta struct {
	Index int    `json:"index"`
	Delta string `json:"delta"`
}

// StreamToolCallStart opens a tool-call block at Index.
type StreamToolCallStart struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
	Name  string `json:"name"`
}

// StreamToolCallArgsDelta appends a fragment of the JSON arguments to the tool call at Index.
type StreamToolCallArgsDelta struct {
	Index int    `json:"index"`
	Delta string `json:"delta"`
}

// StreamBlockEnd closes the block at Index.
type StreamBlockEnd struct {
	Index int `json:"index"`
	// Signature is opaque replay data for thinking blocks.
	Signature string `json:"signature,omitempty"`
	// Redacted marks a thinking block whose text was withheld.
	Redacted bool `json:"redacted,omitempty"`
}

// UsagePatch is a partial usage report. Non-nil fields replace earlier values. Its JSON
// uses the same names as Usage.
type UsagePatch struct {
	InputTokens        *int64 `json:"input,omitempty"`
	OutputTokens       *int64 `json:"output,omitempty"`
	CacheReadTokens    *int64 `json:"cacheRead,omitempty"`
	CacheWriteTokens   *int64 `json:"cacheWrite,omitempty"`
	CacheWrite1hTokens *int64 `json:"cacheWrite1h,omitempty"`
	ReasoningTokens    *int64 `json:"reasoning,omitempty"`
	// TotalTokens is the provider's own total. When nil, Apply sets the total to
	// input + output + cache read + cache write.
	TotalTokens *int64 `json:"totalTokens,omitempty"`
	Cost        *Cost  `json:"cost,omitempty"`
}

// Apply returns u with every non-nil field of p applied. TotalTokens is recomputed as
// input + output + cache read + cache write whenever a token count changed and the patch
// has no total of its own.
func (p UsagePatch) Apply(u Usage) Usage {
	changed := false
	set := func(dst *int64, src *int64) {
		if src != nil {
			*dst = *src
			changed = true
		}
	}
	set(&u.InputTokens, p.InputTokens)
	set(&u.OutputTokens, p.OutputTokens)
	set(&u.CacheReadTokens, p.CacheReadTokens)
	set(&u.CacheWriteTokens, p.CacheWriteTokens)
	set(&u.CacheWrite1hTokens, p.CacheWrite1hTokens)
	if p.ReasoningTokens != nil {
		r := *p.ReasoningTokens
		u.ReasoningTokens = &r
	}
	switch {
	case p.TotalTokens != nil:
		u.TotalTokens = *p.TotalTokens
	case changed:
		u.TotalTokens = u.SumTokens()
	}
	if p.Cost != nil {
		c := *p.Cost
		u.Cost = &c
	}
	return u
}

// StreamUsage reports token usage. It may arrive more than once; later values win per field.
type StreamUsage struct {
	Usage UsagePatch `json:"usage"`
}

// StreamRetry reports that the provider is retrying after a transient failure. Retries are
// the provider's job; core only surfaces them as events.
type StreamRetry struct {
	Attempt int           `json:"attempt"`
	DelayMs int64         `json:"delayMs"`
	Error   ProviderError `json:"error"`
}

// StreamDone ends a successful response. StopReason is StopEndTurn, StopToolUse, or
// StopMaxTokens.
type StreamDone struct {
	StopReason StopReason `json:"stopReason"`
}

// StreamError ends a failed response.
type StreamError struct {
	Error ProviderError `json:"error"`
}

// Stream event discriminators.
const (
	StreamTypeStart         = "start"
	StreamTypeTextDelta     = "text_delta"
	StreamTypeThinkingDelta = "thinking_delta"
	StreamTypeToolCallStart = "tool_call_start"
	StreamTypeToolCallArgs  = "tool_call_args_delta"
	StreamTypeBlockEnd      = "block_end"
	StreamTypeUsage         = "usage"
	StreamTypeRetry         = "retry"
	StreamTypeDone          = "done"
	StreamTypeError         = "error"
)

// StreamEventType implements ProviderEvent.
func (*StreamStart) StreamEventType() string { return StreamTypeStart }

// StreamEventType implements ProviderEvent.
func (*StreamTextDelta) StreamEventType() string { return StreamTypeTextDelta }

// StreamEventType implements ProviderEvent.
func (*StreamThinkingDelta) StreamEventType() string { return StreamTypeThinkingDelta }

// StreamEventType implements ProviderEvent.
func (*StreamToolCallStart) StreamEventType() string { return StreamTypeToolCallStart }

// StreamEventType implements ProviderEvent.
func (*StreamToolCallArgsDelta) StreamEventType() string { return StreamTypeToolCallArgs }

// StreamEventType implements ProviderEvent.
func (*StreamBlockEnd) StreamEventType() string { return StreamTypeBlockEnd }

// StreamEventType implements ProviderEvent.
func (*StreamUsage) StreamEventType() string { return StreamTypeUsage }

// StreamEventType implements ProviderEvent.
func (*StreamRetry) StreamEventType() string { return StreamTypeRetry }

// StreamEventType implements ProviderEvent.
func (*StreamDone) StreamEventType() string { return StreamTypeDone }

// StreamEventType implements ProviderEvent.
func (*StreamError) StreamEventType() string { return StreamTypeError }

func (*StreamStart) isProviderEvent()             {}
func (*StreamTextDelta) isProviderEvent()         {}
func (*StreamThinkingDelta) isProviderEvent()     {}
func (*StreamToolCallStart) isProviderEvent()     {}
func (*StreamToolCallArgsDelta) isProviderEvent() {}
func (*StreamBlockEnd) isProviderEvent()          {}
func (*StreamUsage) isProviderEvent()             {}
func (*StreamRetry) isProviderEvent()             {}
func (*StreamDone) isProviderEvent()              {}
func (*StreamError) isProviderEvent()             {}

// MarshalProviderEvent encodes e as a JSON object with a "type" discriminator.
func MarshalProviderEvent(e ProviderEvent) ([]byte, error) {
	return marshalTagged("type", e.StreamEventType(), e)
}

// UnmarshalProviderEvent decodes an event written by MarshalProviderEvent.
func UnmarshalProviderEvent(data []byte) (ProviderEvent, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("provider event: %w", err)
	}
	var e ProviderEvent
	switch kind {
	case StreamTypeStart:
		e = &StreamStart{}
	case StreamTypeTextDelta:
		e = &StreamTextDelta{}
	case StreamTypeThinkingDelta:
		e = &StreamThinkingDelta{}
	case StreamTypeToolCallStart:
		e = &StreamToolCallStart{}
	case StreamTypeToolCallArgs:
		e = &StreamToolCallArgsDelta{}
	case StreamTypeBlockEnd:
		e = &StreamBlockEnd{}
	case StreamTypeUsage:
		e = &StreamUsage{}
	case StreamTypeRetry:
		e = &StreamRetry{}
	case StreamTypeDone:
		e = &StreamDone{}
	case StreamTypeError:
		e = &StreamError{}
	default:
		return nil, fmt.Errorf("provider event: unknown type %q", kind)
	}
	if err := json.Unmarshal(data, e); err != nil {
		return nil, fmt.Errorf("provider event %q: %w", kind, err)
	}
	return e, nil
}

// RetryController is implemented by providers that retry failed requests themselves (retries are
// the provider's job; the engine only reports them, see StreamRetry). The engine passes the RPC
// set_auto_retry and abort_retry commands on to a provider that implements it.
type RetryController interface {
	// SetAutoRetry turns the provider's own retrying on or off.
	SetAutoRetry(enabled bool)
	// AbortRetry cancels a retry that is waiting for its delay; the request then fails with
	// the error that caused the retry.
	AbortRetry()
}

// Provider streams model responses. The model-selector workstream implements it; the
// engine depends only on this interface.
type Provider interface {
	// Info describes the model.
	Info() ModelInfo
	// Stream starts one assistant response for req and returns its events.
	//
	// Contract:
	//   - Send exactly one terminal event, *StreamDone or *StreamError, then close the
	//     channel. Retries happen before the terminal event and are reported as *StreamRetry.
	//   - Do not panic and do not return a nil channel for request or model failures;
	//     report them as *StreamError.
	//   - When ctx is cancelled, stop sending promptly and close the channel. The engine
	//     stops reading as soon as ctx is done and drains the rest in the background, so a
	//     blocked send is released, but the goroutine must still exit.
	//   - req is owned by the caller and must not be modified.
	Stream(ctx context.Context, req *Request) <-chan ProviderEvent
}

// ProviderFactory opens a Provider for a model ID.
type ProviderFactory func(model string) (Provider, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]ProviderFactory{}
)

// RegisterProvider makes a provider available by name, like database/sql drivers.
// Provider packages call it from init; binaries blank-import them. It panics if name is
// empty, factory is nil, or name is already registered.
func RegisterProvider(name string, factory ProviderFactory) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if name == "" {
		panic("contract: RegisterProvider with empty name")
	}
	if factory == nil {
		panic("contract: RegisterProvider factory is nil for " + name)
	}
	if _, dup := registry[name]; dup {
		panic("contract: RegisterProvider called twice for " + name)
	}
	registry[name] = factory
}

// OpenProvider opens model on the provider registered as name.
func OpenProvider(name, model string) (Provider, error) {
	registryMu.RLock()
	factory, ok := registry[name]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown provider %q (registered: %v)", name, Providers())
	}
	return factory(model)
}

// Providers returns the sorted names of registered providers.
func Providers() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// unregisterProvider removes a provider; tests only.
func unregisterProvider(name string) {
	registryMu.Lock()
	defer registryMu.Unlock()
	delete(registry, name)
}
