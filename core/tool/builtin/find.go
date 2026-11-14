package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/internal/toolbin"
	"github.com/TangerineGlacier/larp/core/tool"
)

const findDefaultLimit = 1000

var findDescription = fmt.Sprintf(`Search for files by glob pattern. Returns matching file paths relative to the working directory; directories end with "/". Respects .gitignore. Output is truncated to %d results or %dKB (whichever is hit first).`,
	findDefaultLimit, tool.DefaultMaxBytes/1024)

var findSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "minLength": 1, "description": "Glob pattern to match files, e.g. '*.ts', '**/*.json', or 'src/**/*.spec.ts'"},
    "path": {"type": "string", "description": "Directory to search in (default: current directory)"},
    "limit": {"type": "integer", "minimum": 1, "description": "Maximum number of results (default: 1000)"}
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
	Count   int     `json:"count"`
	Backend Backend `json:"backend"`
	// Truncated is true when the output was cut by the result limit or by the byte limit.
	Truncated bool `json:"truncated"`
	// ResultLimitReached is the limit when more results existed than it allowed.
	ResultLimitReached int  `json:"resultLimitReached,omitempty"`
	BytesTruncated     bool `json:"bytesTruncated,omitempty"`
}

// Find returns the find tool using the automatic backend.
func Find() contract.Tool { return FindWith(BackendAuto) }

// FindWith returns the find tool with a fixed backend (BackendFd, BackendGo).
func FindWith(backend Backend) contract.Tool {
	spec := contract.ToolSpec{Name: "find", Description: findDescription, InputSchema: findSchema}
	return tool.New(spec, func(ctx context.Context, p findParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		return runFind(ctx, p, tc, backend)
	}).WithConcurrency(func(findParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

// findHit is one result: an absolute path and whether it is a directory.
type findHit struct {
	path  string
	isDir bool
}

func runFind(ctx context.Context, p findParams, tc *contract.ToolContext, backend Backend) (contract.ToolResult, error) {
	if p.Path == "" {
		p.Path = "."
	}
	limit := max(p.Limit, 1)
	if p.Limit == 0 {
		limit = findDefaultLimit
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
	pat := newFindPattern(p.Pattern, tc.Env)
	if err := pat.validate(); err != nil {
		return tool.Fail(fmt.Sprintf("Invalid glob pattern %q: %v", p.Pattern, err)), nil
	}
	backend, fd := chooseBackend(ctx, tc, backend, toolbin.Fd)
	var hits []findHit
	if backend == BackendFd {
		hits, err = listFd(ctx, tc, fd, t.abs, pat, limit+1)
	} else {
		hits, err = findGo(ctx, tc, t.abs, pat, limit+1)
	}
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	d := FindDetails{Backend: backend}
	if len(hits) == 0 {
		return tool.WithDetails(tool.Text("No files found matching pattern"), d), nil
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].path < hits[j].path })
	if len(hits) > limit { // one past the limit tells "exactly N" apart from "more than N"
		hits, d.ResultLimitReached, d.Truncated = hits[:limit], limit, true
	}
	lines := make([]string, len(hits))
	for i, h := range hits {
		lines[i] = displayPath(tc.Env.CWD(), h.path)
		if h.isDir {
			lines[i] += "/"
		}
	}
	text, byteCut := joinWithinBytes(lines, tool.DefaultMaxBytes)
	var notices []string
	if d.ResultLimitReached > 0 {
		notices = append(notices, fmt.Sprintf("%d results limit reached. Use limit=%d for more, or refine pattern", limit, limit*2))
	}
	if byteCut {
		notices = append(notices, fmt.Sprintf("%s limit reached", formatSize(tool.DefaultMaxBytes)))
		d.BytesTruncated, d.Truncated = true, true
	}
	if len(notices) > 0 {
		text += "\n\n[" + strings.Join(notices, ". ") + "]"
	}
	d.Count = len(hits)
	return tool.WithDetails(tool.Text(text), d), nil
}

// joinWithinBytes joins the lines that fit in maxBytes, whole, and reports whether some did not.
func joinWithinBytes(lines []string, maxBytes int) (string, bool) {
	kept, size := 0, 0
	for _, l := range lines {
		add := len(l)
		if kept > 0 {
			add++ // the newline before it
		}
		if size+add > maxBytes {
			break
		}
		size += add
		kept++
	}
	return strings.Join(lines[:kept], "\n"), kept < len(lines)
}

// findPattern is a glob prepared as pi prepares it for fd.
type findPattern struct {
	glob string // as passed to fd
	full bool   // matched against the whole path (it has a "/"), not the name
	abs  bool   // starts with "/": matched against the absolute path
	ci   bool   // smart case: no capital letter, so case does not matter
}

func newFindPattern(pattern string, env contract.ExecEnv) findPattern {
	// On Windows a backslash separates path parts, so a native pattern is normalized; elsewhere it stays an escape.
	if _, local := env.(*execenv.Local); local && runtime.GOOS == "windows" {
		pattern = strings.ReplaceAll(pattern, `\`, "/")
	}
	// fd's full paths never contain "/./", so a leading "./" would find nothing.
	for strings.HasPrefix(pattern, "./") {
		pattern = strings.TrimPrefix(pattern, "./")
	}
	fp := findPattern{glob: pattern, full: strings.Contains(pattern, "/"), abs: strings.HasPrefix(pattern, "/")}
	// In full-path mode fd matches the absolute path, so a relative pattern needs a leading "**/".
	if fp.full && !fp.abs && !strings.HasPrefix(pattern, "**/") && pattern != "**" {
		fp.glob = "**/" + pattern
	}
	fp.ci = pattern == strings.ToLower(pattern)
	return fp
}

func (f findPattern) validate() error {
	if !doublestar.ValidatePattern(f.matcher()) {
		return fmt.Errorf("malformed pattern")
	}
	return nil
}

// matcher is the glob as the Go matcher takes it. fd's "dir/**" does not match "dir" itself and
// doublestar's does, so a trailing "/**" becomes "/**/*" (as pi does for minimatch).
func (f findPattern) matcher() string {
	g := f.glob
	if strings.HasSuffix(g, "/**") {
		g += "/*"
	}
	if f.ci {
		g = strings.ToLower(g)
	}
	return g
}

// match reports whether a result matches, as fd would: the name for a pattern without "/", the
// absolute path for one with.
func (f findPattern) match(abs, name string) bool {
	target := name
	if f.full {
		target = filepath.ToSlash(abs)
		if !f.abs {
			target = strings.TrimPrefix(target, "/")
		}
	}
	if f.ci {
		target = strings.ToLower(target)
	}
	ok, _ := doublestar.Match(f.matcher(), target)
	return ok
}

// listFd runs fd as pi does and returns up to max results (absolute paths; directories carry no mark).
func listFd(ctx context.Context, tc *contract.ToolContext, fd, dir string, pat findPattern, max int) ([]findHit, error) {
	args := []string{"--color=never", "--hidden", "--exclude", ".git"}
	// fd ignores .gitignore outside git repositories unless told otherwise; inside one its own git-aware
	// behaviour keeps parent ignore rules from crossing nested repository boundaries.
	if top, _ := repoRoot(ctx, tc.Env, dir); top == "" {
		args = append(args, "--no-require-git")
	}
	args = append(args, "--glob", "--max-results", strconv.Itoa(max))
	if pat.full {
		args = append(args, "--full-path")
	}
	args = append(args, "--", pat.glob, dir)

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		mu      sync.Mutex
		partial []byte
		stderr  bytes.Buffer
		hits    []findHit
	)
	handle := func(raw []byte) {
		line := strings.TrimRight(string(raw), "\r")
		if line == "" {
			return
		}
		isDir := strings.HasSuffix(line, "/") || strings.HasSuffix(line, string(filepath.Separator))
		hits = append(hits, findHit{path: filepath.Clean(line), isDir: isDir})
	}
	res, err := tc.Env.Exec(runCtx, contract.ExecSpec{File: fd, Args: args}, contract.ExecOptions{
		Dir: tc.Env.CWD(),
		OnStdout: func(b []byte) {
			mu.Lock()
			defer mu.Unlock()
			partial = append(partial, b...)
			for {
				i := bytes.IndexByte(partial, '\n')
				if i < 0 {
					return
				}
				handle(partial[:i])
				partial = partial[i+1:]
			}
		},
		OnStderr: func(b []byte) { mu.Lock(); stderr.Write(b); mu.Unlock() },
	})
	if err != nil {
		return nil, fmt.Errorf("cannot run fd: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	if len(partial) > 0 {
		handle(partial)
	}
	if res.ExitCode != 0 && len(hits) == 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = fmt.Sprintf("fd exited with code %d", res.ExitCode)
		}
		return nil, fmt.Errorf("find failed: %s", msg)
	}
	return hits, nil
}

// findGo is the Go backend: the same results as fd gives for the same pattern.
func findGo(ctx context.Context, tc *contract.ToolContext, dir string, pat findPattern, max int) ([]findHit, error) {
	var hits []findHit
	err := walkAll(ctx, tc.Env, dir, func(e walkEntry) bool {
		if pat.match(e.abs, filepath.Base(e.abs)) {
			hits = append(hits, findHit{path: e.abs, isDir: e.isDir})
		}
		return len(hits) < max
	})
	return hits, err
}
