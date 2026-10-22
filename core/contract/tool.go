package contract

import "encoding/json"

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
