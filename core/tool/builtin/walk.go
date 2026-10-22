package builtin

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/internal/ignore"
)

// walkEntry is a file found by walk.
type walkEntry struct {
	abs  string // absolute path
	rel  string // slash-separated, relative to the walk root
	size int64
}

// walker holds the state of one walk.
type walker struct {
	env   contract.ExecEnv
	top   string // directory that ignore-file paths are relative to (repo root or walk root)
	root  string // walk root
	visit func(walkEntry) bool
}

// walk visits every regular file under root (an absolute directory), in sorted order,
// with ripgrep's defaults: .gitignore, .ignore, and .git/info/exclude are honoured
// (also outside git repositories), hidden entries are skipped, and symlinks are not
// followed. Ignore files in ancestor directories up to the enclosing git repository root
// apply too. visit returning false stops the walk.
func walk(ctx context.Context, env contract.ExecEnv, root string, visit func(walkEntry) bool) error {
	w := &walker{env: env, root: root, visit: visit}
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
		w.top = root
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
		if strings.HasPrefix(e.Name, ".") || e.Type == contract.TypeSymlink || e.Type == contract.TypeOther {
			continue
		}
		abs := filepath.Join(dir, e.Name)
		isDir := e.Type == contract.TypeDir
		if stack.Ignored(relTo(w.top, abs), isDir) {
			continue
		}
		if isDir {
			more, err := w.dir(ctx, abs, stack)
			if err != nil || !more {
				return more, err
			}
			continue
		}
		if !w.visit(walkEntry{abs: abs, rel: relTo(w.root, abs), size: e.Size}) {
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
