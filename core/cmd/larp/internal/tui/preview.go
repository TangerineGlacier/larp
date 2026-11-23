package tui

import (
	"encoding/json"
	"fmt"
	"strings"
)

// previewLines caps a callPreview's lines; approvalPreviewLines caps what the dialog shows.
const (
	previewLines         = 40
	approvalPreviewLines = 12
)

// callPreview is what a tool call would do, for the person approving it: a one-line summary
// ("edit core/main.go (2 replacements)") and its content (the command, an edit's removed and
// added lines, the start of a written file). It only describes the call; whether to ask is the
// permission layer's decision.
type callPreview struct {
	Summary string
	Lines   []string
}

// previewCall describes a call to a built-in tool; any other tool shows its arguments.
func previewCall(tool string, args json.RawMessage) callPreview {
	switch tool {
	case "bash":
		var a struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(args, &a) == nil {
			return callPreview{Summary: "bash", Lines: capLines(lines(a.Command))}
		}
	case "write":
		var a struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if json.Unmarshal(args, &a) == nil {
			ls := lines(a.Content)
			return callPreview{Summary: fmt.Sprintf("write %s (%s)", a.Path, plural(len(ls), "line")), Lines: capLines(ls)}
		}
	case "edit":
		var a struct {
			Path  string `json:"path"`
			Edits []struct {
				OldText string `json:"oldText"`
				NewText string `json:"newText"`
			} `json:"edits"`
		}
		if json.Unmarshal(args, &a) == nil {
			var out []string
			for i, e := range a.Edits {
				if i > 0 {
					out = append(out, "")
				}
				for _, l := range lines(e.OldText) {
					out = append(out, "- "+l)
				}
				for _, l := range lines(e.NewText) {
					out = append(out, "+ "+l)
				}
			}
			return callPreview{Summary: fmt.Sprintf("edit %s (%s)", a.Path, plural(len(a.Edits), "replacement")), Lines: capLines(out)}
		}
	}
	return callPreview{Summary: tool, Lines: capLines(lines(string(args)))}
}

// lines splits text into lines without a trailing empty one.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}

func capLines(ls []string) []string {
	if len(ls) > previewLines {
		ls = append(ls[:previewLines:previewLines], fmt.Sprintf("… %d more lines", len(ls)-previewLines))
	}
	return ls
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
