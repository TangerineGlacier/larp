package builtin

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/ignore"
)

// walkEntry is a file found by walk.
type walkEntry struct {
	abs   string // absolute path
	rel   string // slash-separated, relative to the walk root
	size  int64
	isDir bool // only for walkAll
}

// walker holds the state of one walk.
type walker struct {
	env   contract.ExecEnv
	top   string // directory that ignore-file paths are relative to (repo root or walk root)
	root  string // walk root
	glob  string // ripgrep's --glob: an override, see walkGlob
	dirs  bool   // visit directories too (before their contents)
	visit func(walkEntry) bool
}

// walkAll is walk that also visits directories, each before its contents, as fd lists them.
func walkAll(ctx context.Context, env contract.ExecEnv, root string, visit func(walkEntry) bool) error {
	return walkWith(ctx, env, root, "", true, visit)
}

// walkGlob is walk with ripgrep's --glob semantics, which the grep tool passes on (D-059): a path that
// matches the glob is visited even if an ignore file excludes it, a file that does not match is
// skipped when the glob is a positive one, and a path matching a "!" glob is excluded. The glob is
// relative to root; a pattern without a slash matches names at any depth.
func walkGlob(ctx context.Context, env contract.ExecEnv, root, glob string, visit func(walkEntry) bool) error {
	return walkWith(ctx, env, root, glob, false, visit)
}

func walkWith(ctx context.Context, env contract.ExecEnv, root, glob string, dirs bool, visit func(walkEntry) bool) error {
	w := &walker{env: env, root: root, glob: glob, dirs: dirs, visit: visit}
	stack := &ignore.Stack{}
	if top, prefix := repoRoot(ctx, env, root); top != "" {
		w.top = top
		if b, err := env.ReadFile(ctx, filepath.Join(top, ".git", "info", "exclude")); err == nil {
			stack = stack.Push(ignore.Parse("", b))
		}
		// Ignore files between the repository root and the walk root (exclusive).
		dir := top
		for _, part := range splitRel(prefix) {
			stack = w.pushIgnoreFiles(ctx, stack, dir)
			dir = filepath.Join(dir, part)
		}
	} else {
		// Outside a git repository ripgrep and fd still read the ignore files of every parent directory.
		w.top = volumeRoot(root)
		dir := w.top
		for _, part := range splitRel(relTo(w.top, root)) {
			stack = w.pushIgnoreFiles(ctx, stack, dir)
			dir = filepath.Join(dir, part)
		}
	}
	_, err := w.dir(ctx, root, stack)
	return err
}

// dir walks one directory; it returns false when the visitor stopped the walk.
func (w *walker) dir(ctx context.Context, dir string, stack *ignore.Stack) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	stack = w.pushIgnoreFiles(ctx, stack, dir)
	entries, err := w.env.ReadDir(ctx, dir)
	if err != nil {
		return true, nil // unreadable directories are skipped, like ripgrep
	}
	for _, e := range entries {
		if e.Name == ".git" || e.Type == contract.TypeSymlink || e.Type == contract.TypeOther {
			continue
		}
		abs := filepath.Join(dir, e.Name)
		isDir := e.Type == contract.TypeDir
		rel := relTo(w.root, abs)
		force := false // the glob overrides the ignore files
		if w.glob != "" {
			switch matched := globMatch(strings.TrimPrefix(w.glob, "!"), rel); {
			case strings.HasPrefix(w.glob, "!"):
				if matched {
					continue
				}
			case matched:
				force = true
			case !isDir:
				continue // a file outside the positive glob
			}
		}
		if !force && stack.Ignored(relTo(w.top, abs), isDir) {
			continue
		}
		if isDir {
			if w.dirs && !w.visit(walkEntry{abs: abs, rel: rel, isDir: true}) {
				return false, nil
			}
			more, err := w.dir(ctx, abs, stack)
			if err != nil || !more {
				return more, err
			}
			continue
		}
		if !w.visit(walkEntry{abs: abs, rel: rel, size: e.Size}) {
			return false, nil
		}
	}
	return true, nil
}

// pushIgnoreFiles adds dir's .gitignore and then .ignore (which takes precedence).
func (w *walker) pushIgnoreFiles(ctx context.Context, s *ignore.Stack, dir string) *ignore.Stack {
	for _, name := range []string{".gitignore", ".ignore"} {
		if b, err := w.env.ReadFile(ctx, filepath.Join(dir, name)); err == nil {
			s = s.Push(ignore.Parse(relTo(w.top, dir), b))
		}
	}
	return s
}

// volumeRoot returns the root of the file system that holds dir ("/" on Unix, "C:\\" on Windows).
func volumeRoot(dir string) string {
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// repoRoot finds the git repository root enclosing root (a directory holding .git) and
// root's path relative to it; top is "" outside a repository.
func repoRoot(ctx context.Context, env contract.ExecEnv, root string) (top, prefix string) {
	for dir := root; ; {
		if st, err := env.Stat(ctx, filepath.Join(dir, ".git")); err == nil && st != nil {
			return dir, relTo(dir, root)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

// relTo returns p relative to base with forward slashes ("" when p is base).
func relTo(base, p string) string {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

func splitRel(rel string) []string {
	if rel == "" {
		return nil
	}
	return strings.Split(rel, "/")
}
