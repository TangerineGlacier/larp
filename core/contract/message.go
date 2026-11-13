package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CacheHint is an optional prompt-caching hint attached to a message, content block, system
// part, or tool spec.
//
// Core never interprets a CacheHint: it carries it from wherever it was set (usually a
// TransformContext hook owned by the caching workstream) to the Provider untouched. Its
// meaning is defined between the caching and provider workstreams.
type CacheHint struct {
	// Breakpoint asks the provider to end a cacheable prefix after this item.
	Breakpoint bool `json:"breakpoint,omitempty"`
	// TTL is a provider-defined retention hint such as "5m" or "1h".
	TTL string `json:"ttl,omitempty"`
	// Meta carries free-form, provider-specific data. It must be valid JSON when set.
	Meta json.RawMessage `json:"meta,omitempty"`
}

// BlockType discriminates content blocks in JSON (the "type" field).
type BlockType string

// Content block types.
const (
	BlockText     BlockType = "text"
	BlockImage    BlockType = "image"
	BlockThinking BlockType = "thinking"
	BlockToolCall BlockType = "toolCall"
)

// Block is a content block: *TextBlock, *ImageBlock, *ThinkingBlock, or *ToolCallBlock.
//
// The set is closed: only this package can add variants. Decode a single block with
// UnmarshalBlock, or use Blocks, which decodes itself.
type Block interface {
	// BlockType returns the block's discriminator.
	BlockType() BlockType
	isBlock()
}

// TextBlock is plain text.
type TextBlock struct {
	Text string `json:"text"`
	// TextSignature is opaque provider data attached to the text (for example OpenAI
	// Responses message metadata). Providers that do not use it ignore it.
	TextSignature string     `json:"textSignature,omitempty"`
	Cache         *CacheHint `json:"cacheHint,omitempty"`
}

// ImageBlock is an inline image.
type ImageBlock struct {
	// MimeType is the media type, e.g. "image/png".
	MimeType string `json:"mimeType"`
	// Data is the base64-encoded (standard encoding) image bytes.
	Data  string     `json:"data"`
	Cache *CacheHint `json:"cacheHint,omitempty"`
}

// ThinkingBlock is model reasoning output.
type ThinkingBlock struct {
	Thinking string `json:"thinking"`
	// Signature is opaque provider data needed to replay the block in later requests
	// (JSON "thinkingSignature", as in pi).
	Signature string `json:"thinkingSignature,omitempty"`
	// Redacted reports that the provider withheld the reasoning text; Signature then
	// carries the encrypted payload.
	Redacted bool       `json:"redacted,omitempty"`
	Cache    *CacheHint `json:"cacheHint,omitempty"`
}

// ToolCallBlock is a request from the model to call a tool.
type ToolCallBlock struct {
	// ID identifies the call; the matching ToolResultMessage carries it as ToolCallID.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Args is the JSON object of arguments (JSON "arguments", as in pi). It is "{}" when
	// ArgsError is set.
	Args json.RawMessage `json:"arguments"`
	// ArgsError is set when the model's argument JSON was not a valid object (JSON
	// "argumentsError"). The call then fails validation with this text instead of executing.
	ArgsError string `json:"argumentsError,omitempty"`
	// ThoughtSignature is opaque, Google-specific data for reusing thought context.
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
	// Namespace names the OpenAI Responses namespace of a dynamically loaded tool.
	Namespace string     `json:"namespace,omitempty"`
	Cache     *CacheHint `json:"cacheHint,omitempty"`
}

// BlockType implements Block.
func (*TextBlock) BlockType() BlockType { return BlockText }

// BlockType implements Block.
func (*ImageBlock) BlockType() BlockType { return BlockImage }

// BlockType implements Block.
func (*ThinkingBlock) BlockType() BlockType { return BlockThinking }

// BlockType implements Block.
func (*ToolCallBlock) BlockType() BlockType { return BlockToolCall }

func (*TextBlock) isBlock()     {}
func (*ImageBlock) isBlock()    {}
func (*ThinkingBlock) isBlock() {}
func (*ToolCallBlock) isBlock() {}

// MarshalJSON adds the "type" discriminator.
func (b TextBlock) MarshalJSON() ([]byte, error) {
	type plain TextBlock
	return json.Marshal(struct {
		Type BlockType `json:"type"`
		plain
	}{BlockText, plain(b)})
}

// MarshalJSON adds the "type" discriminator.
func (b ImageBlock) MarshalJSON() ([]byte, error) {
	type plain ImageBlock
	return json.Marshal(struct {
		Type BlockType `json:"type"`
		plain
	}{BlockImage, plain(b)})
}

// MarshalJSON adds the "type" discriminator.
func (b ThinkingBlock) MarshalJSON() ([]byte, error) {
	type plain ThinkingBlock
	return json.Marshal(struct {
		Type BlockType `json:"type"`
		plain
	}{BlockThinking, plain(b)})
}

// MarshalJSON adds the "type" discriminator and writes empty Args as {}.
func (b ToolCallBlock) MarshalJSON() ([]byte, error) {
	type plain ToolCallBlock
	if len(b.Args) == 0 {
		b.Args = json.RawMessage("{}")
	}
	return json.Marshal(struct {
		Type BlockType `json:"type"`
		plain
	}{BlockToolCall, plain(b)})
}

// UnmarshalJSON decodes the block and checks that Args is a JSON object.
func (b *ToolCallBlock) UnmarshalJSON(data []byte) error {
	type plain ToolCallBlock
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if len(p.Args) == 0 || string(p.Args) == "null" {
		p.Args = json.RawMessage("{}")
	} else if !isJSONObject(p.Args) {
		return fmt.Errorf("toolCall %q: arguments must be a JSON object", p.ID)
	}
	*b = ToolCallBlock(p)
	return nil
}

// UnmarshalBlock decodes one content block using its "type" field.
func UnmarshalBlock(data []byte) (Block, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("content block: %w", err)
	}
	var b Block
	switch BlockType(kind) {
	case BlockText:
		b = &TextBlock{}
	case BlockImage:
		b = &ImageBlock{}
	case BlockThinking:
		b = &ThinkingBlock{}
	case BlockToolCall:
		b = &ToolCallBlock{}
	default:
		return nil, fmt.Errorf("content block: unknown type %q", kind)
	}
	if err := json.Unmarshal(data, b); err != nil {
		return nil, fmt.Errorf("content block %q: %w", kind, err)
	}
	return b, nil
}

// Blocks is a list of content blocks that decodes itself from JSON. A nil Blocks encodes
// as an empty array.
type Blocks []Block

// MarshalJSON encodes nil as [].
func (bs Blocks) MarshalJSON() ([]byte, error) {
	if bs == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Block(bs))
}

// wireBlock has the fields of every block kind. Decoding a whole array into it at once
// avoids copying and re-parsing each element (large session files depend on this).
type wireBlock struct {
	Type      *string         `json:"type"`
	Text      string          `json:"text"`
	MimeType  string          `json:"mimeType"`
	Data      string          `json:"data"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"thinkingSignature"`
	Redacted  bool            `json:"redacted"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"arguments"`
	ArgsError string          `json:"argumentsError"`
	// TextSignature, ThoughtSignature and Namespace complete pi's fields.
	TextSignature    string     `json:"textSignature"`
	ThoughtSignature string     `json:"thoughtSignature"`
	Namespace        string     `json:"namespace"`
	Cache            *CacheHint `json:"cacheHint"`
}

// UnmarshalJSON decodes the blocks, checking each "type" like UnmarshalBlock. A JSON string
// decodes as a single text block, because pi allows a plain string as a user message's
// content.
func (bs *Blocks) UnmarshalJSON(data []byte) error {
	if t := bytes.TrimLeft(data, " \t\r\n"); len(t) > 0 && t[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		if text == "" {
			*bs = Blocks{}
			return nil
		}
		*bs = Blocks{&TextBlock{Text: text}}
		return nil
	}
	var wire []*wireBlock
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	out := make(Blocks, 0, len(wire))
	for i, w := range wire {
		b, err := w.block()
		if err != nil {
			return fmt.Errorf("[%d]: content block: %w", i, err)
		}
		out = append(out, b)
	}
	*bs = out
	return nil
}

func (w *wireBlock) block() (Block, error) {
	if w == nil {
		return nil, errors.New("not a JSON object")
	}
	if w.Type == nil {
		return nil, errors.New(`missing "type" field`)
	}
	switch BlockType(*w.Type) {
	case BlockText:
		return &TextBlock{Text: w.Text, TextSignature: w.TextSignature, Cache: w.Cache}, nil
	case BlockImage:
		return &ImageBlock{MimeType: w.MimeType, Data: w.Data, Cache: w.Cache}, nil
	case BlockThinking:
		return &ThinkingBlock{Thinking: w.Thinking, Signature: w.Signature, Redacted: w.Redacted, Cache: w.Cache}, nil
	case BlockToolCall:
		c := &ToolCallBlock{ID: w.ID, Name: w.Name, Args: w.Args, ArgsError: w.ArgsError, ThoughtSignature: w.ThoughtSignature, Namespace: w.Namespace, Cache: w.Cache}
		if len(c.Args) == 0 || string(c.Args) == "null" {
			c.Args = json.RawMessage("{}")
		} else if !isJSONObject(c.Args) {
			return nil, fmt.Errorf("toolCall %q: arguments must be a JSON object", c.ID)
		}
		return c, nil
	}
	return nil, fmt.Errorf("unknown type %q", *w.Type)
}

// Text concatenates the text of every TextBlock.
func (bs Blocks) Text() string {
	var sb strings.Builder
	for _, b := range bs {
		if t, ok := b.(*TextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	return sb.String()
}

// Role discriminates messages in JSON (the "role" field).
type Role string

// Message roles.
const (
	RoleUser       Role = "user"
	RoleAssistant  Role = "assistant"
	RoleToolResult Role = "toolResult"
	// RoleSystem is pi's system message (see SystemMessage).
	RoleSystem Role = "system"
)

// Origin records why a user message entered the conversation.
type Origin string

// User-message origins.
const (
	OriginPrompt    Origin = "prompt"
	OriginSteer     Origin = "steer"
	OriginFollowUp  Origin = "follow_up"
	OriginExtension Origin = "extension"
)

// StopReason says why an assistant message ended.
type StopReason string

// Stop reasons.
//
// The values are pi's. The Go names keep their earlier meaning: StopEndTurn is pi's "stop",
// StopToolUse is "toolUse" and StopMaxTokens is "length".
const (
	// StopEndTurn means the model finished its turn ("stop").
	StopEndTurn StopReason = "stop"
	// StopToolUse means the model stopped to have tools called ("toolUse").
	StopToolUse StopReason = "toolUse"
	// StopMaxTokens means the output token limit cut the message off ("length").
	StopMaxTokens StopReason = "length"
	// StopAborted means the run was cancelled while the message streamed.
	StopAborted StopReason = "aborted"
	// StopError means the provider failed; see AssistantMessage.ErrorMessage.
	StopError StopReason = "error"
	// StopPending marks a message that is still streaming. Pi writes it; this engine only
	// decodes it.
	StopPending StopReason = "pending"
	// StopDeferred marks a response whose result is fetched later. Pi writes it; this
	// engine only decodes it.
	StopDeferred StopReason = "deferred"
)

// Cost is a monetary cost in US dollars, broken down by token kind.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	// Total is the best available total: the provider's billed cost when it reports one,
	// otherwise the catalog estimate.
	Total float64 `json:"total"`
	// TotalFromProvider is true when Total is the cost the provider reported.
	TotalFromProvider bool `json:"totalFromProvider,omitempty"`
}

// Usage is token usage for one provider call, or a cumulative total. Its JSON is pi's
// (input, output, cacheRead, cacheWrite, cacheWrite1h, reasoning, totalTokens, cost); the
// Go names keep their earlier spelling.
type Usage struct {
	InputTokens      int64 `json:"input"`
	OutputTokens     int64 `json:"output"`
	CacheReadTokens  int64 `json:"cacheRead"`
	CacheWriteTokens int64 `json:"cacheWrite"`
	// CacheWrite1hTokens is the subset of CacheWriteTokens written with one-hour retention.
	// Only Anthropic reports this split.
	CacheWrite1hTokens int64 `json:"cacheWrite1h,omitempty"`
	// ReasoningTokens is the reasoning subset of OutputTokens, when the provider reports it.
	ReasoningTokens *int64 `json:"reasoning,omitempty"`
	// TotalTokens is input + output + cache read + cache write, unless the provider reports
	// its own total.
	TotalTokens int64 `json:"totalTokens"`
	// Cost is computed by core from ModelInfo.Pricing when the provider does not report it.
	// A nil Cost encodes as zeros, because pi requires the field.
	Cost *Cost `json:"cost,omitempty"`
}

// MarshalJSON always writes cost, as pi requires it.
func (u Usage) MarshalJSON() ([]byte, error) {
	type plain Usage
	if u.Cost == nil {
		u.Cost = &Cost{}
	}
	return json.Marshal(plain(u))
}

// isZero reports whether u carries no information at all.
func (u *Usage) isZero() bool {
	return u == nil || (*u == Usage{})
}

// UnmarshalJSON decodes pi's usage. A cost of all zeros decodes as nil ("not known"), which
// is how MarshalJSON writes a nil Cost, so a round trip is the identity.
func (u *Usage) UnmarshalJSON(data []byte) error {
	type plain Usage
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if p.Cost != nil && *p.Cost == (Cost{}) {
		p.Cost = nil
	}
	*u = Usage(p)
	return nil
}

// Add returns u plus o. Reasoning tokens and cost are summed when either side has them.
func (u Usage) Add(o Usage) Usage {
	sum := Usage{
		InputTokens:        u.InputTokens + o.InputTokens,
		OutputTokens:       u.OutputTokens + o.OutputTokens,
		CacheReadTokens:    u.CacheReadTokens + o.CacheReadTokens,
		CacheWriteTokens:   u.CacheWriteTokens + o.CacheWriteTokens,
		CacheWrite1hTokens: u.CacheWrite1hTokens + o.CacheWrite1hTokens,
		TotalTokens:        u.TotalTokens + o.TotalTokens,
	}
	if u.ReasoningTokens != nil || o.ReasoningTokens != nil {
		var r int64
		if u.ReasoningTokens != nil {
			r += *u.ReasoningTokens
		}
		if o.ReasoningTokens != nil {
			r += *o.ReasoningTokens
		}
		sum.ReasoningTokens = &r
	}
	if u.Cost != nil || o.Cost != nil {
		var c Cost
		for _, x := range []*Cost{u.Cost, o.Cost} {
			if x != nil {
				c.Input += x.Input
				c.Output += x.Output
				c.CacheRead += x.CacheRead
				c.CacheWrite += x.CacheWrite
				c.Total += x.Total
				c.TotalFromProvider = c.TotalFromProvider || x.TotalFromProvider
			}
		}
		sum.Cost = &c
	}
	return sum
}

// SumTokens returns input + output + cache read + cache write tokens, which is what
// TotalTokens holds unless the provider reports a different total.
func (u Usage) SumTokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Message is a conversation message: *UserMessage, *AssistantMessage, *ToolResultMessage,
// *SystemMessage, or one of pi's coding-agent roles (*CompactionSummaryMessage,
// *BranchSummaryMessage, *BashExecutionMessage, *CustomMessage). A provider only ever sees the
// first four: the engine converts the others with LLMMessages.
//
// The set is closed: only this package can add variants. Decode a single message with
// UnmarshalMessage, or use Messages, which decodes itself.
type Message interface {
	// Role returns the message's discriminator.
	Role() Role
	// MessageID returns the message's unique ID.
	MessageID() string
	isMessage()
}

// UserMessage is input from the user (or injected on the user's behalf).
type UserMessage struct {
	// ID is a larp extra (pi messages carry none); it is empty for messages read from pi.
	ID string `json:"id,omitempty"`
	// Timestamp is Unix time in milliseconds.
	Timestamp int64 `json:"timestamp"`
	// Content holds *TextBlock and *ImageBlock values only.
	Content Blocks     `json:"content"`
	Origin  Origin     `json:"origin,omitempty"`
	Cache   *CacheHint `json:"cacheHint,omitempty"`
	// Pinned messages are never summarized or dropped by compaction (a larp extra).
	Pinned bool `json:"pinned,omitempty"`
}

// AssistantMessage is one model response. Its JSON is pi's.
type AssistantMessage struct {
	// ID is a larp extra (pi messages carry none); it is empty for messages read from pi.
	ID string `json:"id,omitempty"`
	// Timestamp is Unix time in milliseconds, when the request started.
	Timestamp int64 `json:"timestamp"`
	// Content holds *TextBlock, *ThinkingBlock, and *ToolCallBlock values only.
	Content Blocks `json:"content"`
	// API names the wire API that produced the message (pi's "api", for example
	// "anthropic-messages"). Providers use it to decide whether thinking blocks can be
	// replayed to another model.
	API      string `json:"api"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// ResponseModel is the concrete model the provider reported, when it reports one.
	ResponseModel string `json:"responseModel,omitempty"`
	// ResponseID is the provider's identifier for the response, when it has one.
	ResponseID string `json:"responseId,omitempty"`
	// ThinkingLevel is the level the engine requested for this response.
	ThinkingLevel ThinkingLevel `json:"thinkingLevel,omitempty"`
	// ProviderThinkingLevel is the exact provider-native effort level used.
	ProviderThinkingLevel string `json:"providerThinkingLevel,omitempty"`
	// Usage encodes as zeros when nil, because pi requires the field.
	Usage      *Usage     `json:"usage,omitempty"`
	StopReason StopReason `json:"stopReason"`
	// ErrorMessage explains StopError (and optionally StopAborted).
	ErrorMessage string `json:"errorMessage,omitempty"`
	// DurationMs is the time from Timestamp until the response ended, from a monotonic clock.
	DurationMs int64      `json:"durationMs,omitempty"`
	Cache      *CacheHint `json:"cacheHint,omitempty"`
	// Pinned messages are never summarized or dropped by compaction (a larp extra).
	Pinned bool `json:"pinned,omitempty"`
}

// ToolResultMessage is the result of one tool call, in reply to a ToolCallBlock.
type ToolResultMessage struct {
	// ID is a larp extra (pi messages carry none); it is empty for messages read from pi.
	ID string `json:"id,omitempty"`
	// Timestamp is Unix time in milliseconds.
	Timestamp  int64  `json:"timestamp"`
	ToolCallID string `json:"toolCallId"`
	ToolName   string `json:"toolName"`
	// Content is what the model sees: *TextBlock and *ImageBlock values only.
	Content Blocks `json:"content"`
	IsError bool   `json:"isError"`
	// Details is structured data for UIs (diffs, exit codes, …). It is never sent to the
	// model and must be valid JSON when set.
	Details json.RawMessage `json:"details,omitempty"`
	// DurationMs is how long the tool ran, from a monotonic clock.
	DurationMs int64      `json:"durationMs,omitempty"`
	Cache      *CacheHint `json:"cacheHint,omitempty"`
	// Pinned messages are never summarized or dropped by compaction (a larp extra).
	Pinned bool `json:"pinned,omitempty"`
}

// Role implements Message.
func (*UserMessage) Role() Role { return RoleUser }

// Role implements Message.
func (*AssistantMessage) Role() Role { return RoleAssistant }

// Role implements Message.
func (*ToolResultMessage) Role() Role { return RoleToolResult }

// MessageID implements Message.
func (m *UserMessage) MessageID() string { return m.ID }

// MessageID implements Message.
func (m *AssistantMessage) MessageID() string { return m.ID }

// MessageID implements Message.
func (m *ToolResultMessage) MessageID() string { return m.ID }

func (*UserMessage) isMessage()       {}
func (*AssistantMessage) isMessage()  {}
func (*ToolResultMessage) isMessage() {}

// ToolCalls returns the message's tool-call blocks in order.
func (m *AssistantMessage) ToolCalls() []*ToolCallBlock {
	var calls []*ToolCallBlock
	for _, b := range m.Content {
		if c, ok := b.(*ToolCallBlock); ok {
			calls = append(calls, c)
		}
	}
	return calls
}

// MarshalJSON adds the "role" discriminator.
func (m UserMessage) MarshalJSON() ([]byte, error) {
	type plain UserMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleUser, plain(m)})
}

// MarshalJSON adds the "role" discriminator and always writes usage, as pi requires it.
func (m AssistantMessage) MarshalJSON() ([]byte, error) {
	type plain AssistantMessage
	if m.Usage == nil {
		m.Usage = &Usage{}
	}
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleAssistant, plain(m)})
}

// MarshalJSON adds the "role" discriminator.
func (m ToolResultMessage) MarshalJSON() ([]byte, error) {
	type plain ToolResultMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleToolResult, plain(m)})
}

// UnmarshalJSON decodes the message and checks its content block kinds.
func (m *UserMessage) UnmarshalJSON(data []byte) error {
	type plain UserMessage
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if err := allowBlocks(p.Content, RoleUser, BlockText, BlockImage); err != nil {
		return err
	}
	*m = UserMessage(p)
	return nil
}

// UnmarshalJSON decodes the message and checks its content block kinds.
func (m *AssistantMessage) UnmarshalJSON(data []byte) error {
	type plain AssistantMessage
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if err := allowBlocks(p.Content, RoleAssistant, BlockText, BlockThinking, BlockToolCall); err != nil {
		return err
	}
	if p.Usage.isZero() { // MarshalJSON writes a nil Usage as zeros
		p.Usage = nil
	}
	*m = AssistantMessage(p)
	return nil
}

// UnmarshalJSON decodes the message and checks its content block kinds.
func (m *ToolResultMessage) UnmarshalJSON(data []byte) error {
	type plain ToolResultMessage
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if err := allowBlocks(p.Content, RoleToolResult, BlockText, BlockImage); err != nil {
		return err
	}
	*m = ToolResultMessage(p)
	return nil
}

// UnmarshalMessage decodes one message using its "role" field.
func UnmarshalMessage(data []byte) (Message, error) {
	var w wireMessage
	if err := json.Unmarshal(data, &w); err == nil {
		if m, err := w.message(); err == nil {
			return m, nil
		}
	}
	return unmarshalMessageSlow(data) // the precise error for malformed input
}

// unmarshalMessageSlow decodes through the typed UnmarshalJSON methods. It is slower but
// produces the most specific error messages.
func unmarshalMessageSlow(data []byte) (Message, error) {
	role, err := peekString(data, "role")
	if err != nil {
		return nil, fmt.Errorf("message: %w", err)
	}
	var m Message
	switch Role(role) {
	case RoleUser:
		m = &UserMessage{}
	case RoleAssistant:
		m = &AssistantMessage{}
	case RoleToolResult:
		m = &ToolResultMessage{}
	case RoleSystem:
		m = &SystemMessage{}
	case RoleCompactionSummary:
		m = &CompactionSummaryMessage{}
	case RoleBranchSummary:
		m = &BranchSummaryMessage{}
	case RoleBashExecution:
		m = &BashExecutionMessage{}
	case RoleCustom:
		m = &CustomMessage{}
	default:
		return nil, fmt.Errorf("message: unknown role %q", role)
	}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("%s message: %w", role, err)
	}
	return m, nil
}

// wireMessage has the fields of every message kind, so a message is parsed once.
type wireMessage struct {
	Role         *string    `json:"role"`
	ID           string     `json:"id"`
	Timestamp    int64      `json:"timestamp"`
	Content      Blocks     `json:"content"`
	Origin       Origin     `json:"origin"`
	API          string     `json:"api"`
	Provider     string     `json:"provider"`
	Model        string     `json:"model"`
	StopReason   StopReason `json:"stopReason"`
	ErrorMessage string     `json:"errorMessage"`
	Usage        *Usage     `json:"usage"`
	// Pi's optional assistant fields.
	ResponseModel         string          `json:"responseModel"`
	ResponseID            string          `json:"responseId"`
	ThinkingLevel         ThinkingLevel   `json:"thinkingLevel"`
	ProviderThinkingLevel string          `json:"providerThinkingLevel"`
	DurationMs            int64           `json:"durationMs"`
	ToolCallID            string          `json:"toolCallId"`
	ToolName              string          `json:"toolName"`
	IsError               bool            `json:"isError"`
	Details               json.RawMessage `json:"details"`
	Cache                 *CacheHint      `json:"cacheHint"`
	Pinned                bool            `json:"pinned"`
}

func (w *wireMessage) message() (Message, error) {
	if w == nil || w.Role == nil {
		return nil, errors.New("no role")
	}
	switch Role(*w.Role) {
	case RoleSystem, RoleCompactionSummary, RoleBranchSummary, RoleBashExecution, RoleCustom:
		return nil, errors.New("this role decodes through its own UnmarshalJSON")
	case RoleUser:
		if err := allowBlocks(w.Content, RoleUser, BlockText, BlockImage); err != nil {
			return nil, err
		}
		return &UserMessage{ID: w.ID, Timestamp: w.Timestamp, Content: w.Content, Origin: w.Origin, Cache: w.Cache, Pinned: w.Pinned}, nil
	case RoleAssistant:
		if err := allowBlocks(w.Content, RoleAssistant, BlockText, BlockThinking, BlockToolCall); err != nil {
			return nil, err
		}
		if w.Usage.isZero() {
			w.Usage = nil
		}
		return &AssistantMessage{
			ID: w.ID, Timestamp: w.Timestamp, Content: w.Content, API: w.API, Provider: w.Provider, Model: w.Model,
			ResponseModel: w.ResponseModel, ResponseID: w.ResponseID, ThinkingLevel: w.ThinkingLevel,
			ProviderThinkingLevel: w.ProviderThinkingLevel, DurationMs: w.DurationMs,
			StopReason: w.StopReason, ErrorMessage: w.ErrorMessage, Usage: w.Usage, Cache: w.Cache, Pinned: w.Pinned,
		}, nil
	case RoleToolResult:
		if err := allowBlocks(w.Content, RoleToolResult, BlockText, BlockImage); err != nil {
			return nil, err
		}
		return &ToolResultMessage{
			ID: w.ID, Timestamp: w.Timestamp, ToolCallID: w.ToolCallID, ToolName: w.ToolName,
			Content: w.Content, IsError: w.IsError, Details: w.Details, DurationMs: w.DurationMs, Cache: w.Cache, Pinned: w.Pinned,
		}, nil
	}
	return nil, errors.New("unknown role")
}

// Messages is a list of messages that decodes itself from JSON. A nil Messages encodes as
// an empty array.
type Messages []Message

// MarshalJSON encodes nil as [].
func (ms Messages) MarshalJSON() ([]byte, error) {
	if ms == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Message(ms))
}

// UnmarshalJSON decodes each element with UnmarshalMessage.
func (ms *Messages) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	out := make(Messages, 0, len(raws))
	for i, raw := range raws {
		m, err := UnmarshalMessage(raw)
		if err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
		out = append(out, m)
	}
	*ms = out
	return nil
}

func allowBlocks(bs Blocks, role Role, allowed ...BlockType) error {
	for i, b := range bs {
		ok := false
		for _, a := range allowed {
			if b.BlockType() == a {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("%s message: content[%d]: %q blocks are not allowed", role, i, b.BlockType())
		}
	}
	return nil
}

// IsPinned reports whether compaction must keep m: a user, assistant or tool-result message
// marked pinned.
func IsPinned(m Message) bool {
	switch m := m.(type) {
	case *UserMessage:
		return m.Pinned
	case *AssistantMessage:
		return m.Pinned
	case *ToolResultMessage:
		return m.Pinned
	}
	return false
}
