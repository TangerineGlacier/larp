// Package export writes a conversation as Markdown, for /export (TUI-030): something to read, or
// to paste into an issue or a pull request, rather than the session's JSONL.
package export

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Header describes the session at the top of the file.
type Header struct {
	Title     string // the session's name, or its first words
	SessionID string
	Model     string // "provider/id"
	CWD       string
	Time      time.Time // when the export was made
}

// MaxOutputLines is how many lines of a tool result or command output are kept; the rest is cut
// with a note.
const MaxOutputLines = 200

// Markdown renders msgs (the conversation as the model sees it, a compaction's summary in place
// of what it replaced) under h. Images become a placeholder line; nothing is read from outside
// msgs.
func Markdown(h Header, msgs contract.Messages) string {
	var b strings.Builder
	title := h.Title
	if title == "" {
		title = "larp session"
	}
	fmt.Fprintf(&b, "# %s\n\n", oneLine(title))
	meta := []string{}
	if h.SessionID != "" {
		meta = append(meta, "Session `"+h.SessionID+"`")
	}
	if h.Model != "" {
		meta = append(meta, "model `"+h.Model+"`")
	}
	if h.CWD != "" {
		meta = append(meta, "in `"+h.CWD+"`")
	}
	if !h.Time.IsZero() {
		meta = append(meta, "exported "+h.Time.Format("2006-01-02 15:04"))
	}
	if len(meta) > 0 {
		b.WriteString(strings.Join(meta, " · ") + "\n")
	}

	calls := map[string]*contract.ToolCallBlock{} // tool call ID → its call, for a result's diff
	var total contract.Usage
	var cost float64
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case *contract.UserMessage:
			b.WriteString("\n## You\n\n")
			writeBlocks(&b, msg.Content)
		case *contract.AssistantMessage:
			b.WriteString("\n## larp\n\n")
			for _, blk := range msg.Content {
				switch blk := blk.(type) {
				case *contract.ThinkingBlock:
					if blk.Redacted || strings.TrimSpace(blk.Thinking) == "" {
						continue
					}
					fmt.Fprintf(&b, "<details><summary>Thinking</summary>\n\n%s\n\n</details>\n\n", strings.TrimSpace(blk.Thinking))
				case *contract.ToolCallBlock:
					calls[blk.ID] = blk
					writeCall(&b, blk)
				default:
					writeBlocks(&b, contract.Blocks{blk})
				}
			}
			if msg.ErrorMessage != "" {
				fmt.Fprintf(&b, "> **Error:** %s\n\n", oneLine(msg.ErrorMessage))
			}
			if u := msg.Usage; u != nil {
				total.InputTokens += u.InputTokens
				total.OutputTokens += u.OutputTokens
				total.CacheReadTokens += u.CacheReadTokens
				total.CacheWriteTokens += u.CacheWriteTokens
				if u.Cost != nil {
					cost += u.Cost.Total
				}
			}
		case *contract.ToolResultMessage:
			writeResult(&b, msg, calls[msg.ToolCallID])
		case *contract.BashExecutionMessage:
			writeBash(&b, msg)
		case *contract.CompactionSummaryMessage:
			fmt.Fprintf(&b, "\n## Earlier conversation (compacted from %d tokens)\n\n%s\n", msg.TokensBefore, strings.TrimSpace(msg.Summary))
		case *contract.BranchSummaryMessage:
			fmt.Fprintf(&b, "\n## Branch summary\n\n%s\n", strings.TrimSpace(msg.Summary))
		case *contract.CustomMessage:
			if msg.Display {
				fmt.Fprintf(&b, "\n## %s\n\n", oneLine(msg.CustomType))
				writeBlocks(&b, msg.Content)
			}
		}
	}
	if total.InputTokens+total.OutputTokens > 0 {
		fmt.Fprintf(&b, "\n---\n\nUsage: %d in / %d out tokens (cache: %d read, %d written)",
			total.InputTokens, total.OutputTokens, total.CacheReadTokens, total.CacheWriteTokens)
		if cost > 0 {
			fmt.Fprintf(&b, " · $%.4f", cost)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeBlocks(b *strings.Builder, blocks contract.Blocks) {
	for _, blk := range blocks {
		switch blk := blk.(type) {
		case *contract.TextBlock:
			if t := strings.TrimSpace(blk.Text); t != "" {
				b.WriteString(t + "\n\n")
			}
		case *contract.ImageBlock:
			fmt.Fprintf(b, "*[image: %s]*\n\n", blk.MimeType)
		}
	}
}

// writeCall writes a tool call: a shell command as one, other arguments as JSON.
func writeCall(b *strings.Builder, c *contract.ToolCallBlock) {
	var args map[string]any
	_ = json.Unmarshal(c.Args, &args)
	if cmd, ok := args["command"].(string); ok && (c.Name == "bash" || c.Name == "bg_start") {
		fmt.Fprintf(b, "**%s**\n\n%s\n\n", c.Name, fenced("sh", cmd))
		return
	}
	if c.Name == "write" {
		delete(args, "content") // shown as the result's diff
	}
	pretty, err := json.MarshalIndent(args, "", "  ")
	if err != nil || len(args) == 0 {
		fmt.Fprintf(b, "**%s**\n\n", c.Name)
		return
	}
	fmt.Fprintf(b, "**%s**\n\n%s\n\n", c.Name, fenced("json", string(pretty)))
}

// writeResult writes a tool result: an edit's or write's diff when it has one, else its text.
func writeResult(b *strings.Builder, r *contract.ToolResultMessage, call *contract.ToolCallBlock) {
	label := "Result"
	if r.IsError {
		label = "Error"
	}
	if d := diffOf(r, call); d != "" {
		fmt.Fprintf(b, "%s of %s:\n\n%s\n\n", label, r.ToolName, fenced("diff", d))
		return
	}
	text := strings.TrimRight(r.Content.Text(), "\n")
	for _, blk := range r.Content {
		if img, ok := blk.(*contract.ImageBlock); ok {
			text += fmt.Sprintf("\n[image: %s]", img.MimeType)
		}
	}
	if strings.TrimSpace(text) == "" {
		fmt.Fprintf(b, "%s of %s: (empty)\n\n", label, r.ToolName)
		return
	}
	fmt.Fprintf(b, "%s of %s:\n\n%s\n\n", label, r.ToolName, fenced("", cut(text)))
}

// diffOf returns an edit's or write's unified diff from its details, or a new file's content as
// added lines.
func diffOf(r *contract.ToolResultMessage, call *contract.ToolCallBlock) string {
	if r.ToolName != "edit" && r.ToolName != "write" {
		return ""
	}
	var d struct {
		Diff    string `json:"diff"`
		Created bool   `json:"created"`
	}
	_ = json.Unmarshal(r.Details, &d)
	if d.Diff != "" {
		return cut(strings.TrimRight(d.Diff, "\n"))
	}
	if r.ToolName == "write" && d.Created && call != nil {
		var a struct {
			Content string `json:"content"`
		}
		if json.Unmarshal(call.Args, &a) == nil && a.Content != "" {
			lines := strings.Split(strings.TrimRight(strings.ReplaceAll(a.Content, "\r\n", "\n"), "\n"), "\n")
			for i := range lines {
				lines[i] = "+" + lines[i]
			}
			return cut(strings.Join(lines, "\n"))
		}
	}
	return ""
}

func writeBash(b *strings.Builder, m *contract.BashExecutionMessage) {
	b.WriteString("\n## You ran\n\n")
	b.WriteString(fenced("sh", "$ "+m.Command) + "\n\n")
	if out := strings.TrimRight(m.Output, "\n"); out != "" {
		b.WriteString(fenced("", cut(out)) + "\n\n")
	}
	var notes []string
	switch {
	case m.Cancelled:
		notes = append(notes, "cancelled")
	case m.ExitCode != nil:
		notes = append(notes, fmt.Sprintf("exit code %d", *m.ExitCode))
	}
	if m.Truncated {
		notes = append(notes, "output truncated")
	}
	if m.ExcludeFromContext {
		notes = append(notes, "not shown to the model")
	}
	if len(notes) > 0 {
		fmt.Fprintf(b, "*%s*\n\n", strings.Join(notes, " · "))
	}
}

// cut keeps the first MaxOutputLines lines of s, with a note of how many were left out.
func cut(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= MaxOutputLines {
		return s
	}
	return strings.Join(lines[:MaxOutputLines], "\n") + fmt.Sprintf("\n… %d more lines", len(lines)-MaxOutputLines)
}

// fenced wraps s in a code fence longer than any run of backticks inside it.
func fenced(lang, s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + lang + "\n" + s + "\n" + fence
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
