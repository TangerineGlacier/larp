package prompt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultMaxFileBytes is the size above which an AGENTS.md file is truncated.
const DefaultMaxFileBytes = 64 << 10

// ContextFileName is the name of the standard context file.
const ContextFileName = "AGENTS.md"

// DefaultContextFileNames are the context file names looked for in each directory, in
// order of preference: AGENTS.md, then CLAUDE.md for projects that only have that.
var DefaultContextFileNames = []string{ContextFileName, "CLAUDE.md"}

// Contribution is an extension's system-prompt contributor.
type Contribution struct {
	// Name is the extension name; sections whose name does not start with "ext:" get the
	// prefix "ext:<Name>:".
	Name string
	Fn   contract.PromptContributor
}

// Options configures Build.
type Options struct {
	// Base replaces the base instructions when not empty.
	Base string
	// Builder, when set, replaces the whole builder: Build returns what it returns.
	Builder contract.PromptContributor
	// Contributions are appended in order as "ext:" sections.
	Contributions []Contribution
	// ContextFileNames are the file names looked for in each directory, in order of
	// preference; the first that exists is used (nil = DefaultContextFileNames).
	ContextFileNames []string
	// MaxFileBytes caps each context file (0 = DefaultMaxFileBytes).
	MaxFileBytes int
	// Now gives the date in the env part; nil means time.Now.
	Now func() time.Time
	// NoSkills leaves skills out of the prompt (they are discovered otherwise; see DiscoverSkills).
	NoSkills bool
	// Warn receives non-fatal problems (an unreadable context file, a failing
	// contributor); nil drops them.
	Warn func(msg string)
}

// Build assembles the system prompt as named sections. They come in a fixed order so prompt caching
// works: "base", "tools", one "agents:<path>" section per context file (the global one in
// pc.GlobalDir, then one per directory from the repository root down to pc.CWD: AGENTS.md,
// or CLAUDE.md where there is no AGENTS.md; see Options.ContextFileNames), "skills" (when any
// skill is visible; see DiscoverSkills), "env", then extension contributions. Identical inputs
// give byte-identical output.
//
// The repository root is the nearest ancestor of pc.CWD that contains .git (a directory
// or a file); without one, only pc.CWD is searched. Repository files are read through
// pc.Env; the global file is read from the local disk.
func Build(ctx context.Context, pc contract.PromptContext, opts Options) ([]contract.Section, error) {
	if opts.Builder != nil {
		return opts.Builder(ctx, pc)
	}
	files, root, err := discover(ctx, pc, opts.ContextFileNames)
	if err != nil {
		return nil, err
	}
	return assemble(ctx, pc, opts, files, root, skillsFor(ctx, pc, opts))
}

func skillsFor(ctx context.Context, pc contract.PromptContext, opts Options) []Skill {
	if opts.NoSkills {
		return nil
	}
	return DiscoverSkills(ctx, pc, opts.Warn)
}

func assemble(ctx context.Context, pc contract.PromptContext, opts Options, files []contextFile, root string, skills []Skill) ([]contract.Section, error) {
	base := opts.Base
	if base == "" {
		base = Base
	}
	parts := []contract.Section{{Name: "base", Text: base}}
	if len(pc.Tools) > 0 {
		parts = append(parts, contract.Section{Name: "tools", Text: toolsText(pc.Tools)})
	}
	limit := opts.MaxFileBytes
	if limit <= 0 {
		limit = DefaultMaxFileBytes
	}
	for _, f := range files {
		data, err := f.read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			warn(opts, fmt.Sprintf("Skipping %s: %v", f.path, err))
			continue
		}
		if text := contextText(f.path, data, limit); text != "" {
			parts = append(parts, contract.Section{Name: "agents:" + f.path, Text: text})
		}
	}
	if text := skillsText(skills, pc.Tools); text != "" {
		parts = append(parts, contract.Section{Name: "skills", Text: text})
	}
	parts = append(parts, contract.Section{Name: "env", Text: envText(pc, root, opts.Now)})
	for _, c := range opts.Contributions {
		extra, err := callContributor(ctx, c.Fn, pc)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			warn(opts, fmt.Sprintf("System prompt contribution from extension %q failed: %v", c.Name, err))
			continue
		}
		for _, p := range extra {
			if !strings.HasPrefix(p.Name, "ext:") {
				p.Name = "ext:" + c.Name + ":" + p.Name
			}
			parts = append(parts, p)
		}
	}
	return parts, nil
}

func warn(opts Options, msg string) {
	if opts.Warn != nil {
		opts.Warn(msg)
	}
}

func callContributor(ctx context.Context, fn contract.PromptContributor, pc contract.PromptContext) (parts []contract.Section, err error) {
	defer func() {
		if v := recover(); v != nil {
			parts, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, pc)
}

// contextFile is a discovered AGENTS.md.
type contextFile struct {
	path   string
	global bool // read from the local disk rather than the ExecEnv
	env    contract.ExecEnv
	stat   string // size and modification time, for change detection
}

func (f contextFile) read(ctx context.Context) ([]byte, error) {
	if f.global {
		return os.ReadFile(f.path)
	}
	return f.env.ReadFile(ctx, f.path)
}

// discover finds the context files and the repository root ("" without one).
func discover(ctx context.Context, pc contract.PromptContext, names []string) ([]contextFile, string, error) {
	if names == nil {
		names = DefaultContextFileNames
	}
	var files []contextFile
	if pc.GlobalDir != "" {
		for _, name := range names {
			p := filepath.Join(pc.GlobalDir, name)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				files = append(files, contextFile{path: p, global: true, stat: fmt.Sprintf("%d/%d", st.Size(), st.ModTime().UnixNano())})
				break
			}
		}
	}
	if pc.Env == nil || pc.CWD == "" {
		return files, "", nil
	}
	cwd := filepath.Clean(pc.CWD)
	root := ""
	for dir := cwd; ; dir = filepath.Dir(dir) {
		st, err := pc.Env.Stat(ctx, filepath.Join(dir, ".git"))
		if err != nil && ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if st != nil {
			root = dir
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	dirs := []string{cwd}
	if root != "" {
		dirs = nil
		for dir := cwd; ; dir = filepath.Dir(dir) {
			dirs = append([]string{dir}, dirs...)
			if dir == root {
				break
			}
		}
	}
	for _, dir := range dirs {
		if len(files) > 0 && files[0].global && filepath.Dir(files[0].path) == dir {
			continue // the global directory is inside the repository
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			st, err := pc.Env.Stat(ctx, p)
			if err != nil && ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			if st != nil && st.Type == contract.TypeFile {
				files = append(files, contextFile{path: p, env: pc.Env, stat: fmt.Sprintf("%d/%d", st.Size, st.ModTime.UnixNano())})
				break // the first name present wins
			}
		}
	}
	return files, root, nil
}

func contextText(path string, data []byte, limit int) string {
	if strings.TrimSpace(string(data)) == "" {
		return ""
	}
	note := ""
	if len(data) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(data[cut]) {
			cut--
		}
		note = fmt.Sprintf("\n\n[Truncated: this file is %d bytes; only the first %d are included.]", len(data), cut)
		data = data[:cut]
	}
	return fmt.Sprintf("Instructions from %s. Follow them unless the user says otherwise.\n\n%s%s", path, strings.TrimRight(string(data), "\n"), note)
}

// toolGuides are short usage notes for the built-in tools; their full descriptions are
// sent with the tool definitions.
var toolGuides = map[string]string{
	"read":  "read a file before editing or overwriting it; writes to files you have not read, or that changed since you read them, are refused.",
	"edit":  "replace exact text; include enough surrounding lines that the old text occurs once.",
	"write": "create a file or replace a whole file; prefer edit for changes to existing files.",
	"bash":  "run builds, tests, git and other commands, and check the exit code; long output is truncated.",
	"grep":  "search file contents by regular expression (honours .gitignore).",
	"find":  "find files by glob pattern (honours .gitignore).",
	"ls":    "list a directory.",
}

func toolsText(tools []contract.ToolSpec) string {
	var sb strings.Builder
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	fmt.Fprintf(&sb, "Available tools: %s.\n", strings.Join(names, ", "))
	for _, t := range tools {
		guide := toolGuides[t.Name]
		if guide == "" {
			guide, _, _ = strings.Cut(strings.TrimSpace(t.Description), "\n")
		}
		if guide != "" {
			fmt.Fprintf(&sb, "- %s: %s\n", t.Name, guide)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func envText(pc contract.PromptContext, root string, now func() time.Time) string {
	if now == nil {
		now = time.Now
	}
	osName := ""
	if pc.Env != nil {
		osName = pc.Env.OS()
	}
	repo := "none (not a git repository)"
	if root != "" {
		repo = root
	}
	return fmt.Sprintf("Environment:\n- Working directory: %s\n- Repository root: %s\n- Operating system: %s\n- Date: %s",
		pc.CWD, repo, osName, now().Format("2006-01-02"))
}

// Cache builds the system prompt and rebuilds it only when its inputs change: the tools,
// the context files (by size and modification time), the working directory, the model,
// or the date. Extension contributions are assumed to depend only on those inputs. It is
// safe for concurrent use.
type Cache struct {
	opts Options

	mu    sync.Mutex
	key   string
	parts []contract.Section
	// builds counts rebuilds, for tests.
	builds int
}

// NewCache returns a Cache that builds with opts.
func NewCache(opts Options) *Cache { return &Cache{opts: opts} }

// Build returns the system prompt for pc, rebuilding it only if an input changed. The
// returned slice must not be modified.
func (c *Cache) Build(ctx context.Context, pc contract.PromptContext) ([]contract.Section, error) {
	if c.opts.Builder != nil {
		return c.opts.Builder(ctx, pc)
	}
	files, root, err := discover(ctx, pc, c.opts.ContextFileNames)
	if err != nil {
		return nil, err
	}
	now := c.opts.Now
	if now == nil {
		now = time.Now
	}
	skills := skillsFor(ctx, pc, c.opts)
	key := cacheKey(pc, files, root, now().Format("2006-01-02"), skills)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parts != nil && key == c.key {
		return c.parts, nil
	}
	parts, err := assemble(ctx, pc, c.opts, files, root, skills)
	if err != nil {
		return nil, err
	}
	c.key, c.parts = key, parts
	c.builds++
	return parts, nil
}

func cacheKey(pc contract.PromptContext, files []contextFile, root, date string, skills []Skill) string {
	h := sha256.New()
	tools, _ := json.Marshal(pc.Tools)
	model, _ := json.Marshal(pc.Model)
	osName := ""
	if pc.Env != nil {
		osName = pc.Env.OS()
	}
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00", tools, model, pc.CWD, root, osName, date)
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00", f.path, f.stat)
	}
	for _, s := range skills {
		fmt.Fprintf(h, "skill\x00%s\x00%s\x00", s.Path, s.stat)
	}
	return hex.EncodeToString(h.Sum(nil))
}
