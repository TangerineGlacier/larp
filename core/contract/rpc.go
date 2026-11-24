package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// RPC command types (RPCCommand.Type). docs/rpc.md documents each one.
const (
	RPCPrompt        = "prompt"
	RPCSteer         = "steer"
	RPCFollowUp      = "follow_up"
	RPCAbort         = "abort"
	RPCGetState      = "get_state"
	RPCGetMessages   = "get_messages"
	RPCNewSession    = "new_session"
	RPCSwitchSession = "switch_session"
	RPCListSessions  = "list_sessions"
	RPCBranch        = "branch"
	RPCFork          = "fork"
	RPCCompact       = "compact"
	RPCSetModel      = "set_model"
	RPCShutdown      = "shutdown"

	RPCGetAvailableModels         = "get_available_models"
	RPCCycleModel                 = "cycle_model"
	RPCSetThinkingLevel           = "set_thinking_level"
	RPCCycleThinkingLevel         = "cycle_thinking_level"
	RPCGetAvailableThinkingLevels = "get_available_thinking_levels"
	RPCGetSessionStats            = "get_session_stats"
	RPCClone                      = "clone"
	RPCGetForkMessages            = "get_fork_messages"
	RPCGetEntries                 = "get_entries"
	RPCGetTree                    = "get_tree"
	RPCGetLastAssistantText       = "get_last_assistant_text"
	RPCSetSessionName             = "set_session_name"
	RPCGetCommands                = "get_commands"
	// RPCSetPermissionMode changes the permission mode (a larp extra): ask, auto or off.
	RPCSetPermissionMode = "set_permission_mode"

	RPCClearQueue        = "clear_queue"
	RPCSetSteeringMode   = "set_steering_mode"
	RPCSetFollowUpMode   = "set_follow_up_mode"
	RPCSetAutoCompaction = "set_auto_compaction"
	RPCSetAutoRetry      = "set_auto_retry"
	RPCAbortRetry        = "abort_retry"
	RPCBash              = "bash"
	RPCAbortBash         = "abort_bash"
)

// QueueMode says how many queued messages the agent takes at each delivery point.
type QueueMode string

// Queue modes. Pi's default for both queues is one-at-a-time.
const (
	// QueueAll delivers every queued message at once.
	QueueAll QueueMode = "all"
	// QueueOneAtATime delivers the oldest queued message and leaves the rest for the next
	// delivery point.
	QueueOneAtATime QueueMode = "one-at-a-time"
)

// Valid reports whether m is a defined queue mode.
func (m QueueMode) Valid() bool { return m == QueueAll || m == QueueOneAtATime }

// RPCCommandParse is the command name of the response to a line that is not valid JSON
// (as in pi).
const RPCCommandParse = "parse"

// Streaming behaviours of a prompt sent while a run is active (RPCCommand.StreamingBehavior).
const (
	StreamingSteer    = "steer"
	StreamingFollowUp = "followUp"
)

// Dispositions reported in the data of prompt, steer and follow_up responses.
const (
	// DispositionStarted means the input started a new run.
	DispositionStarted = "started"
	// DispositionQueued means the input waits for the active run (steer: the next turn
	// boundary; follow_up: until the agent would stop).
	DispositionQueued = "queued"
	// DispositionHandled means the input needed no run. Pi reports it for extension
	// commands; this engine does not use it yet.
	DispositionHandled = "handled"
)

// RPC error codes (RPCError.Code).
const (
	RPCErrParse          = "parse_error"
	RPCErrUnknownCommand = "unknown_command"
	RPCErrInvalidParams  = "invalid_params"
	RPCErrBusy           = "busy"
	RPCErrNotFound       = "not_found"
	RPCErrUnsupported    = "unsupported"
	RPCErrInternal       = "internal"
)

// RPCCommand is one line read by the RPC server. Which fields apply depends on Type. The
// names and shapes are pi's (modes/rpc/rpc-types.ts).
type RPCCommand struct {
	// ID is echoed in the response. Optional, as in pi.
	ID   string `json:"id,omitempty"`
	Type string `json:"type"`
	// Message is the text for prompt, steer and follow_up.
	Message string `json:"message,omitempty"`
	// Images are attached to a prompt, steer or follow_up.
	Images []*ImageBlock `json:"images,omitempty"`
	// StreamingBehavior (prompt) says what to do when a run is active: "steer" or
	// "followUp". Without it, a prompt during a run fails with the busy code.
	StreamingBehavior string `json:"streamingBehavior,omitempty"`
	// ParentSession (new_session) is recorded in the new session's header.
	ParentSession string `json:"parentSession,omitempty"`
	// Provider and ModelID (set_model) name the model.
	Provider string `json:"provider,omitempty"`
	ModelID  string `json:"modelId,omitempty"`
	// CustomInstructions (compact) is added to the summarization prompt.
	CustomInstructions string `json:"customInstructions,omitempty"`
	// SessionPath (switch_session) is a session file path or, for stores without files,
	// the session ID.
	SessionPath string `json:"sessionPath,omitempty"`
	// EntryID is used by fork and branch.
	EntryID string `json:"entryId,omitempty"`
	// Level is the thinking level of set_thinking_level.
	Level ThinkingLevel `json:"level,omitempty"`
	// Since (get_entries) limits the result to the entries after this one.
	Since *string `json:"since,omitempty"`
	// Name is the session name of set_session_name.
	Name string `json:"name,omitempty"`
	// Mode is the queue mode of set_steering_mode and set_follow_up_mode.
	Mode QueueMode `json:"mode,omitempty"`
	// PermissionMode is the mode of set_permission_mode: "ask", "auto" or "off".
	PermissionMode string `json:"permissionMode,omitempty"`
	// Enabled is the switch of set_auto_compaction and set_auto_retry. It must be present.
	Enabled *bool `json:"enabled,omitempty"`
	// Command is the shell command of bash.
	Command string `json:"command,omitempty"`
	// ExcludeFromContext (bash) keeps the command and its output out of what the model sees.
	ExcludeFromContext bool `json:"excludeFromContext,omitempty"`
	// Limit is used by list_sessions (a larp extra); 0 means no limit.
	Limit int `json:"limit,omitempty"`
}

// ContentBlocks builds the user content of a prompt, steer or follow_up: the message text
// followed by the images. It fails when both are empty.
func (c RPCCommand) ContentBlocks() (Blocks, error) {
	var bs Blocks
	if strings.TrimSpace(c.Message) != "" {
		bs = append(bs, &TextBlock{Text: c.Message})
	}
	for i, img := range c.Images {
		if img == nil || img.Data == "" || img.MimeType == "" {
			return nil, fmt.Errorf("images[%d] needs data and mimeType", i)
		}
		bs = append(bs, img)
	}
	if len(bs) == 0 {
		return nil, errors.New("message is required")
	}
	return bs, nil
}

// RPC output line types (the "type" field of the lines the server writes besides events,
// which carry their own event type).
const (
	RPCLineReady    = "ready"
	RPCLineResponse = "response"
	// RPCLineExtensionUIRequest is a question for the client (pi's extension_ui_request).
	RPCLineExtensionUIRequest = "extension_ui_request"
)

// RPCCmdExtensionUIResponse is the type of the line a client writes to answer an
// extension_ui_request. Unlike a command it gets no response line, as in pi.
const RPCCmdExtensionUIResponse = "extension_ui_response"

// Methods of RPCExtensionUIRequest that the server uses. Pi defines more (input, editor,
// notify, …) for its extensions; larp's decision layer needs only these two.
const (
	// UIMethodSelect asks the user to pick one of Options; the answer is the chosen option.
	UIMethodSelect = "select"
	// UIMethodConfirm asks a yes/no question.
	UIMethodConfirm = "confirm"
)

// RPCExtensionUIRequest asks the client's user a question (pi's RpcExtensionUIRequest, for the
// select and confirm methods). The server writes it when a hook asks to approve a tool call
// and the client's connection is the approver (CORE-099). The extras after Timeout are
// larp's: they let a client draw a richer dialog, and pi clients ignore them.
type RPCExtensionUIRequest struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Method string `json:"method"`
	Title  string `json:"title"`
	// Options is the list to choose from (select).
	Options []string `json:"options,omitempty"`
	// Message is the question's detail (confirm).
	Message string `json:"message,omitempty"`
	// Timeout is how long the user has to answer, in milliseconds. After it the server
	// denies the call and ignores a late answer.
	Timeout int64 `json:"timeout,omitempty"`

	// ToolCallID, ToolName and Args identify the tool call (larp extra).
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolName   string          `json:"toolName,omitempty"`
	Args       json.RawMessage `json:"args,omitempty"`
	// Tier is the risk tier, and Rule the rule that "allow always" would add (larp extras).
	Tier string `json:"tier,omitempty"`
	Rule string `json:"rule,omitempty"`
}

// RPCExtensionUIResponse is a client's answer to an RPCExtensionUIRequest (pi's
// RpcExtensionUIResponse): a Value for select, Confirmed for confirm, or Cancelled for either,
// which counts as a denial. Message and Rule are larp extras.
type RPCExtensionUIResponse struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	// Value is the chosen option, exactly as listed in the request.
	Value *string `json:"value,omitempty"`
	// Confirmed is the answer to a confirm request; true allows the call once.
	Confirmed *bool `json:"confirmed,omitempty"`
	// Cancelled dismisses the dialog.
	Cancelled bool `json:"cancelled,omitempty"`
	// Message is a note for the model that goes with a denial.
	Message string `json:"message,omitempty"`
	// Rule replaces the rule that "allow always" adds.
	Rule string `json:"rule,omitempty"`
}

// RPCReady is the first line the server writes.
type RPCReady struct {
	Type            string   `json:"type"`
	ContractVersion string   `json:"contractVersion"`
	Capabilities    []string `json:"capabilities"`
}

// RPCResponse answers one command, matched by ID when the command had one. It has pi's
// shape: success, then data or an error message.
type RPCResponse struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	// Command is the type of the command answered ("parse" for a line that was not JSON).
	Command string `json:"command"`
	Success bool   `json:"success"`
	// Data is the command's result when Success (see docs/rpc.md).
	Data json.RawMessage `json:"data,omitempty"`
	// Error is the message of a failed command, a plain string as in pi.
	Error string `json:"error,omitempty"`
	// Code classifies a failure (one of the RPCErr constants). It is a larp extra.
	Code string `json:"code,omitempty"`
}

// RPCEventLine carries one engine event. On the wire it is the bare event object, as in
// pi: {"type":"agent_start",…}.
type RPCEventLine struct {
	Event Event
}

// MarshalJSON writes the event itself.
func (l RPCEventLine) MarshalJSON() ([]byte, error) { return json.Marshal(l.Event) }

// UnmarshalJSON decodes the event with UnmarshalEvent.
func (l *RPCEventLine) UnmarshalJSON(data []byte) error {
	e, err := UnmarshalEvent(data)
	if err != nil {
		return err
	}
	l.Event = e
	return nil
}

// RPCOutLine is a decoded server line; exactly one of the pointers is set.
type RPCOutLine struct {
	Ready     *RPCReady
	Response  *RPCResponse
	Event     *RPCEventLine
	UIRequest *RPCExtensionUIRequest
}

// UnmarshalRPCOutLine decodes one line written by the RPC server.
func UnmarshalRPCOutLine(data []byte) (RPCOutLine, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return RPCOutLine{}, fmt.Errorf("rpc line: %w", err)
	}
	var out RPCOutLine
	switch kind {
	case RPCLineReady:
		out.Ready = &RPCReady{}
		err = json.Unmarshal(data, out.Ready)
	case RPCLineResponse:
		out.Response = &RPCResponse{}
		err = json.Unmarshal(data, out.Response)
	case RPCLineExtensionUIRequest:
		out.UIRequest = &RPCExtensionUIRequest{}
		err = json.Unmarshal(data, out.UIRequest)
	default: // any other type is an engine event, written bare
		out.Event = &RPCEventLine{}
		err = json.Unmarshal(data, out.Event)
		kind = "event"
	}
	if err != nil {
		return RPCOutLine{}, fmt.Errorf("rpc %s line: %w", kind, err)
	}
	return out, nil
}

// AgentState is a snapshot of an agent, returned by RPC get_state. The JSON is pi's
// RpcSessionState; the fields after PendingMessageCount are larp extras.
type AgentState struct {
	Model         ModelInfo     `json:"model"`
	ThinkingLevel ThinkingLevel `json:"thinkingLevel"`
	// Running is true while a run is active (pi: isStreaming).
	Running bool `json:"isStreaming"`
	// Compacting is true while the active run is compacting the context.
	Compacting bool `json:"isCompacting"`
	// SessionFile is the session's file path; "" for sessions that are not stored in a file.
	SessionFile string `json:"sessionFile,omitempty"`
	SessionID   string `json:"sessionId"`
	// SessionName is the latest name set with a session_info entry.
	SessionName  string `json:"sessionName,omitempty"`
	MessageCount int    `json:"messageCount"`
	// PendingMessageCount is the number of queued steering and follow-up messages.
	PendingMessageCount int       `json:"pendingMessageCount"`
	SteeringMode        QueueMode `json:"steeringMode"`
	FollowUpMode        QueueMode `json:"followUpMode"`
	// AutoCompaction is whether threshold compaction runs by itself (overflow and manual
	// compaction always work).
	AutoCompaction bool `json:"autoCompactionEnabled"`

	// RunID is the active run, if any.
	RunID            string   `json:"runId,omitempty"`
	PendingToolCalls []string `json:"pendingToolCalls"`
	Usage            Usage    `json:"usage"`
	QueuedSteering   int      `json:"queuedSteering"`
	QueuedFollowUp   int      `json:"queuedFollowUp"`
}

// SessionStats is the data of get_session_stats: pi's SessionStats. It counts every entry of
// the session, including history that compaction removed from the context, so the totals are
// what was billed.
type SessionStats struct {
	SessionFile       string `json:"sessionFile,omitempty"`
	SessionID         string `json:"sessionId"`
	UserMessages      int    `json:"userMessages"`
	AssistantMessages int    `json:"assistantMessages"`
	ToolCalls         int    `json:"toolCalls"`
	ToolResults       int    `json:"toolResults"`
	TotalMessages     int    `json:"totalMessages"`
	Tokens            struct {
		Input      int64 `json:"input"`
		Output     int64 `json:"output"`
		CacheRead  int64 `json:"cacheRead"`
		CacheWrite int64 `json:"cacheWrite"`
		Total      int64 `json:"total"`
	} `json:"tokens"`
	Cost float64 `json:"cost"`
	// Cache is the cache statistics of Tokens over the whole session; a larp extra (CORE-114),
	// absent when no prompt tokens were billed.
	Cache *CacheStats `json:"cache,omitempty"`
	// CacheWaste totals the session's cache misses (prompt tokens re-billed that the previous call had
	// cached, and what they cost); present whenever Cache is. A larp extra (CORE-114).
	CacheWaste   *CacheWaste   `json:"cacheWaste,omitempty"`
	ContextUsage *ContextUsage `json:"contextUsage,omitempty"`
}

// ContextUsage is the size of the context a turn would send now, against the model's window.
type ContextUsage struct {
	// Tokens is an estimate.
	Tokens        int     `json:"tokens"`
	ContextWindow int     `json:"contextWindow"`
	Percent       float64 `json:"percent"`
}

// ForkMessage is one user message of get_fork_messages: a point the session can be forked at.
type ForkMessage struct {
	EntryID string `json:"entryId"`
	Text    string `json:"text"`
}

// SessionTreeNode is one node of get_tree: an entry, its children (oldest first) and its label.
type SessionTreeNode struct {
	Entry          SessionEntry       `json:"entry"`
	Children       []*SessionTreeNode `json:"children"`
	Label          string             `json:"label,omitempty"`
	LabelTimestamp EntryTime          `json:"labelTimestamp,omitempty"`
}

// ModelCycleResult is the data of cycle_model.
type ModelCycleResult struct {
	Model         ModelInfo     `json:"model"`
	ThinkingLevel ThinkingLevel `json:"thinkingLevel"`
	// IsScoped is true when the cycle ran over a restricted set of models. This engine has no
	// scoped models yet, so it is always false.
	IsScoped bool `json:"isScoped"`
}

// RPCSlashCommand is one entry of get_commands: a command that can be invoked through a
// prompt ("/name").
type RPCSlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Source is "extension", "prompt" or "skill".
	Source string `json:"source"`
}

// BashResult is the data of the RPC bash command: pi's BashResult. The same fields are
// recorded in the session as a BashExecutionMessage.
type BashResult struct {
	// Output is stdout and stderr combined, cut to the same limits as the bash tool.
	Output string `json:"output"`
	// ExitCode is nil when the process was killed or cancelled.
	ExitCode  *int `json:"exitCode,omitempty"`
	Cancelled bool `json:"cancelled"`
	Truncated bool `json:"truncated"`
	// FullOutputPath names the file holding the whole output when Truncated.
	FullOutputPath string `json:"fullOutputPath,omitempty"`
}

// ClearedQueue is the data of clear_queue: the texts that were still queued.
type ClearedQueue struct {
	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`
}
