package bifrostx

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/contract"
)

// buildRequest turns a larp request into a Bifrost chat request for model on provider.
func buildRequest(provider schemas.ModelProvider, info contract.ModelInfo, req *contract.Request) (*schemas.BifrostChatRequest, error) {
	params := &schemas.ChatParameters{}
	// The model's limit, or a lower cap the request asks for (a cap above the limit would be
	// rejected, and a routed request may go to a model with a lower limit than the session's).
	switch maxOut := req.MaxOutputTokens; {
	case maxOut > 0 && (info.MaxOutputTokens <= 0 || maxOut < info.MaxOutputTokens):
		params.MaxCompletionTokens = schemas.Ptr(maxOut)
	case info.MaxOutputTokens > 0:
		params.MaxCompletionTokens = schemas.Ptr(info.MaxOutputTokens)
	}
	if effort := reasoningEffort(req.Thinking); effort != "" {
		params.Reasoning = &schemas.ChatReasoning{Effort: schemas.Ptr(effort)}
	}
	for _, t := range req.Tools() {
		tool, err := chatTool(t)
		if err != nil {
			return nil, err
		}
		params.Tools = append(params.Tools, tool)
	}

	var input []schemas.ChatMessage
	if sys := systemMessage(req.Messages); sys != nil {
		input = append(input, *sys)
	}
	for _, m := range req.Messages {
		msg, ok, err := chatMessage(m, info)
		if err != nil {
			return nil, err
		}
		if ok {
			input = append(input, msg)
		}
	}
	return &schemas.BifrostChatRequest{Provider: provider, Model: info.ID, Input: input, Params: params}, nil
}

// reasoningEffort maps a thinking level to Bifrost's reasoning effort; "" means no reasoning. Bifrost
// turns the effort into each model's own mode (a thinking budget, adaptive thinking, or effort).
func reasoningEffort(l contract.ThinkingLevel) string {
	switch l {
	case contract.ThinkingMinimal, contract.ThinkingLow, contract.ThinkingMedium, contract.ThinkingHigh:
		return string(l)
	case contract.ThinkingXHigh, contract.ThinkingMax:
		return string(contract.ThinkingHigh)
	}
	return ""
}

// systemMessage folds every system message of the transcript into one leading system message: the
// content, then each section, as text blocks, so a section's cache hint can mark its own block.
func systemMessage(msgs contract.Messages) *schemas.ChatMessage {
	sm := contract.CurrentSystemMessage(msgs)
	if sm == nil {
		return nil
	}
	var blocks []schemas.ChatContentBlock
	if text := strings.TrimSpace(sm.Content.Text()); text != "" {
		blocks = append(blocks, textBlock(text, nil))
	}
	for _, s := range sm.Sections {
		if s.Remove || strings.TrimSpace(s.Text) == "" {
			continue
		}
		blocks = append(blocks, textBlock(s.Text, s.Cache))
	}
	if len(blocks) == 0 {
		return nil
	}
	return &schemas.ChatMessage{Role: schemas.ChatMessageRoleSystem, Content: &schemas.ChatMessageContent{ContentBlocks: blocks}}
}

func textBlock(text string, hint *contract.CacheHint) schemas.ChatContentBlock {
	return schemas.ChatContentBlock{Type: schemas.ChatContentBlockTypeText, Text: schemas.Ptr(text), CacheControl: cacheControl(hint)}
}

// cacheControl maps a larp cache hint to Bifrost's: a breakpoint becomes an ephemeral cache
// control, with the hint's TTL ("5m" or "1h") when it has one.
func cacheControl(hint *contract.CacheHint) *schemas.CacheControl {
	if hint == nil || !hint.Breakpoint {
		return nil
	}
	cc := &schemas.CacheControl{Type: schemas.CacheControlTypeEphemeral}
	if hint.TTL != "" {
		cc.TTL = schemas.Ptr(hint.TTL)
	}
	return cc
}

// chatTool declares a tool to Bifrost.
func chatTool(t contract.ToolSpec) (schemas.ChatTool, error) {
	params := &schemas.ToolFunctionParameters{}
	if len(t.InputSchema) > 0 {
		if err := json.Unmarshal(t.InputSchema, params); err != nil {
			return schemas.ChatTool{}, fmt.Errorf("tool %q: parameters: %w", t.Name, err)
		}
	}
	if params.Type == "" {
		params.Type = "object"
	}
	if params.Properties == nil {
		params.Properties = schemas.NewOrderedMap()
	}
	fn := &schemas.ChatToolFunction{Name: t.Name, Parameters: params}
	if t.Description != "" {
		fn.Description = schemas.Ptr(t.Description)
	}
	return schemas.ChatTool{Type: schemas.ChatToolTypeFunction, Function: fn, CacheControl: cacheControl(t.Cache)}, nil
}

// chatMessage converts one transcript message. System messages are skipped (systemMessage folds
// them), and so are messages left with nothing to send.
func chatMessage(m contract.Message, model contract.ModelInfo) (schemas.ChatMessage, bool, error) {
	switch m := contract.LLMMessage(m).(type) {
	case *contract.UserMessage:
		blocks := contentBlocks(m.Content, m.Cache)
		if len(blocks) == 0 {
			return schemas.ChatMessage{}, false, nil
		}
		return schemas.ChatMessage{Role: schemas.ChatMessageRoleUser, Content: &schemas.ChatMessageContent{ContentBlocks: blocks}}, true, nil
	case *contract.ToolResultMessage:
		blocks := contentBlocks(m.Content, nil)
		if len(blocks) == 0 {
			blocks = []schemas.ChatContentBlock{textBlock("(no output)", nil)}
		}
		tm := &schemas.ChatToolMessage{ToolCallID: schemas.Ptr(m.ToolCallID)}
		if m.IsError {
			tm.IsError = schemas.Ptr(true)
		}
		return schemas.ChatMessage{
			Role: schemas.ChatMessageRoleTool, Content: &schemas.ChatMessageContent{ContentBlocks: blocks}, ChatToolMessage: tm,
		}, true, nil
	case *contract.AssistantMessage:
		return assistantMessage(m, model)
	}
	return schemas.ChatMessage{}, false, nil
}

// assistantMessage converts an assistant message. Thinking is replayed only to the model that
// produced it (signatures are model-specific); elsewhere it is left out, as pi does.
func assistantMessage(m *contract.AssistantMessage, model contract.ModelInfo) (schemas.ChatMessage, bool, error) {
	sameModel := m.Provider == model.Provider && m.Model == model.ID
	am := &schemas.ChatAssistantMessage{}
	var blocks []schemas.ChatContentBlock
	for _, b := range m.Content {
		switch b := b.(type) {
		case *contract.TextBlock:
			if b.Text != "" {
				blocks = append(blocks, textBlock(b.Text, b.Cache))
			}
		case *contract.ThinkingBlock:
			if !sameModel {
				continue
			}
			switch {
			case b.Redacted:
				am.ReasoningDetails = append(am.ReasoningDetails, schemas.ChatReasoningDetails{
					Index: len(am.ReasoningDetails), Type: schemas.BifrostReasoningDetailsTypeEncrypted, Data: schemas.Ptr(b.Signature),
				})
			case b.Signature != "" || strings.TrimSpace(b.Thinking) != "":
				rd := schemas.ChatReasoningDetails{
					Index: len(am.ReasoningDetails), Type: schemas.BifrostReasoningDetailsTypeText, Text: schemas.Ptr(b.Thinking),
				}
				if b.Signature != "" {
					rd.Signature = schemas.Ptr(b.Signature)
				}
				am.ReasoningDetails = append(am.ReasoningDetails, rd)
			}
		case *contract.ToolCallBlock:
			args := string(b.Args)
			if args == "" {
				args = "{}"
			}
			am.ToolCalls = append(am.ToolCalls, schemas.ChatAssistantMessageToolCall{
				Index: uint16(len(am.ToolCalls)), Type: schemas.Ptr("function"), ID: schemas.Ptr(b.ID),
				Function:     schemas.ChatAssistantMessageToolCallFunction{Name: schemas.Ptr(b.Name), Arguments: args},
				CacheControl: cacheControl(b.Cache),
			})
		}
	}
	if len(blocks) == 0 && len(am.ToolCalls) == 0 && len(am.ReasoningDetails) == 0 {
		return schemas.ChatMessage{}, false, nil
	}
	msg := schemas.ChatMessage{Role: schemas.ChatMessageRoleAssistant, ChatAssistantMessage: am}
	if len(blocks) > 0 {
		msg.Content = &schemas.ChatMessageContent{ContentBlocks: blocks}
	}
	return msg, true, nil
}

// contentBlocks converts text and image blocks. A message-level cache hint marks the last block.
func contentBlocks(bs contract.Blocks, hint *contract.CacheHint) []schemas.ChatContentBlock {
	var out []schemas.ChatContentBlock
	for _, b := range bs {
		switch b := b.(type) {
		case *contract.TextBlock:
			if b.Text != "" {
				out = append(out, textBlock(b.Text, b.Cache))
			}
		case *contract.ImageBlock:
			out = append(out, schemas.ChatContentBlock{
				Type:           schemas.ChatContentBlockTypeImage,
				ImageURLStruct: &schemas.ChatInputImage{URL: "data:" + b.MimeType + ";base64," + b.Data},
				CacheControl:   cacheControl(b.Cache),
			})
		}
	}
	if cc := cacheControl(hint); cc != nil && len(out) > 0 {
		out[len(out)-1].CacheControl = cc
	}
	return out
}
