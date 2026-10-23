package builtin

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Options configures the built-in tools.
type Options struct {
	// AllowWritesOutsideCWD lets write and edit touch files outside the working directory
	// (after resolving symlinks). Reads are always allowed.
	AllowWritesOutsideCWD bool
	// AllowBlindOverwrite lets write replace an existing file the agent has not read in
	// this session. Off by default: overwriting unseen content is a common way to lose work.
	AllowBlindOverwrite bool
}

// errNoEnv is returned when the agent was configured without an ExecEnv.
var errNoEnv = errors.New("no execution environment is configured for tools")

// target is a path argument resolved for a file tool.
type target struct {
	abs  string // absolute, cleaned path as the model named it
	real string // symlinks resolved; the identity used for tracking and locking
	show string // path to show the model: relative to CWD when inside it
}

// resolve turns a model-supplied path into a target.
func resolve(ctx context.Context, tc *contract.ToolContext, p string) (target, error) {
	if tc == nil || tc.Env == nil {
		return target{}, errNoEnv
	}
	abs, err := tc.Env.ResolvePath(p)
	if err != nil {
		return target{}, fmt.Errorf("invalid path %q: %w", p, err)
	}
	real, err := tc.Env.Realpath(ctx, abs)
	if err != nil {
		return target{}, fmt.Errorf("cannot resolve %q: %w", p, err)
	}
	return target{abs: abs, real: real, show: displayPath(tc.Env.CWD(), abs)}, nil
}

// displayPath shows p relative to cwd when it is inside cwd, using forward slashes.
func displayPath(cwd, p string) string {
	if rel, ok := relInside(cwd, p); ok {
		if rel == "." {
			return "."
		}
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(p)
}

// relInside returns p relative to root and whether p is root or inside it.
func relInside(root, p string) (string, bool) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		// Default filesystems there are case-insensitive.
		if strings.EqualFold(root, p) {
			return ".", true
		}
		if len(p) > len(root) && strings.EqualFold(p[:len(root)], root) {
			p = root + p[len(root):]
		}
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// checkWritable refuses writes outside the working directory unless allowed. Both the
// path as named and its real path must be inside, so symlinks cannot escape.
func checkWritable(ctx context.Context, tc *contract.ToolContext, t target, allowOutside bool) error {
	if allowOutside {
		return nil
	}
	root, err := tc.Env.Realpath(ctx, tc.Env.CWD())
	if err != nil {
		return err
	}
	// Only the resolved paths count (D-012): the same directory can be spelled
	// differently, e.g. /var and /private/var on macOS, or through a symlinked CWD.
	if _, inside := relInside(root, t.real); !inside {
		return fmt.Errorf("refusing to modify %s: it is outside the working directory %s", t.show, filepath.ToSlash(tc.Env.CWD()))
	}
	return nil
}

// recordFile records the file state for stale-write protection, if tracking is enabled.
func recordFile(tc *contract.ToolContext, t target, st *contract.FileStat, digest string) {
	if tc.Files != nil {
		tc.Files.Record(t.real, *st, digest)
	}
}
