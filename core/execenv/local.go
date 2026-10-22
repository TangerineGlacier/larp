package execenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Local is the contract.ExecEnv for the machine the engine runs on.
type Local struct {
	cwd     string
	home    string
	tempDir string
}

var _ contract.ExecEnv = (*Local)(nil)

// NewLocal returns a Local environment rooted at cwd, which must be an existing directory.
// A relative cwd is resolved against the process working directory.
func NewLocal(cwd string) (*Local, error) {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("execenv: %w", err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("execenv: working directory: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("execenv: working directory %s is not a directory", abs)
	}
	home, _ := os.UserHomeDir() // "" if unknown; "~" paths then fail in ResolvePath
	return &Local{cwd: abs, home: home, tempDir: os.TempDir()}, nil
}

// CWD implements contract.ExecEnv.
func (l *Local) CWD() string { return l.cwd }

// OS implements contract.ExecEnv.
func (l *Local) OS() string { return runtime.GOOS }

// ResolvePath implements contract.ExecEnv.
func (l *Local) ResolvePath(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", errors.New("path is empty")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("path contains a NUL byte")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`)) {
		if l.home == "" {
			return "", errors.New("cannot expand ~: home directory unknown")
		}
		return filepath.Join(l.home, p[1:]), nil
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	if filepath.VolumeName(p) != "" {
		// e.g. `C:foo` on Windows: relative to the drive's own current directory.
		return "", fmt.Errorf("path %q is relative to a drive; use an absolute path", p)
	}
	return filepath.Join(l.cwd, p), nil
}

// Realpath implements contract.ExecEnv.
func (l *Local) Realpath(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	var rest []string
	cur := path
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{real}, rest...)
			return filepath.Join(parts...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return path, nil // nothing exists: the path is its own real path
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// ReadFile implements contract.ExecEnv.
func (l *Local) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// OpenFile implements contract.ExecEnv.
func (l *Local) OpenFile(ctx context.Context, path string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.Open(path)
}

// Test hooks for fault injection.
var (
	renameFile = os.Rename
	sleep      = time.Sleep
)

// WriteFile implements contract.ExecEnv. Writes through a symlink update the link's
// target; the link itself is kept.
func (l *Local) WriteFile(ctx context.Context, path string, data []byte, opts contract.WriteOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	dir := filepath.Dir(path)
	if opts.MkdirAll {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	mode := opts.Mode
	if mode == 0 {
		mode = 0o644
	}
	existing, err := os.Stat(path)
	switch {
	case err == nil && existing.IsDir():
		return &fs.PathError{Op: "write", Path: path, Err: errors.New("is a directory")}
	case err == nil:
		mode = existing.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if !opts.Atomic {
		return os.WriteFile(path, data, mode)
	}
	return writeAtomic(path, dir, data, mode)
}

func writeAtomic(path, dir string, data []byte, mode fs.FileMode) (err error) {
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".larp-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return renameWithRetry(tmpName, path)
}

// renameWithRetry retries transient failures (Windows reports EPERM/EACCES/sharing
// violations when another process has the target open) with bounded backoff.
func renameWithRetry(from, to string) error {
	var err error
	delay := 10 * time.Millisecond
	for attempt := 0; attempt < 5; attempt++ {
		if err = renameFile(from, to); err == nil {
			return nil
		}
		if !retryableRename(err) {
			return err
		}
		sleep(delay)
		delay *= 2
	}
	return err
}

func retryableRename(err error) bool {
	return runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || isSharingViolation(err))
}

// Stat implements contract.ExecEnv.
func (l *Local) Stat(ctx context.Context, path string) (*contract.FileStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &contract.FileStat{Type: fileType(fi.Mode()), Size: fi.Size(), ModTime: fi.ModTime(), Mode: fi.Mode()}, nil
}

func fileType(m fs.FileMode) contract.FileType {
	switch {
	case m.IsRegular():
		return contract.TypeFile
	case m.IsDir():
		return contract.TypeDir
	case m&fs.ModeSymlink != 0:
		return contract.TypeSymlink
	default:
		return contract.TypeOther
	}
}

// ReadDir implements contract.ExecEnv.
func (l *Local) ReadDir(ctx context.Context, path string) ([]contract.DirEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]contract.DirEntry, 0, len(entries))
	for _, e := range entries {
		de := contract.DirEntry{Name: e.Name(), Type: fileType(e.Type())}
		if de.Type == contract.TypeFile {
			if info, err := e.Info(); err == nil {
				de.Size = info.Size()
			}
		}
		out = append(out, de)
	}
	return out, nil
}

// MkdirAll implements contract.ExecEnv.
func (l *Local) MkdirAll(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.MkdirAll(path, 0o755)
}

// Remove implements contract.ExecEnv.
func (l *Local) Remove(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Remove(path)
}

// LookPath implements contract.ExecEnv.
func (l *Local) LookPath(name string) (string, error) { return exec.LookPath(name) }

// CreateTemp implements contract.ExecEnv.
func (l *Local) CreateTemp(ctx context.Context, pattern string) (contract.TempFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(l.tempDir, pattern)
	if err != nil {
		return nil, err
	}
	return tempFile{f}, nil
}

type tempFile struct{ *os.File }

// Path implements contract.TempFile.
func (t tempFile) Path() string { return t.Name() }

// Exec implements contract.ExecEnv. Process execution lands in CORE-024.
func (l *Local) Exec(ctx context.Context, _ contract.ExecSpec, _ contract.ExecOptions) (contract.ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return contract.ExecResult{}, err
	}
	return contract.ExecResult{}, errors.New("execenv: Exec is not implemented yet (CORE-024)")
}
