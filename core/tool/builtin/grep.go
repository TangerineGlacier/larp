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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// Grep limits.
const (
	grepDefaultLimit = 100
	grepMaxLineRunes = 500
	grepBinarySniff  = 64 << 10 // like ripgrep: a NUL in the first buffer skips the file
)

// Backend selects how grep and find search.
type Backend string

// Search backends.
const (
	// BackendAuto uses ripgrep when it is on the environment's PATH, else the Go walker.
	BackendAuto Backend = ""
	// BackendRipgrep always uses ripgrep.
	BackendRipgrep Backend = "rg"
	// BackendGo always uses the built-in walker.
	BackendGo Backend = "go"
)

const grepDescription = `Search file contents with a regular expression (RE2/ripgrep syntax).

- Searches the working directory, or path (a directory or a file). Files ignored by .gitignore or .ignore, hidden files, and binary files are skipped.
- glob limits the files searched, e.g. "*.go" (matched against file names) or "src/**/*.ts" (matched against paths).
- Results are "path:line: text" for matches and "path-line- text" for context lines, grouped by file and sorted by path.
- At most 100 matches by default (limit, up to 1000). Narrow the pattern or the path if the limit is reached.
- Set literal to search for the exact string instead of a regular expression.`

var grepSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "minLength": 1, "description": "Regular expression to search for."},
    "path": {"type": "string", "description": "Directory or file to search. Default: the working directory."},
    "glob": {"type": "string", "description": "Only search files matching this glob."},
    "ignoreCase": {"type": "boolean", "description": "Case-insensitive search."},
    "literal": {"type": "boolean", "description": "Treat pattern as a literal string."},
    "context": {"type": "integer", "minimum": 0, "maximum": 5, "description": "Lines of context around each match."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 1000, "description": "Maximum number of matches. Default 100."}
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
	Matches   int     `json:"matches"`
	Files     int     `json:"files"`
	Truncated bool    `json:"truncated"`
	Backend   Backend `json:"backend"`
}

// grepLine is one output line: a match or a context line.
type grepLine struct {
	path    string // absolute
	line    int
	text    string
	isMatch bool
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
	backend, rg := chooseBackend(tc, backend)
	var lines []grepLine
	var truncated bool
	if backend == BackendRipgrep {
		lines, truncated, err = grepRipgrep(ctx, tc, rg, t.abs, st.Type == contract.TypeDir, p)
	} else {
		lines, truncated, err = grepGo(ctx, tc, t.abs, st.Type == contract.TypeDir, p)
	}
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	return grepResult(tc, lines, truncated, p.Limit, backend), nil
}

// chooseBackend resolves BackendAuto and returns the ripgrep path when it is used.
func chooseBackend(tc *contract.ToolContext, b Backend) (Backend, string) {
	if b == BackendGo {
		return BackendGo, ""
	}
	if rg, err := tc.Env.LookPath("rg"); err == nil {
		return BackendRipgrep, rg
	}
	if b == BackendRipgrep {
		return BackendRipgrep, "rg" // let the exec fail with a clear error
	}
	return BackendGo, ""
}

func grepResult(tc *contract.ToolContext, lines []grepLine, truncated bool, limit int, backend Backend) contract.ToolResult {
	d := GrepDetails{Truncated: truncated, Backend: backend}
	if len(lines) == 0 {
		return tool.WithDetails(tool.Text("No matches found."), d)
	}
	var sb strings.Builder
	prev := ""
	for _, l := range lines {
		show := displayPath(tc.Env.CWD(), l.path)
		if l.path != prev {
			if prev != "" {
				sb.WriteString("\n")
			}
			prev = l.path
			d.Files++
		}
		text, cut := tool.TruncateLine(strings.TrimRight(l.text, "\r\n"), grepMaxLineRunes)
		if cut {
			text += "…"
		}
		sep := "-"
		if l.isMatch {
			sep = ":"
			d.Matches++
		}
		fmt.Fprintf(&sb, "%s%s%d%s %s\n", show, sep, l.line, sep, text)
	}
	if truncated {
		fmt.Fprintf(&sb, "\n[limit of %d matches reached; narrow the pattern or path]\n", limit)
	}
	return tool.WithDetails(tool.Text(strings.TrimSuffix(sb.String(), "\n")), d)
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

func grepRipgrep(ctx context.Context, tc *contract.ToolContext, rg, target string, isDir bool, p grepParams) ([]grepLine, bool, error) {
	args := []string{"--json", "--no-config", "--no-require-git", "--sort", "path"}
	if p.IgnoreCase {
		args = append(args, "--ignore-case")
	}
	if p.Literal {
		args = append(args, "--fixed-strings")
	}
	if p.Context > 0 {
		args = append(args, "--context", strconv.Itoa(p.Context))
	}
	// --glob is not passed: in ripgrep it overrides ignore files. The glob is applied to
	// the results instead, so ignored files stay ignored (as in the Go backend).
	args = append(args, "--regexp", p.Pattern, "--", target)

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		mu        sync.Mutex
		lines     []grepLine
		matches   int
		truncated bool
		partial   []byte
		stderr    bytes.Buffer
	)
	handle := func(raw []byte) {
		var ev rgEvent
		if json.Unmarshal(raw, &ev) != nil || (ev.Type != "match" && ev.Type != "context") || truncated {
			return
		}
		path := ev.Data.Path.String()
		if p.Glob != "" && isDir && !globMatch(p.Glob, relTo(target, path)) {
			return
		}
		isMatch := ev.Type == "match"
		if isMatch {
			if matches == p.Limit {
				truncated = true
				stop() // enough: stop ripgrep
				return
			}
			matches++
		}
		lines = append(lines, grepLine{path: path, line: ev.Data.LineNumber, text: ev.Data.Lines.String(), isMatch: isMatch})
	}
	opts := contract.ExecOptions{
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
	}
	res, err := tc.Env.Exec(runCtx, contract.ExecSpec{File: rg, Args: args}, opts)
	if err != nil {
		return nil, false, fmt.Errorf("cannot run ripgrep: %w", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(partial) > 0 {
		handle(partial)
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if res.ExitCode == 2 && !truncated && !res.Aborted {
		msg := strings.TrimSpace(stderr.String())
		if matches == 0 {
			return nil, false, fmt.Errorf("grep failed: %s", msg)
		}
	}
	trimContextAfterLimit(&lines, truncated)
	return lines, truncated, nil
}

// trimContextAfterLimit drops context lines that trail the last kept match of the last
// file when the search stopped early, keeping the output tidy.
func trimContextAfterLimit(lines *[]grepLine, truncated bool) {
	if !truncated {
		return
	}
	l := *lines
	for len(l) > 0 && !l[len(l)-1].isMatch && l[len(l)-1].line > lastMatchLine(l) {
		l = l[:len(l)-1]
	}
	*lines = l
}

func lastMatchLine(l []grepLine) int {
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].isMatch {
			return l[i].line
		}
	}
	return 0
}

// --- Go backend ---

func grepGo(ctx context.Context, tc *contract.ToolContext, target string, isDir bool, p grepParams) ([]grepLine, bool, error) {
	expr := p.Pattern
	if p.Literal {
		expr = regexp.QuoteMeta(expr)
	}
	if p.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, false, fmt.Errorf("grep failed: invalid regular expression: %w", err)
	}
	var files []walkEntry
	if isDir {
		err = walk(ctx, tc.Env, target, func(e walkEntry) bool {
			if p.Glob == "" || globMatch(p.Glob, e.rel) {
				files = append(files, e)
			}
			return true
		})
		if err != nil {
			return nil, false, err
		}
	} else {
		files = []walkEntry{{abs: target}}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].abs < files[j].abs }) // ripgrep --sort path order

	var out []grepLine
	matches := 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		fileLines, n, full, err := grepFile(ctx, tc.Env, f.abs, re, p.Context, p.Limit-matches)
		if err != nil {
			continue // unreadable files are skipped, like ripgrep
		}
		out = append(out, fileLines...)
		matches += n
		if full {
			trimContextAfterLimit(&out, true) // as the ripgrep backend does
			return out, true, nil
		}
	}
	return out, false, nil
}

// grepFile searches one file. It returns the output lines, the number of matches, and
// whether the match budget ran out with more matches remaining.
func grepFile(ctx context.Context, env contract.ExecEnv, path string, re *regexp.Regexp, contextN, budget int) ([]grepLine, int, bool, error) {
	f, err := env.OpenFile(ctx, path)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, grepBinarySniff)
	if head, _ := br.Peek(grepBinarySniff); bytes.IndexByte(head, 0) >= 0 {
		return nil, 0, false, nil
	}
	var (
		out     []grepLine
		before  []grepLine // up to contextN preceding lines
		after   int        // context lines still to print after a match
		lastOut int        // last line number written
		matches int
		lineNo  int
	)
	for {
		raw, err := br.ReadString('\n')
		if len(raw) == 0 && err != nil {
			if errors.Is(err, io.EOF) {
				return out, matches, false, nil
			}
			return out, matches, false, err
		}
		lineNo++
		if strings.IndexByte(raw, 0) >= 0 {
			return out, matches, false, nil // binary content further in: stop, like ripgrep
		}
		text := strings.ToValidUTF8(raw, "\ufffd")
		if re.MatchString(strings.TrimRight(text, "\r\n")) {
			if matches == budget {
				return out, matches, true, nil
			}
			matches++
			for _, b := range before {
				if b.line > lastOut {
					out = append(out, b)
				}
			}
			before = before[:0]
			out = append(out, grepLine{path: path, line: lineNo, text: text, isMatch: true})
			lastOut, after = lineNo, contextN
			continue
		}
		if after > 0 {
			out = append(out, grepLine{path: path, line: lineNo, text: text})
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
	if !strings.Contains(glob, "/") {
		glob = "**/" + glob
	}
	ok, _ := doublestar.Match(glob, rel)
	return ok
}
