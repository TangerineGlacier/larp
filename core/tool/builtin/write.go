package builtin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/tool"
)

const writeDescription = `Create a file, or replace an existing file's entire content.

- Parent directories are created as needed. The write is atomic: other programs never see a half-written file.
- To change part of a file, prefer edit.
- Overwriting an existing file requires that you read it first in this session. Writes to files that changed on disk since you read them are refused; read them again first.
- Files outside the working directory cannot be written.`

var writeSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "File to write, absolute or relative to the working directory."},
    "content": {"type": "string", "description": "The complete new content of the file."}
  },
  "required": ["path", "content"],
  "additionalProperties": false
}`)

type writeParams struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// WriteDetails is the write tool's Details payload.
type WriteDetails struct {
	Path    string `json:"path"`
	Bytes   int    `json:"bytes"`
	Lines   int    `json:"lines"`
	Created bool   `json:"created"`
	// Diff is a unified diff of an overwrite (empty for new files).
	Diff string `json:"diff,omitempty"`
}

// Write returns the write tool.
func Write(opts Options) contract.Tool {
	spec := contract.ToolSpec{Name: "write", Description: writeDescription, InputSchema: writeSchema}
	return tool.New(spec, func(ctx context.Context, p writeParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		return runWrite(ctx, p, tc, opts)
	}).WithConcurrency(func(p writeParams, tc *contract.ToolContext) contract.Concurrency {
		return keyedOnPath(tc, p.Path)
	})
}

// keyedOnPath serializes calls that touch the same real file.
func keyedOnPath(tc *contract.ToolContext, p string) contract.Concurrency {
	t, err := resolve(context.Background(), tc, p)
	if err != nil {
		return tool.Exclusive()
	}
	return tool.Keyed(t.real)
}

func runWrite(ctx context.Context, p writeParams, tc *contract.ToolContext, opts Options) (contract.ToolResult, error) {
	t, err := resolve(ctx, tc, p.Path)
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	if err := checkWritable(ctx, tc, t, opts.AllowWritesOutsideCWD); err != nil {
		return tool.Fail(err.Error()), nil
	}
	st, err := tc.Env.Stat(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot write %s: %v", t.show, err)), nil
	}
	created := st == nil
	if st != nil {
		if st.Type == contract.TypeDir {
			return tool.Fail(fmt.Sprintf("%s is a directory.", t.show)), nil
		}
		if msg := freshnessError(ctx, tc, t, opts.AllowBlindOverwrite); msg != "" {
			return tool.Fail(msg), nil
		}
	}
	data := []byte(p.Content)
	var previous []byte
	if st != nil && st.Size <= editMaxBytes {
		previous, _ = tc.Env.ReadFile(ctx, t.abs) // only for the diff; a failure just omits it
	}
	if err := tc.Env.WriteFile(ctx, t.abs, data, contract.WriteOptions{Atomic: true, MkdirAll: true}); err != nil {
		return tool.Fail(fmt.Sprintf("Cannot write %s: %v", t.show, err)), nil
	}
	if after, err := tc.Env.Stat(ctx, t.abs); err == nil && after != nil {
		recordFile(tc, t, after, execenv.DigestBytes(data))
	}
	lines := len(tool.SplitLines(p.Content))
	verb := "Wrote"
	if created {
		verb = "Created"
	}
	res := tool.Text(fmt.Sprintf("%s %s: %d bytes, %d lines.", verb, t.show, len(data), lines))
	details := WriteDetails{Path: t.show, Bytes: len(data), Lines: lines, Created: created}
	if previous != nil {
		details.Diff, _ = unifiedDiff(t.show, previous, data)
	}
	return tool.WithDetails(res, details), nil
}

// freshnessError returns a model-facing reason to refuse changing an existing file, or "".
func freshnessError(ctx context.Context, tc *contract.ToolContext, t target, allowUnread bool) string {
	if tc.Files == nil {
		return ""
	}
	status, reason, err := tc.Files.Check(ctx, tc.Env, t.real)
	if err != nil {
		return fmt.Sprintf("Cannot check %s for changes: %v", t.show, err)
	}
	switch status {
	case contract.FileStale:
		return reason
	case contract.FileNeverRead:
		if !allowUnread {
			return fmt.Sprintf("%s already exists and you have not read it in this session. Read it first, then overwrite or edit it.", t.show)
		}
	}
	return ""
}
