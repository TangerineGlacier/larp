package contract

import (
	"encoding/json"
	"errors"
	"fmt"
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
	RPCResumeSession = "resume_session"
	RPCListSessions  = "list_sessions"
	RPCBranch        = "branch"
	RPCFork          = "fork"
	RPCCompact       = "compact"
	RPCSetModel      = "set_model"
	RPCShutdown      = "shutdown"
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

// RPCCommand is one line read by the RPC server. Which fields apply depends on Type.
type RPCCommand struct {
	// ID is echoed in the response. Required.
	ID   string `json:"id"`
	Type string `json:"type"`
	// Content is the message for prompt, steer, and follow_up: a JSON string, or an array
	// of text/image content blocks.
	Content json.RawMessage `json:"content,omitempty"`
	// SessionID is used by resume_session.
	SessionID string `json:"sessionId,omitempty"`
	// EntryID is used by branch and fork.
	EntryID string `json:"entryId,omitempty"`
	// Model is used by set_model, as "provider/model".
	Model string `json:"model,omitempty"`
	// Limit is used by list_sessions; 0 means no limit.
	Limit int `json:"limit,omitempty"`
}

// ContentBlocks decodes Content (a string or an array of text/image blocks).
func (c RPCCommand) ContentBlocks() (Blocks, error) {
	if len(c.Content) == 0 {
		return nil, errors.New("content is required")
	}
	var s string
	if err := json.Unmarshal(c.Content, &s); err == nil {
		if s == "" {
			return nil, errors.New("content is empty")
		}
		return Blocks{&TextBlock{Text: s}}, nil
	}
	var bs Blocks
	if err := json.Unmarshal(c.Content, &bs); err != nil {
		return nil, fmt.Errorf("content must be a string or an array of blocks: %w", err)
	}
	if len(bs) == 0 {
		return nil, errors.New("content is empty")
	}
	if err := allowBlocks(bs, RoleUser, BlockText, BlockImage); err != nil {
		return nil, err
	}
	return bs, nil
}

// RPCError describes a failed command.
type RPCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RPC output line types (the "type" field of every line the server writes).
const (
	RPCLineReady    = "ready"
	RPCLineResponse = "response"
	RPCLineEvent    = "event"
)

// RPCReady is the first line the server writes.
type RPCReady struct {
	Type            string   `json:"type"`
	ContractVersion string   `json:"contractVersion"`
	Capabilities    []string `json:"capabilities"`
}

// RPCResponse answers exactly one command, matched by ID.
type RPCResponse struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	// Data is the command's result when OK (see docs/rpc.md).
	Data  json.RawMessage `json:"data,omitempty"`
	Error *RPCError       `json:"error,omitempty"`
}

// RPCEventLine carries one engine event.
type RPCEventLine struct {
	Type  string `json:"type"`
	Event Event  `json:"event"`
}

// UnmarshalJSON decodes the event with UnmarshalEvent.
func (l *RPCEventLine) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type  string          `json:"type"`
		Event json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e, err := UnmarshalEvent(raw.Event)
	if err != nil {
		return err
	}
	l.Type, l.Event = raw.Type, e
	return nil
}

// RPCOutLine is a decoded server line; exactly one of the pointers is set.
type RPCOutLine struct {
	Ready    *RPCReady
	Response *RPCResponse
	Event    *RPCEventLine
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
	case RPCLineEvent:
		out.Event = &RPCEventLine{}
		err = json.Unmarshal(data, out.Event)
	default:
		return RPCOutLine{}, fmt.Errorf("rpc line: unknown type %q", kind)
	}
	if err != nil {
		return RPCOutLine{}, fmt.Errorf("rpc %s line: %w", kind, err)
	}
	return out, nil
}

// AgentState is a snapshot of an agent, returned by RPC get_state.
type AgentState struct {
	Running   bool      `json:"running"`
	Model     ModelInfo `json:"model"`
	SessionID string    `json:"sessionId,omitempty"`
	// RunID is the active run, if any.
	RunID            string   `json:"runId,omitempty"`
	MessageCount     int      `json:"messageCount"`
	PendingToolCalls []string `json:"pendingToolCalls"`
	Usage            Usage    `json:"usage"`
	QueuedSteering   int      `json:"queuedSteering"`
	QueuedFollowUp   int      `json:"queuedFollowUp"`
}
