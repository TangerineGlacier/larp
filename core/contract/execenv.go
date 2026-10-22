package contract

import (
	"context"
	"io"
	"io/fs"
	"time"
)

// FileType classifies directory entries and stat results.
type FileType string

// File types.
const (
	TypeFile    FileType = "file"
	TypeDir     FileType = "dir"
	TypeSymlink FileType = "symlink"
	TypeOther   FileType = "other"
)

// FileStat describes a file. Stat follows symlinks, so its Type is never TypeSymlink.
type FileStat struct {
	Type    FileType
	Size    int64
	ModTime time.Time
	Mode    fs.FileMode
}

// DirEntry is one directory entry. Type does not follow symlinks.
type DirEntry struct {
	Name string
	Type FileType
	// Size is the size in bytes for regular files and 0 otherwise.
	Size int64
}

// WriteOptions controls ExecEnv.WriteFile.
type WriteOptions struct {
	// Atomic writes to a temporary file in the same directory and renames it into place,
	// so readers never see a partial file. An existing file's mode is kept.
	Atomic bool
	// MkdirAll creates missing parent directories.
	MkdirAll bool
	// Mode is used for new files; 0 means 0o644.
	Mode fs.FileMode
}

// ExecSpec is a command to run: either Shell (a command line for the platform shell) or
// File with Args (run directly, no shell). Exactly one of Shell and File must be set.
type ExecSpec struct {
	Shell string
	File  string
	Args  []string
}

// ExecOptions controls ExecEnv.Exec.
type ExecOptions struct {
	// Dir is the working directory; empty means the environment's CWD.
	Dir string
	// Env holds extra KEY=VALUE pairs added to the inherited environment.
	Env []string
	// Timeout kills the process tree after this long; 0 means no timeout.
	Timeout time.Duration
	// Stdin is written to the process; nil means empty stdin (never the terminal).
	Stdin []byte
	// OnStdout and OnStderr receive output chunks as they arrive. Chunks never split a
	// UTF-8 sequence. They are called from one goroutine per stream.
	OnStdout func(chunk []byte)
	OnStderr func(chunk []byte)
}

// ExecResult is the outcome of ExecEnv.Exec.
type ExecResult struct {
	// ExitCode is the exit status, or -1 if the process was killed by a signal.
	ExitCode int
	// Signal names the signal that ended the process, if any.
	Signal string
	// TimedOut reports that Timeout expired and the process tree was killed.
	TimedOut bool
	// Aborted reports that ctx was cancelled and the process tree was killed.
	Aborted bool
}

// TempFile is a temporary file opened for writing.
type TempFile interface {
	io.WriteCloser
	// Path returns the file's path.
	Path() string
}

// ExecEnv is the execution backend for tools: every file access and process launch goes
// through it, so tools can run locally, in a container, or in a VM without changes.
//
// Paths passed to methods other than ResolvePath must be absolute (as returned by
// ResolvePath). Errors wrap io/fs sentinel errors where applicable, so
// errors.Is(err, fs.ErrNotExist) and errors.Is(err, fs.ErrPermission) work.
type ExecEnv interface {
	// CWD is the working directory of the session.
	CWD() string
	// OS is the operating system of the environment (runtime.GOOS values).
	OS() string
	// ResolvePath turns a user- or model-supplied path into a clean absolute path:
	// "~" and "~/x" expand to the home directory and relative paths resolve against CWD.
	// It does not touch the filesystem.
	ResolvePath(p string) (string, error)
	// Realpath resolves symlinks in path. For a path that does not exist yet, the deepest
	// existing ancestor is resolved and the rest appended.
	Realpath(ctx context.Context, path string) (string, error)
	// ReadFile reads a whole file.
	ReadFile(ctx context.Context, path string) ([]byte, error)
	// OpenFile opens a file for streaming reads.
	OpenFile(ctx context.Context, path string) (io.ReadCloser, error)
	// WriteFile writes a whole file.
	WriteFile(ctx context.Context, path string, data []byte, opts WriteOptions) error
	// Stat describes a file, following symlinks. It returns (nil, nil) if the path does
	// not exist.
	Stat(ctx context.Context, path string) (*FileStat, error)
	// ReadDir lists a directory in name order.
	ReadDir(ctx context.Context, path string) ([]DirEntry, error)
	// MkdirAll creates a directory and any missing parents.
	MkdirAll(ctx context.Context, path string) error
	// Remove deletes a file or empty directory.
	Remove(ctx context.Context, path string) error
	// Exec runs a command and waits for it. Cancelling ctx or hitting Timeout kills the
	// whole process tree. The error is non-nil only if the command could not be started.
	Exec(ctx context.Context, spec ExecSpec, opts ExecOptions) (ExecResult, error)
	// LookPath finds an executable on the environment's PATH.
	LookPath(name string) (string, error)
	// CreateTemp creates a new temporary file; pattern works like os.CreateTemp.
	CreateTemp(ctx context.Context, pattern string) (TempFile, error)
}
