package builtin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/toolbin"
	"github.com/TangerineGlacier/larp/core/tool"
)

// Grep limits (pi's).
const (
	grepDefaultLimit = 100
	grepMaxLineRunes = 500
	grepBinarySniff  = 64 << 10 // like ripgrep: a NUL in the first buffer skips the file
)

// Backend selects how grep and find search.
type Backend string

// Search backends.
const (
	// BackendAuto uses ripgrep when the environment has it, or when a pinned release could be downloaded
	// for the local machine; otherwise the Go walker.
	BackendAuto Backend = ""
	// BackendRipgrep always uses ripgrep (grep).
	BackendRipgrep Backend = "rg"
	// BackendFd always uses fd (find).
	BackendFd Backend = "fd"
	// BackendGo always uses the built-in walker.
	BackendGo Backend = "go"
)

var grepDescription = fmt.Sprintf(`Search file contents for a pattern. Returns matching lines with file paths and line numbers. Respects .gitignore. Output is truncated to %d matches or %dKB (whichever is hit first). Long lines are truncated to %d chars.`,
	grepDefaultLimit, tool.DefaultMaxBytes/1024, grepMaxLineRunes)

var grepSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "minLength": 1, "description": "Search pattern (regex or literal string)"},
    "path": {"type": "string", "description": "Directory or file to search (default: current directory)"},
    "glob": {"type": "string", "description": "Filter files by glob pattern, relative to path, e.g. '*.ts', 'src/**/*.ts' or '**/*.spec.ts'. A pattern without '/' matches file names at any depth"},
    "ignoreCase": {"type": "boolean", "description": "Case-insensitive search (default: false)"},
    "literal": {"type": "boolean", "description": "Treat pattern as literal string instead of regex (default: false)"},
    "context": {"type": "integer", "minimum": 0, "description": "Number of lines to show before and after each match (default: 0)"},
    "limit": {"type": "integer", "minimum": 1, "description": "Maximum number of matches to return (default: 100)"}
  },
  "required": ["pattern"],
  "additionalProperties": false
}`)

type grepParams struct {
	Pattern    string `json:"pattern"`
	Path       string `json:"path"`
	Glob       string `json:"glob"`
	IgnoreCase bool   `json:"ignoreCase"`
	Literal    bool   `json:"literal"`
	Context    int    `json:"context"`
	Limit      int    `json:"limit"`
}

// GrepDetails is the grep tool's Details payload.
type GrepDetails struct {
	Matches int     `json:"matches"`
	Files   int     `json:"files"`
	Backend Backend `json:"backend"`
	// Truncated is true when the output was cut by the match limit or by the byte limit.
	Truncated bool `json:"truncated"`
	// MatchLimitReached is the limit when more matches existed than it allowed.
	MatchLimitReached int `json:"matchLimitReached,omitempty"`
	// BytesTruncated is true when the output hit the byte limit; LinesTruncated when a long line was cut.
	BytesTruncated bool `json:"bytesTruncated,omitempty"`
	LinesTruncated bool `json:"linesTruncated,omitempty"`
}

// grepLine is one output line: a match or a context line.
type grepLine struct {
	path    string // absolute
	line    int
	text    string
	isMatch bool
}

// grepCollector turns the stream of lines a backend finds into the tool's output lines, with pi's
// match limit: the last allowed match keeps its trailing context (a match inside that context is
// shown as context), and the limit only counts as reached once another match proves that there was one.
type grepCollector struct {
	limit, ctxN int
	lines       []grepLine
	matches     int
	limitHit    bool
	reached     bool
	lastFile    string
	trailingEnd int
}

// add takes the next line, in the order ripgrep reports them, and reports whether the search can stop.
func (c *grepCollector) add(path string, line int, text string, isMatch bool) (stop bool) {
	if !c.limitHit {
		c.lines = append(c.lines, grepLine{path: path, line: line, text: text, isMatch: isMatch})
		c.lastFile = path
		if isMatch {
			c.matches++
			if c.matches >= c.limit {
				c.limitHit, c.trailingEnd = true, line+c.ctxN
			}
		}
		return false
	}
	inWindow := path == c.lastFile && line <= c.trailingEnd
	if inWindow {
		c.lines = append(c.lines, grepLine{path: path, line: line, text: text})
	}
	if isMatch {
		c.reached = true // only another match proves that the limit cut results off
	}
	return c.reached && (!inWindow || line >= c.trailingEnd)
}

// Grep returns the grep tool using the automatic backend.
func Grep() contract.Tool { return GrepWith(BackendAuto) }

// GrepWith returns the grep tool with a fixed backend (for tests and constrained setups).
func GrepWith(backend Backend) contract.Tool {
	spec := contract.ToolSpec{Name: "grep", Description: grepDescription, InputSchema: grepSchema}
	return tool.New(spec, func(ctx context.Context, p grepParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		return runGrep(ctx, p, tc, backend)
	}).WithConcurrency(func(grepParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

func runGrep(ctx context.Context, p grepParams, tc *contract.ToolContext, backend Backend) (contract.ToolResult, error) {
	if p.Path == "" {
		p.Path = "."
	}
	if p.Limit <= 0 {
		p.Limit = grepDefaultLimit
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
		return tool.Fail(fmt.Sprintf("Path not found: %s", t.show)), nil
	}
	backend, rg := chooseBackend(ctx, tc, backend, toolbin.Ripgrep)
	col := &grepCollector{limit: p.Limit, ctxN: p.Context}
	if backend == BackendRipgrep {
		err = grepRipgrep(ctx, tc, rg, t.abs, st.Type == contract.TypeDir, p, col)
	} else {
		err = grepGo(ctx, tc, t.abs, st.Type == contract.TypeDir, p, col)
	}
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	return grepResult(tc, col, backend), nil
}

// chooseBackend resolves BackendAuto and returns the ripgrep path when it is used. Auto finds or
// downloads the binary (resolveBinary) and falls back to the Go walker; BackendRipgrep insists on it.
func chooseBackend(ctx context.Context, tc *contract.ToolContext, b Backend, t toolbin.Tool) (Backend, string) {
	if b == BackendGo {
		return BackendGo, ""
	}
	native := BackendRipgrep
	if t.Name == toolbin.Fd.Name {
		native = BackendFd
	}
	if bin, ok := resolveBinary(ctx, tc, t); ok {
		return native, bin
	}
	if b == native {
		return native, t.Name // let the exec fail with a clear error
	}
	return BackendGo, ""
}

// grepResult formats what the collector gathered as pi does: "path:line: text" for matches and
// "path-line- text" for context, long lines cut, the output cut at the byte limit, and notices in
// brackets at the end.
func grepResult(tc *contract.ToolContext, col *grepCollector, backend Backend) contract.ToolResult {
	d := GrepDetails{Backend: backend}
	if col.matches == 0 {
		return tool.WithDetails(tool.Text("No matches found"), d)
	}
	var out []string
	files := map[string]bool{}
	for _, l := range col.lines {
		files[l.path] = true
		// Only the line terminator goes: a lone CR inside a line is content, as in the read tool.
		text := strings.TrimSuffix(strings.TrimSuffix(l.text, "\n"), "\r")
		if cut, wasCut := tool.TruncateLine(text, grepMaxLineRunes); wasCut {
			text, d.LinesTruncated = cut+"... [truncated]", true
		}
		sep := "-"
		if l.isMatch {
			sep = ":"
			d.Matches++
		}
		out = append(out, fmt.Sprintf("%s%s%d%s %s", displayPath(tc.Env.CWD(), l.path), sep, l.line, sep, text))
	}
	d.Files = len(files)
	// The byte limit keeps the lines that fit, whole. (Line endings inside a line are content and stay as they are.)
	text, byteCut := joinWithinBytes(out, tool.DefaultMaxBytes)
	var notices []string
	if col.reached {
		notices = append(notices, fmt.Sprintf("%d matches limit reached. Use limit=%d for more, or refine pattern", col.limit, col.limit*2))
		d.MatchLimitReached, d.Truncated = col.limit, true
	}
	if byteCut {
		notices = append(notices, fmt.Sprintf("%s limit reached", formatSize(tool.DefaultMaxBytes)))
		d.BytesTruncated, d.Truncated = true, true
	}
	if d.LinesTruncated {
		notices = append(notices, fmt.Sprintf("Some lines truncated to %d chars. Use read tool to see full lines", grepMaxLineRunes))
	}
	if len(notices) > 0 {
		text += "\n\n[" + strings.Join(notices, ". ") + "]"
	}
	return tool.WithDetails(tool.Text(text), d)
}

// formatSize is pi's formatSize.
func formatSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%dB", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1fKB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
}

// --- ripgrep backend ---

type rgText struct {
	Text  *string `json:"text"`
	Bytes *string `json:"bytes"`
}

func (t rgText) String() string {
	switch {
	case t.Text != nil:
		return *t.Text
	case t.Bytes != nil:
		b, _ := base64.StdEncoding.DecodeString(*t.Bytes)
		return strings.ToValidUTF8(string(b), "\ufffd")
	}
	return ""
}

type rgEvent struct {
	Type string `json:"type"`
	Data struct {
		Path       rgText `json:"path"`
		Lines      rgText `json:"lines"`
		LineNumber int    `json:"line_number"`
	} `json:"data"`
}

func grepRipgrep(ctx context.Context, tc *contract.ToolContext, rg, target string, isDir bool, p grepParams, col *grepCollector) error {
	// --no-config: the tool's contract must not depend on ambient user config. --hidden searches dot files;
	// .git is excluded explicitly. --no-require-git honours .gitignore outside git repositories too, and
	// --sort path makes the order deterministic (it runs single threaded).
	args := []string{"--no-config", "--json", "--line-number", "--color=never", "--hidden", "--no-require-git", "--sort", "path", "--glob", "!.git"}
	if p.IgnoreCase {
		args = append(args, "--ignore-case")
	}
	if p.Literal {
		args = append(args, "--fixed-strings")
	}
	if p.Glob != "" {
		args = append(args, "--glob", normalizeGlob(p.Glob))
	}
	if p.Context > 0 {
		args = append(args, "--context", strconv.Itoa(p.Context))
	}
	// ripgrep roots --glob at its own working directory, so a directory search runs inside it and
	// searches ".". Its output paths are then relative to it.
	dir, searchArg := tc.Env.CWD(), target
	if isDir {
		dir, searchArg = target, "."
	}
	args = append(args, "--regexp", p.Pattern, "--", searchArg)

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		mu      sync.Mutex
		partial []byte
		stderr  bytes.Buffer
		stopped bool
	)
	handle := func(raw []byte) {
		var ev rgEvent
		if stopped || json.Unmarshal(raw, &ev) != nil || (ev.Type != "match" && ev.Type != "context") {
			return
		}
		path := ev.Data.Path.String()
		if path == "" || ev.Data.LineNumber == 0 {
			return
		}
		if isDir {
			path = filepath.Join(target, filepath.FromSlash(path))
		}
		if col.add(path, ev.Data.LineNumber, ev.Data.Lines.String(), ev.Type == "match") {
			stopped = true
			stop() // enough: stop ripgrep
		}
	}
	opts := contract.ExecOptions{
		Dir: dir,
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
	}
	res, err := tc.Env.Exec(runCtx, contract.ExecSpec{File: rg, Args: args}, opts)
	if err != nil {
		return fmt.Errorf("cannot run ripgrep: %w", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(partial) > 0 {
		handle(partial)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if res.ExitCode == 2 && !stopped && !res.Aborted && col.matches == 0 {
		return fmt.Errorf("grep failed: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

// normalizeGlob drops a leading "./" (also after a "!"), which ripgrep never matches, as pi does.
func normalizeGlob(g string) string {
	neg := strings.HasPrefix(g, "!")
	g = strings.TrimPrefix(g, "!")
	for strings.HasPrefix(g, "./") {
		g = strings.TrimPrefix(g, "./")
	}
	if neg {
		return "!" + g
	}
	return g
}

// --- Go backend ---

func grepGo(ctx context.Context, tc *contract.ToolContext, target string, isDir bool, p grepParams, col *grepCollector) error {
	expr := p.Pattern
	if p.Literal {
		expr = regexp.QuoteMeta(expr)
	}
	if p.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return fmt.Errorf("grep failed: invalid regular expression: %w", err)
	}
	var files []walkEntry
	if isDir {
		err = walkGlob(ctx, tc.Env, target, normalizeGlob(p.Glob), func(e walkEntry) bool {
			files = append(files, e)
			return true
		})
		if err != nil {
			return err
		}
	} else {
		files = []walkEntry{{abs: target}}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].abs < files[j].abs }) // ripgrep --sort path order
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		stop, err := grepFile(ctx, tc.Env, f.abs, re, p.Context, col)
		if err != nil {
			continue // unreadable files are skipped, like ripgrep
		}
		if stop {
			return nil
		}
	}
	return nil
}

// grepFile searches one file and feeds the collector the lines ripgrep would report: each match
// preceded by its context and followed by its trailing context. It reports whether the collector
// said the search can stop.
func grepFile(ctx context.Context, env contract.ExecEnv, path string, re *regexp.Regexp, contextN int, col *grepCollector) (bool, error) {
	f, err := env.OpenFile(ctx, path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, grepBinarySniff)
	if head, _ := br.Peek(grepBinarySniff); bytes.IndexByte(head, 0) >= 0 {
		return false, nil
	}
	var (
		before  []grepLine // up to contextN preceding lines
		after   int        // context lines still to report after a match
		lastOut int        // last line number reported
		lineNo  int
	)
	for {
		raw, err := br.ReadString('\n')
		if len(raw) == 0 && err != nil {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
		lineNo++
		if strings.IndexByte(raw, 0) >= 0 {
			return false, nil // binary content further in: stop, like ripgrep
		}
		text := strings.ToValidUTF8(raw, "\ufffd")
		if re.MatchString(strings.TrimRight(text, "\r\n")) {
			for _, b := range before {
				if b.line > lastOut && col.add(path, b.line, b.text, false) {
					return true, nil
				}
			}
			before = before[:0]
			if col.add(path, lineNo, text, true) {
				return true, nil
			}
			lastOut, after = lineNo, contextN
			continue
		}
		if after > 0 {
			if col.add(path, lineNo, text, false) {
				return true, nil
			}
			lastOut = lineNo
			after--
			continue
		}
		if contextN > 0 {
			before = append(before, grepLine{path: path, line: lineNo, text: text})
			if len(before) > contextN {
				before = before[1:]
			}
		}
	}
}

// globMatch applies a ripgrep-style glob: patterns without a slash match the file name at
// any depth; others match the path relative to the search root.
func globMatch(glob, rel string) bool {
	if strings.HasPrefix(glob, "!") { // an exclusion
		return !globMatch(strings.TrimPrefix(glob, "!"), rel)
	}
	if !strings.Contains(glob, "/") {
		glob = "**/" + glob
	}
	ok, _ := doublestar.Match(glob, rel)
	return ok
}
