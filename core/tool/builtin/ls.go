package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

const lsMaxEntries = 500

const lsDescription = `List a directory: subdirectories first (marked with a trailing /), then files with their sizes. Symlinks are marked with @.

- Hidden entries (starting with .) are omitted unless all is true.
- At most 500 entries are shown.
- Use find to search recursively.`

var lsSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Directory to list. Default: the working directory."},
    "all": {"type": "boolean", "description": "Include hidden entries. Default false."}
  },
  "additionalProperties": false
}`)

type lsParams struct {
	Path string `json:"path"`
	All  bool   `json:"all"`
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
	// Total counts entries after filtering, including those beyond the cap.
	Total int `json:"total"`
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
		return tool.Fail(fmt.Sprintf("Directory not found: %s", t.show)), nil
	case st.Type != contract.TypeDir:
		return tool.Fail(fmt.Sprintf("%s is a file, not a directory. Use read to view it.", t.show)), nil
	}
	entries, err := tc.Env.ReadDir(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot list %s: %v", t.show, err)), nil
	}
	var kept []LsEntry
	for _, e := range entries {
		if !p.All && strings.HasPrefix(e.Name, ".") {
			continue
		}
		kept = append(kept, LsEntry{Name: e.Name, Type: e.Type, Size: e.Size})
	}
	sort.SliceStable(kept, func(i, j int) bool {
		di, dj := kept[i].Type == contract.TypeDir, kept[j].Type == contract.TypeDir
		if di != dj {
			return di
		}
		li, lj := strings.ToLower(kept[i].Name), strings.ToLower(kept[j].Name)
		if li != lj {
			return li < lj
		}
		return kept[i].Name < kept[j].Name
	})
	details := LsDetails{Path: t.show, Total: len(kept), Entries: []LsEntry{}}
	if len(kept) == 0 {
		return tool.WithDetails(tool.Text(fmt.Sprintf("(%s is empty)", t.show)), details), nil
	}
	shown := kept[:min(len(kept), lsMaxEntries)]
	details.Entries = shown
	var sb strings.Builder
	for _, e := range shown {
		switch e.Type {
		case contract.TypeDir:
			sb.WriteString(e.Name + "/\n")
		case contract.TypeSymlink:
			sb.WriteString(e.Name + "@\n")
		case contract.TypeFile:
			fmt.Fprintf(&sb, "%s  %s\n", e.Name, humanSize(e.Size))
		default:
			sb.WriteString(e.Name + "\n")
		}
	}
	if extra := len(kept) - len(shown); extra > 0 {
		fmt.Fprintf(&sb, "[%d more entries not shown]\n", extra)
	}
	return tool.WithDetails(tool.Text(strings.TrimSuffix(sb.String(), "\n")), details), nil
}

// humanSize formats a byte count, e.g. 0 B, 999 B, 1.5 KB, 12.0 MB.
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
}
