package contract

import (
	"encoding/json"
	"fmt"
	"strings"
)

// This file holds pi's coding-agent message roles (packages/coding-agent/src/core/messages.ts):
// messages that live in the conversation and the session but are not something a model
// provider understands. The engine converts them to user messages before a request
// (LLMMessages), exactly as pi's convertToLlm does, so a provider only ever sees the user,
// assistant, toolResult and system roles.

// Roles of the coding-agent messages.
const (
	// RoleCompactionSummary is the summary that replaces compacted messages.
	RoleCompactionSummary Role = "compactionSummary"
	// RoleBranchSummary is the summary of a branch the conversation came back from.
	RoleBranchSummary Role = "branchSummary"
	// RoleBashExecution is a command the user ran themselves.
	RoleBashExecution Role = "bashExecution"
	// RoleCustom is a message an extension injected.
	RoleCustom Role = "custom"
)

// CompactionSummaryMessage replaces the messages a compaction dropped from the in-context
// view. The full history stays in the session.
type CompactionSummaryMessage struct {
	// ID is a larp extra (pi messages carry none); compaction_end names the summary by it.
	ID string `json:"id,omitempty"`
	// Summary is the summary text, without the framing LLMMessages adds.
	Summary string `json:"summary"`
	// TokensBefore is the size of the context before the compaction, in estimated tokens.
	TokensBefore int `json:"tokensBefore"`
	// Timestamp is Unix time in milliseconds.
	Timestamp int64 `json:"timestamp"`
}

// BranchSummaryMessage summarizes a branch of the session tree that the conversation came
// back from.
type BranchSummaryMessage struct {
	ID      string `json:"id,omitempty"`
	Summary string `json:"summary"`
	// FromID is the session entry the branch left from; nil is written as null.
	FromID    *string `json:"fromId"`
	Timestamp int64   `json:"timestamp"`
}

// BashExecutionMessage records a command the user ran with the "!" command (RPC "bash").
type BashExecutionMessage struct {
	ID      string `json:"id,omitempty"`
	Command string `json:"command"`
	Output  string `json:"output"`
	// ExitCode is nil when the command did not finish.
	ExitCode  *int `json:"exitCode,omitempty"`
	Cancelled bool `json:"cancelled"`
	Truncated bool `json:"truncated"`
	// FullOutputPath names the file holding the whole output when Truncated.
	FullOutputPath string `json:"fullOutputPath,omitempty"`
	// ExcludeFromContext keeps the command out of what the model sees (the "!!" prefix).
	ExcludeFromContext bool  `json:"excludeFromContext,omitempty"`
	Timestamp          int64 `json:"timestamp"`
}

// CustomMessage is a message injected by an extension. Display says whether UIs show it;
// Details is data for UIs and is never sent to the model.
type CustomMessage struct {
	ID         string `json:"id,omitempty"`
	CustomType string `json:"customType"`
	// Content holds text and image blocks. JSON may also give a plain string.
	Content Blocks          `json:"content"`
	Display bool            `json:"display"`
	Details json.RawMessage `json:"details,omitempty"`
	// Timestamp is Unix time in milliseconds.
	Timestamp int64 `json:"timestamp"`
}

// Role implements Message.
func (*CompactionSummaryMessage) Role() Role { return RoleCompactionSummary }

// Role implements Message.
func (*BranchSummaryMessage) Role() Role { return RoleBranchSummary }

// Role implements Message.
func (*BashExecutionMessage) Role() Role { return RoleBashExecution }

// Role implements Message.
func (*CustomMessage) Role() Role { return RoleCustom }

// MessageID implements Message.
func (m *CompactionSummaryMessage) MessageID() string { return m.ID }

// MessageID implements Message.
func (m *BranchSummaryMessage) MessageID() string { return m.ID }

// MessageID implements Message.
func (m *BashExecutionMessage) MessageID() string { return m.ID }

// MessageID implements Message.
func (m *CustomMessage) MessageID() string { return m.ID }

func (*CompactionSummaryMessage) isMessage() {}
func (*BranchSummaryMessage) isMessage()     {}
func (*BashExecutionMessage) isMessage()     {}
func (*CustomMessage) isMessage()            {}

// MarshalJSON adds the "role" discriminator.
func (m CompactionSummaryMessage) MarshalJSON() ([]byte, error) {
	type plain CompactionSummaryMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleCompactionSummary, plain(m)})
}

// MarshalJSON adds the "role" discriminator.
func (m BranchSummaryMessage) MarshalJSON() ([]byte, error) {
	type plain BranchSummaryMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleBranchSummary, plain(m)})
}

// MarshalJSON adds the "role" discriminator.
func (m BashExecutionMessage) MarshalJSON() ([]byte, error) {
	type plain BashExecutionMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleBashExecution, plain(m)})
}

// MarshalJSON adds the "role" discriminator.
func (m CustomMessage) MarshalJSON() ([]byte, error) {
	type plain CustomMessage
	return json.Marshal(struct {
		Role Role `json:"role"`
		plain
	}{RoleCustom, plain(m)})
}

// UnmarshalJSON decodes the message and checks its content block kinds.
func (m *CustomMessage) UnmarshalJSON(data []byte) error {
	type plain CustomMessage
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if err := allowBlocks(p.Content, RoleCustom, BlockText, BlockImage); err != nil {
		return err
	}
	*m = CustomMessage(p)
	return nil
}

// Framing that LLMMessages puts around summaries. The wording is pi's.
const (
	// CompactionSummaryPrefix opens a compaction summary in the model's context.
	CompactionSummaryPrefix = "The conversation history before this point was compacted into the following summary:\n\n<summary>\n"
	// CompactionSummarySuffix closes it.
	CompactionSummarySuffix = "\n</summary>"
	// BranchSummaryPrefix opens a branch summary in the model's context.
	BranchSummaryPrefix = "The following is a summary of a branch that this conversation came back from:\n\n<summary>\n"
	// BranchSummarySuffix closes it.
	BranchSummarySuffix = "</summary>"
)

// Text returns the summary as the model sees it, with pi's framing.
func (m *CompactionSummaryMessage) Text() string {
	return CompactionSummaryPrefix + m.Summary + CompactionSummarySuffix
}

// Text returns the summary as the model sees it, with pi's framing.
func (m *BranchSummaryMessage) Text() string {
	return BranchSummaryPrefix + m.Summary + BranchSummarySuffix
}

// Text returns the command as the model sees it (pi's bashExecutionToText).
func (m *BashExecutionMessage) Text() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Ran `%s`\n", m.Command)
	if m.Output != "" {
		sb.WriteString("```\n" + m.Output + "\n```")
	} else {
		sb.WriteString("(no output)")
	}
	switch {
	case m.Cancelled:
		sb.WriteString("\n\n(command cancelled)")
	case m.ExitCode != nil && *m.ExitCode != 0:
		fmt.Fprintf(&sb, "\n\nCommand exited with code %d", *m.ExitCode)
	}
	if m.Truncated && m.FullOutputPath != "" {
		fmt.Fprintf(&sb, "\n\n[Output truncated. Full output: %s]", m.FullOutputPath)
	}
	return sb.String()
}

// LLMMessage converts one message to what a provider understands, as pi's convertToLlm does:
// the coding-agent roles become user messages, and the standard roles are returned as they
// are. It returns nil for a message that is not sent to the model (a bash execution with
// ExcludeFromContext).
func LLMMessage(m Message) Message {
	asUser := func(id string, ts int64, blocks Blocks) Message {
		return &UserMessage{ID: id, Timestamp: ts, Content: blocks}
	}
	text := func(s string) Blocks { return Blocks{&TextBlock{Text: s}} }
	switch m := m.(type) {
	case *BashExecutionMessage:
		if m.ExcludeFromContext {
			return nil
		}
		return asUser(m.ID, m.Timestamp, text(m.Text()))
	case *CustomMessage:
		return asUser(m.ID, m.Timestamp, m.Content)
	case *BranchSummaryMessage:
		return asUser(m.ID, m.Timestamp, text(m.Text()))
	case *CompactionSummaryMessage:
		return asUser(m.ID, m.Timestamp, text(m.Text()))
	default:
		return m
	}
}

// LLMMessages converts msgs with LLMMessage, dropping the messages that are not sent.
func LLMMessages(msgs Messages) Messages {
	out := make(Messages, 0, len(msgs))
	for _, m := range msgs {
		if c := LLMMessage(m); c != nil {
			out = append(out, c)
		}
	}
	return out
}
