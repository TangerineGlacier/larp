package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

const lsMaxEntries = 500

var lsDescription = fmt.Sprintf(`List directory contents. Returns entries sorted alphabetically, with '/' suffix for directories. Includes dotfiles. Output is truncated to %d entries or %dKB (whichever is hit first).`,
	lsMaxEntries, tool.DefaultMaxBytes/1024)

var lsSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Directory to list (default: current directory)"},
    "limit": {"type": "integer", "minimum": 1, "description": "Maximum number of entries to return (default: 500)"}
  },
  "additionalProperties": false
}`)

type lsParams struct {
	Path  string `json:"path"`
	Limit int    `json:"limit"`
}

// LsEntry is one entry in LsDetails.
type LsEntry struct {
	Name string            `json:"name"`
	Type contract.FileType `json:"type"`
	Size int64             `json:"size,omitempty"`
}

// LsDetails is the ls tool's Details payload.
type LsDetails struct {
	Path    string    `json:"path"`
	Entries []LsEntry `json:"entries"`
	// Total counts every entry of the directory, including those beyond the limit.
	Total int `json:"total"`
	// EntryLimitReached is the limit when the directory had more entries than it allowed.
	EntryLimitReached int  `json:"entryLimitReached,omitempty"`
	BytesTruncated    bool `json:"bytesTruncated,omitempty"`
}

// Ls returns the ls tool.
func Ls() contract.Tool {
	spec := contract.ToolSpec{Name: "ls", Description: lsDescription, InputSchema: lsSchema}
	return tool.New(spec, runLs).
		WithConcurrency(func(lsParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

func runLs(ctx context.Context, p lsParams, tc *contract.ToolContext) (contract.ToolResult, error) {
	if p.Path == "" {
		p.Path = "."
	}
	limit := lsMaxEntries
	if p.Limit > 0 {
		limit = p.Limit
	}
	t, err := resolve(ctx, tc, p.Path)
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	st, err := tc.Env.Stat(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot list %s: %v", t.show, err)), nil
	}
	switch {
	case st == nil:
		return tool.Fail(fmt.Sprintf("Path not found: %s", t.show)), nil
	case st.Type != contract.TypeDir:
		return tool.Fail(fmt.Sprintf("Not a directory: %s (use read to view a file)", t.show)), nil
	}
	entries, err := tc.Env.ReadDir(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read directory: %v", err)), nil
	}
	// Alphabetical and case-insensitive, files and directories mixed, as pi lists them.
	sort.SliceStable(entries, func(i, j int) bool {
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	details := LsDetails{Path: t.show, Total: len(entries), Entries: []LsEntry{}}
	var lines []string
	for _, e := range entries {
		if len(lines) >= limit {
			details.EntryLimitReached = limit
			break
		}
		isDir := e.Type == contract.TypeDir
		if e.Type == contract.TypeSymlink { // a link to a directory counts as one; a broken link is skipped
			target, err := tc.Env.Stat(ctx, filepath.Join(t.abs, e.Name))
			if err != nil || target == nil {
				continue
			}
			isDir = target.Type == contract.TypeDir
		}
		name := e.Name
		if isDir {
			name += "/"
		}
		lines = append(lines, name)
		details.Entries = append(details.Entries, LsEntry{Name: e.Name, Type: e.Type, Size: e.Size})
	}
	if len(lines) == 0 {
		return tool.WithDetails(tool.Text("(empty directory)"), details), nil
	}
	text, byteCut := joinWithinBytes(lines, tool.DefaultMaxBytes)
	var notices []string
	if details.EntryLimitReached > 0 {
		notices = append(notices, fmt.Sprintf("%d entries limit reached. Use limit=%d for more", limit, limit*2))
	}
	if byteCut {
		notices = append(notices, fmt.Sprintf("%s limit reached", formatSize(tool.DefaultMaxBytes)))
		details.BytesTruncated = true
	}
	if len(notices) > 0 {
		text += "\n\n[" + strings.Join(notices, ". ") + "]"
	}
	return tool.WithDetails(tool.Text(text), details), nil
}
