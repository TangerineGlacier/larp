package export

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func TestMarkdown(t *testing.T) {
	zero := 0
	long := strings.Repeat("line\n", MaxOutputLines+50)
	msgs := contract.Messages{
		&contract.CompactionSummaryMessage{Summary: "We fixed the parser.", TokensBefore: 12000},
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "fix calc.go"}, &contract.ImageBlock{MimeType: "image/png", Data: "SECRETDATA"}}},
		&contract.AssistantMessage{
			Content: contract.Blocks{
				&contract.ThinkingBlock{Thinking: "Add subtracts."},
				&contract.TextBlock{Text: "Fixing it:\n```go\nreturn a + b\n```"},
				&contract.ToolCallBlock{ID: "1", Name: "bash", Args: json.RawMessage(`{"command":"go test ./..."}`)},
				&contract.ToolCallBlock{ID: "2", Name: "edit", Args: json.RawMessage(`{"path":"calc.go","oldText":"a - b","newText":"a + b"}`)},
				&contract.ToolCallBlock{ID: "3", Name: "write", Args: json.RawMessage(`{"path":"new.txt","content":"hello\nworld\n"}`)},
			},
			Usage: &contract.Usage{InputTokens: 1000, OutputTokens: 50, Cost: &contract.Cost{Total: 0.0123}},
		},
		&contract.ToolResultMessage{ToolCallID: "1", ToolName: "bash", Content: contract.Blocks{&contract.TextBlock{Text: long}}},
		&contract.ToolResultMessage{
			ToolCallID: "2", ToolName: "edit", Content: contract.Blocks{&contract.TextBlock{Text: "Edited"}},
			Details: json.RawMessage(`{"diff":"--- a/calc.go\n+++ b/calc.go\n@@ -1 +1 @@\n-\treturn a - b\n+\treturn a + b\n"}`),
		},
		&contract.ToolResultMessage{
			ToolCallID: "3", ToolName: "write", Content: contract.Blocks{&contract.TextBlock{Text: "Wrote"}},
			Details: json.RawMessage(`{"created":true}`),
		},
		&contract.ToolResultMessage{ToolCallID: "4", ToolName: "read", IsError: true, Content: contract.Blocks{&contract.TextBlock{Text: "no such file"}}},
		&contract.BashExecutionMessage{Command: "git status", Output: "clean", ExitCode: &zero, ExcludeFromContext: true},
	}
	got := Markdown(Header{Title: "bug  hunt", SessionID: "abc", Model: "mock/m", CWD: "/repo", Time: time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)}, msgs)
	for _, want := range []string{
		"# bug hunt\n", "Session `abc` · model `mock/m` · in `/repo` · exported 2026-11-26 09:30",
		"## Earlier conversation (compacted from 12000 tokens)\n\nWe fixed the parser.",
		"## You\n\nfix calc.go", "*[image: image/png]*",
		"<details><summary>Thinking</summary>\n\nAdd subtracts.",
		"**bash**\n\n```sh\ngo test ./...\n```",
		"… 50 more lines",
		"Result of edit:\n\n```diff\n--- a/calc.go", "+\treturn a + b",
		"Result of write:\n\n```diff\n+hello\n+world\n```",
		"Error of read:\n\n```\nno such file\n```",
		"## You ran\n\n```sh\n$ git status\n```\n\n```\nclean\n```\n\n*exit code 0 · not shown to the model*",
		"Usage: 1000 in / 50 out tokens (cache: 0 read, 0 written) · $0.0123",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "SECRETDATA") {
		t.Error("image data was written")
	}
	if strings.Contains(got, `"content"`) {
		t.Error("a write's content was repeated in its arguments")
	}
}

func TestFenced(t *testing.T) {
	if got := fenced("", "a ``` b"); !strings.HasPrefix(got, "````\n") || !strings.HasSuffix(got, "\n````") {
		t.Errorf("fence %q", got)
	}
	if got := fenced("go", "x"); got != "```go\nx\n```" {
		t.Errorf("fence %q", got)
	}
}
