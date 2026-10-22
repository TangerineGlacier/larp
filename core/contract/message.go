package contract

import (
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
	BlockToolCall BlockType = "tool_call"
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
	Text  string     `json:"text"`
	Cache *CacheHint `json:"cacheHint,omitempty"`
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
	// Signature is opaque provider data needed to replay the block in later requests.
	Signature string `json:"signature,omitempty"`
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
	// Args is the JSON object of arguments. It is "{}" when ArgsError is set.
	Args json.RawMessage `json:"args"`
	// ArgsError is set when the model's argument JSON was not a valid object. The call
	// then fails validation with this text instead of executing.
	ArgsError string     `json:"argsError,omitempty"`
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
		return fmt.Errorf("tool_call %q: args must be a JSON object", p.ID)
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
	Signature string          `json:"signature"`
	Redacted  bool            `json:"redacted"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	ArgsError string          `json:"argsError"`
	Cache     *CacheHint      `json:"cacheHint"`
}

// UnmarshalJSON decodes the blocks, checking each "type" like UnmarshalBlock.
func (bs *Blocks) UnmarshalJSON(data []byte) error {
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
		return &TextBlock{Text: w.Text, Cache: w.Cache}, nil
	case BlockImage:
		return &ImageBlock{MimeType: w.MimeType, Data: w.Data, Cache: w.Cache}, nil
	case BlockThinking:
		return &ThinkingBlock{Thinking: w.Thinking, Signature: w.Signature, Redacted: w.Redacted, Cache: w.Cache}, nil
	case BlockToolCall:
		c := &ToolCallBlock{ID: w.ID, Name: w.Name, Args: w.Args, ArgsError: w.ArgsError, Cache: w.Cache}
		if len(c.Args) == 0 || string(c.Args) == "null" {
			c.Args = json.RawMessage("{}")
		} else if !isJSONObject(c.Args) {
			return nil, fmt.Errorf("tool_call %q: args must be a JSON object", c.ID)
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
	RoleToolResult Role = "tool_result"
)

// Origin records why a user message entered the conversation.
type Origin string

// User-message origins.
const (
	OriginPrompt            Origin = "prompt"
	OriginSteer             Origin = "steer"
	OriginFollowUp          Origin = "follow_up"
	OriginCompactionSummary Origin = "compaction_summary"
	OriginExtension         Origin = "extension"
)

// StopReason says why an assistant message ended.
type StopReason string

// Stop reasons.
const (
	// StopEndTurn means the model finished its turn.
	StopEndTurn StopReason = "end_turn"
	// StopToolUse means the model stopped to have tools called.
	StopToolUse StopReason = "tool_use"
	// StopMaxTokens means the output token limit cut the message off.
	StopMaxTokens StopReason = "max_tokens"
	// StopAborted means the run was cancelled while the message streamed.
	StopAborted StopReason = "aborted"
	// StopError means the provider failed; see AssistantMessage.ErrorMessage.
	StopError StopReason = "error"
)

// Cost is a monetary cost in US dollars, broken down by token kind.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// Usage is token usage for one provider call, or a cumulative total.
type Usage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// ReasoningTokens is the reasoning subset of OutputTokens, when the provider reports it.
	ReasoningTokens *int64 `json:"reasoningTokens,omitempty"`
	// Cost is computed by core from ModelInfo.Pricing when the provider does not report it.
	Cost *Cost `json:"cost,omitempty"`
}

// Add returns u plus o. Reasoning tokens and cost are summed when either side has them.
func (u Usage) Add(o Usage) Usage {
	sum := Usage{
		InputTokens:      u.InputTokens + o.InputTokens,
		OutputTokens:     u.OutputTokens + o.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + o.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + o.CacheWriteTokens,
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
			}
		}
		sum.Cost = &c
	}
	return sum
}

// TotalTokens returns input + output + cache read + cache write tokens.
func (u Usage) TotalTokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Message is a conversation message: *UserMessage, *AssistantMessage, or
// *ToolResultMessage.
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
	ID string `json:"id"`
	// Timestamp is Unix time in milliseconds.
	Timestamp int64 `json:"timestamp"`
	// Content holds *TextBlock and *ImageBlock values only.
	Content Blocks     `json:"content"`
	Origin  Origin     `json:"origin,omitempty"`
	Cache   *CacheHint `json:"cacheHint,omitempty"`
}

// AssistantMessage is one model response.
type AssistantMessage struct {
	ID string `json:"id"`
	// Timestamp is Unix time in milliseconds.
	Timestamp int64 `json:"timestamp"`
	// Content holds *TextBlock, *ThinkingBlock, and *ToolCallBlock values only.
	Content    Blocks     `json:"content"`
	Provider   string     `json:"provider"`
	Model      string     `json:"model"`
	StopReason StopReason `json:"stopReason"`
	// ErrorMessage explains StopError (and optionally StopAborted).
	ErrorMessage string     `json:"errorMessage,omitempty"`
	Usage        *Usage     `json:"usage,omitempty"`
	Cache        *CacheHint `json:"cacheHint,omitempty"`
}

// ToolResultMessage is the result of one tool call, in reply to a ToolCallBlock.
type ToolResultMessage struct {
	ID string `json:"id"`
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
	Cache   *CacheHint      `json:"cacheHint,omitempty"`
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

// MarshalJSON adds the "role" discriminator.
func (m AssistantMessage) MarshalJSON() ([]byte, error) {
	type plain AssistantMessage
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
	Role         *string         `json:"role"`
	ID           string          `json:"id"`
	Timestamp    int64           `json:"timestamp"`
	Content      Blocks          `json:"content"`
	Origin       Origin          `json:"origin"`
	Provider     string          `json:"provider"`
	Model        string          `json:"model"`
	StopReason   StopReason      `json:"stopReason"`
	ErrorMessage string          `json:"errorMessage"`
	Usage        *Usage          `json:"usage"`
	ToolCallID   string          `json:"toolCallId"`
	ToolName     string          `json:"toolName"`
	IsError      bool            `json:"isError"`
	Details      json.RawMessage `json:"details"`
	Cache        *CacheHint      `json:"cacheHint"`
}

func (w *wireMessage) message() (Message, error) {
	if w == nil || w.Role == nil {
		return nil, errors.New("no role")
	}
	switch Role(*w.Role) {
	case RoleUser:
		if err := allowBlocks(w.Content, RoleUser, BlockText, BlockImage); err != nil {
			return nil, err
		}
		return &UserMessage{ID: w.ID, Timestamp: w.Timestamp, Content: w.Content, Origin: w.Origin, Cache: w.Cache}, nil
	case RoleAssistant:
		if err := allowBlocks(w.Content, RoleAssistant, BlockText, BlockThinking, BlockToolCall); err != nil {
			return nil, err
		}
		return &AssistantMessage{
			ID: w.ID, Timestamp: w.Timestamp, Content: w.Content, Provider: w.Provider, Model: w.Model,
			StopReason: w.StopReason, ErrorMessage: w.ErrorMessage, Usage: w.Usage, Cache: w.Cache,
		}, nil
	case RoleToolResult:
		if err := allowBlocks(w.Content, RoleToolResult, BlockText, BlockImage); err != nil {
			return nil, err
		}
		return &ToolResultMessage{
			ID: w.ID, Timestamp: w.Timestamp, ToolCallID: w.ToolCallID, ToolName: w.ToolName,
			Content: w.Content, IsError: w.IsError, Details: w.Details, Cache: w.Cache,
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
