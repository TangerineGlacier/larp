package contract

import (
	"context"
	"encoding/json"
)

// ToolCallInfo identifies a tool call for hooks.
type ToolCallInfo struct {
	ToolCallID string
	ToolName   string
	// Args are the validated arguments (after earlier hooks' modifications).
	Args  json.RawMessage
	Turn  int
	RunID string
}

// BeforeDecision is a BeforeToolCallHook's verdict. The zero value lets the call proceed.
type BeforeDecision struct {
	// Block prevents execution; the model receives an IsError result with Reason.
	Block  bool
	Reason string
	// ModifyArgs, when non-nil, replaces the arguments. They are validated again.
	ModifyArgs json.RawMessage
}

// ResultOverride changes a tool result in an AfterToolCallHook. Nil fields keep the
// current value; there is no deep merge.
type ResultOverride struct {
	// Content, when non-nil, replaces the content.
	Content Blocks
	// Details, when non-nil, replaces the details.
	Details json.RawMessage
	// IsError, when non-nil, replaces the error flag.
	IsError *bool
}

// TurnInfo describes the provider request a TransformContextHook is preparing.
type TurnInfo struct {
	Turn  int
	RunID string
	Model ModelInfo
}

// PromptContext is the input to system-prompt builders and contributors.
type PromptContext struct {
	CWD   string
	Tools []ToolSpec
	Model ModelInfo
	Env   ExecEnv
	// GlobalDir is the L.A.R.P. home directory ($LARP_HOME, default ~/.larp).
	GlobalDir string
}

// BeforeToolCallHook can block a call or change its arguments.
type BeforeToolCallHook func(ctx context.Context, call ToolCallInfo) (BeforeDecision, error)

// AfterToolCallHook can change a call's result.
type AfterToolCallHook func(ctx context.Context, call ToolCallInfo, result ToolResult) (*ResultOverride, error)

// TransformContextHook rewrites a provider request before it is sent. It receives a deep
// copy and may modify and return it, or return a new request. The caching workstream uses
// it to set CacheHint values. Changes do not affect agent state or the session file.
type TransformContextHook func(ctx context.Context, req *Request, info TurnInfo) (*Request, error)

// PromptContributor adds system-prompt parts. Part IDs should start with "ext:".
type PromptContributor func(ctx context.Context, pc PromptContext) ([]SystemPart, error)

// ExtensionAPI is what an extension can use and hook into.
//
// Hooks run in registration order. A BeforeToolCall Block stops the chain; ModifyArgs
// results chain. AfterToolCall overrides apply in order. TransformContext hooks chain.
// A hook that returns an error or panics fails safe — BeforeToolCall blocks the call,
// AfterToolCall keeps the original result, TransformContext sends the untransformed
// request — and an ErrorEvent with source "hook" is emitted.
type ExtensionAPI interface {
	// Tools is the agent's tool registry; extensions may add, replace, or remove tools.
	Tools() ToolRegistry
	CWD() string
	Env() ExecEnv
	// OnEvent subscribes to every event; it returns an unsubscribe function.
	OnEvent(fn func(Event)) (unsubscribe func())
	BeforeToolCall(hook BeforeToolCallHook)
	AfterToolCall(hook AfterToolCallHook)
	TransformContext(hook TransformContextHook)
	SystemPrompt(contributor PromptContributor)
}

// Extension is a compiled-in plug-in, passed to the agent at construction.
type Extension interface {
	// Name identifies the extension in errors and prompt-part IDs.
	Name() string
	// Setup registers tools and hooks. An error fails agent construction.
	Setup(api ExtensionAPI) error
}
