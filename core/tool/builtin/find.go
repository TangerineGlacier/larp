package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

const findDefaultLimit = 1000

const findDescription = `Find files by glob pattern, e.g. "*.go", "**/*_test.go", "src/**/*.{ts,tsx}".

- A pattern without "/" matches file names at any depth; a pattern with "/" matches paths relative to path (default: the working directory).
- Files ignored by .gitignore or .ignore and hidden files are skipped. Directories are not listed (use ls).
- Results are sorted paths relative to the working directory. At most 1000 by default (limit).`

var findSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "minLength": 1, "description": "Glob pattern."},
    "path": {"type": "string", "description": "Directory to search. Default: the working directory."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 10000, "description": "Maximum number of results. Default 1000."}
  },
  "required": ["pattern"],
  "additionalProperties": false
}`)

type findParams struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Limit   int    `json:"limit"`
}

// FindDetails is the find tool's Details payload.
type FindDetails struct {
	Count     int     `json:"count"`
	Total     int     `json:"total"`
	Truncated bool    `json:"truncated"`
	Backend   Backend `json:"backend"`
}

// Find returns the find tool using the automatic backend.
func Find() contract.Tool { return FindWith(BackendAuto) }

// FindWith returns the find tool with a fixed backend.
func FindWith(backend Backend) contract.Tool {
	spec := contract.ToolSpec{Name: "find", Description: findDescription, InputSchema: findSchema}
	return tool.New(spec, func(ctx context.Context, p findParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		return runFind(ctx, p, tc, backend)
	}).WithConcurrency(func(findParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

func runFind(ctx context.Context, p findParams, tc *contract.ToolContext, backend Backend) (contract.ToolResult, error) {
	if p.Path == "" {
		p.Path = "."
	}
	if p.Limit <= 0 {
		p.Limit = findDefaultLimit
	}
	if !doublestar.ValidatePattern(p.Pattern) {
		return tool.Fail(fmt.Sprintf("Invalid glob pattern %q.", p.Pattern)), nil
	}
	t, err := resolve(ctx, tc, p.Path)
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	st, err := tc.Env.Stat(ctx, t.abs)
	switch {
	case err != nil:
		return tool.Fail(fmt.Sprintf("Cannot search %s: %v", t.show, err)), nil
	case st == nil:
		return tool.Fail(fmt.Sprintf("Directory not found: %s", t.show)), nil
	case st.Type != contract.TypeDir:
		return tool.Fail(fmt.Sprintf("%s is a file, not a directory.", t.show)), nil
	}
	backend, rg := chooseBackend(tc, backend)
	var files []string
	if backend == BackendRipgrep {
		files, err = listRipgrep(ctx, tc, rg, t.abs)
	} else {
		err = walk(ctx, tc.Env, t.abs, func(e walkEntry) bool { files = append(files, e.abs); return true })
	}
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	var shown []string
	for _, f := range files {
		if globMatch(p.Pattern, relTo(t.abs, f)) {
			shown = append(shown, displayPath(tc.Env.CWD(), f))
		}
	}
	sort.Strings(shown)
	d := FindDetails{Total: len(shown), Backend: backend}
	if len(shown) == 0 {
		return tool.WithDetails(tool.Text("No files found."), d), nil
	}
	if len(shown) > p.Limit {
		shown, d.Truncated = shown[:p.Limit], true
	}
	d.Count = len(shown)
	text := strings.Join(shown, "\n")
	if d.Truncated {
		text += fmt.Sprintf("\n[%d of %d files shown; narrow the pattern or path]", d.Count, d.Total)
	}
	return tool.WithDetails(tool.Text(text), d), nil
}

// listRipgrep lists the files ripgrep would search under dir (absolute paths).
func listRipgrep(ctx context.Context, tc *contract.ToolContext, rg, dir string) ([]string, error) {
	var (
		mu       sync.Mutex
		out, msg bytes.Buffer
	)
	args := []string{"--files", "--no-config", "--no-require-git", "--", dir}
	res, err := tc.Env.Exec(ctx, contract.ExecSpec{File: rg, Args: args}, contract.ExecOptions{
		Dir:      tc.Env.CWD(),
		OnStdout: func(b []byte) { mu.Lock(); out.Write(b); mu.Unlock() },
		OnStderr: func(b []byte) { mu.Lock(); msg.Write(b); mu.Unlock() },
	})
	if err != nil {
		return nil, fmt.Errorf("cannot run ripgrep: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	if res.ExitCode == 2 && out.Len() == 0 {
		return nil, fmt.Errorf("find failed: %s", strings.TrimSpace(msg.String()))
	}
	var files []string
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}
