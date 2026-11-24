package contract

import (
	"context"
	"encoding/json"
)

// ToolResult is what a tool returns.
type ToolResult struct {
	// Content is what the model sees: *TextBlock and *ImageBlock values only.
	Content Blocks `json:"content"`
	// Details is structured data for UIs (a diff, an exit code, …). It is never sent to
	// the model and must be valid JSON when set.
	Details json.RawMessage `json:"details,omitempty"`
	// IsError marks a failed call. The model sees Content as an error result.
	IsError bool `json:"isError"`
}

// UpdateKind discriminates ToolUpdate values.
type UpdateKind string

// Tool update kinds.
const (
	// UpdateOutput carries a chunk of process output (Stream, Chunk).
	UpdateOutput UpdateKind = "output"
	// UpdateProgress carries a human-readable progress message (Message).
	UpdateProgress UpdateKind = "progress"
	// UpdateDetails carries interim structured details (Details).
	UpdateDetails UpdateKind = "details"
)

// ToolUpdate is a partial update from a running tool, emitted as a ToolExecutionUpdate
// event. Which fields are set depends on Kind.
type ToolUpdate struct {
	Kind UpdateKind `json:"kind"`
	// Stream is "stdout" or "stderr" for UpdateOutput.
	Stream string `json:"stream,omitempty"`
	// Chunk is output text for UpdateOutput. It never splits a UTF-8 sequence.
	Chunk string `json:"chunk,omitempty"`
	// Message is the progress text for UpdateProgress.
	Message string `json:"message,omitempty"`
	// Details is the payload for UpdateDetails.
	Details json.RawMessage `json:"details,omitempty"`
}

// ConcurrencyMode says how a tool call may overlap with other calls in the same batch.
type ConcurrencyMode string

// Concurrency modes.
const (
	// ConcurrencyShared calls run alongside any other non-exclusive call (read-only tools).
	ConcurrencyShared ConcurrencyMode = "shared"
	// ConcurrencyKeyed calls are serialized with calls sharing any of their Keys (e.g.
	// file paths) and run in parallel with everything else that is not exclusive.
	ConcurrencyKeyed ConcurrencyMode = "keyed"
	// ConcurrencyExclusive calls run alone: they wait for every earlier call in the batch
	// and block every later one.
	ConcurrencyExclusive ConcurrencyMode = "exclusive"
)

// Concurrency is a tool call's scheduling requirement.
type Concurrency struct {
	Mode ConcurrencyMode
	// Keys are the resources a keyed call holds, e.g. resolved real file paths.
	Keys []string
}

// ToolContext is passed to a tool for one call.
type ToolContext struct {
	// CWD is the session's working directory.
	CWD string
	// Env is the only way a tool may touch files or run processes.
	Env ExecEnv
	// Files tracks file state for stale-write protection. Shared across a session.
	Files FileTracker
	// Model describes the current model (e.g. whether it accepts images).
	Model ModelInfo
	// ToolCallID identifies the call.
	ToolCallID string
	// Approver is the Approver of the agent running the tool, nil when it has none. A tool that
	// starts other agents (subagents) hands it to them, so their questions reach the same person.
	Approver Approver
	// Update emits a ToolExecutionUpdate. It is never nil and does nothing after the tool
	// returns. It is safe for concurrent use.
	Update func(ToolUpdate)
}

// Tool is a capability the model can call. Built-in tools and extension tools implement
// it the same way, so extensions can replace built-ins.
type Tool interface {
	// Spec returns the declaration sent to the model. It must be stable across calls.
	Spec() ToolSpec
	// Concurrency returns the scheduling requirement for a call with already-validated
	// args. Tools that cannot tell should return ConcurrencyExclusive.
	Concurrency(args json.RawMessage, tc *ToolContext) Concurrency
	// Execute runs one call with already-validated args. ctx is cancelled on abort. A
	// returned error becomes an IsError result whose content is the error text; a panic is
	// recovered the same way.
	Execute(ctx context.Context, args json.RawMessage, tc *ToolContext) (ToolResult, error)
}

// ToolRegistry holds the tools available to an agent. Extensions receive it in Setup.
type ToolRegistry interface {
	// Add registers a tool; it fails if the name is taken.
	Add(t Tool) error
	// Replace registers a tool, overriding any tool with the same name (built-ins
	// included) while keeping its position.
	Replace(t Tool) error
	// Remove unregisters a tool and reports whether it existed.
	Remove(name string) bool
	// Get looks a tool up by name.
	Get(name string) (Tool, bool)
	// List returns the tools in registration order.
	List() []Tool
	// Specs returns the tool declarations in registration order.
	Specs() []ToolSpec
}

// FileStatus is the result of a FileTracker check.
type FileStatus string

// File statuses.
const (
	// FileUnchanged means the file matches what the agent last read or wrote.
	FileUnchanged FileStatus = "unchanged"
	// FileStale means the file changed on disk since the agent last read or wrote it.
	FileStale FileStatus = "stale"
	// FileNeverRead means the agent has not read or written this file in the session.
	FileNeverRead FileStatus = "never_read"
	// FileMissing means the file does not exist.
	FileMissing FileStatus = "missing"
)

// FileTracker records what the agent has seen of each file so writes to files that
// changed underneath it can be refused. Implementations are safe for concurrent use.
//
// Paths are real paths (symlinks resolved). Digest is the lowercase hex SHA-256 of the
// whole file content; it is recorded on every read and write the agent makes.
type FileTracker interface {
	// Record remembers the state of path after the agent read or wrote it.
	Record(path string, st FileStat, digest string)
	// Check compares the file on disk with the record. It stats the file and re-hashes it
	// only if size or modification time changed, so touch-only changes are not stale.
	// reason explains FileStale for the model.
	Check(ctx context.Context, env ExecEnv, path string) (status FileStatus, reason string, err error)
	// Forget drops the record for path.
	Forget(path string)
}
