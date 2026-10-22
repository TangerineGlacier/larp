package execenv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Digest returns the lowercase hex SHA-256 of everything read from r.
func Digest(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DigestBytes returns the lowercase hex SHA-256 of b.
func DigestBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Tracker is the standard contract.FileTracker. One Tracker serves one agent session.
type Tracker struct {
	mu      sync.Mutex
	records map[string]fileRecord
	// foldCase makes keys case-insensitive, matching the default filesystems on macOS and
	// Windows. On a case-sensitive volume there, two names differing only in case share a
	// record, which errs toward reporting a file as stale (refusing a write), never the
	// reverse.
	foldCase bool
}

type fileRecord struct {
	size    int64
	modTime time.Time
	digest  string
}

var _ contract.FileTracker = (*Tracker)(nil)

// NewTracker returns an empty Tracker.
func NewTracker() *Tracker {
	return &Tracker{records: map[string]fileRecord{}, foldCase: runtime.GOOS == "darwin" || runtime.GOOS == "windows"}
}

func (t *Tracker) key(path string) string {
	if t.foldCase {
		return strings.ToLower(path)
	}
	return path
}

// Record implements contract.FileTracker.
func (t *Tracker) Record(path string, st contract.FileStat, digest string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.records[t.key(path)] = fileRecord{size: st.Size, modTime: st.ModTime, digest: digest}
}

// Forget implements contract.FileTracker.
func (t *Tracker) Forget(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.records, t.key(path))
}

// Check implements contract.FileTracker.
func (t *Tracker) Check(ctx context.Context, env contract.ExecEnv, path string) (contract.FileStatus, string, error) {
	st, err := env.Stat(ctx, path)
	if err != nil {
		return "", "", err
	}
	t.mu.Lock()
	rec, known := t.records[t.key(path)]
	t.mu.Unlock()
	switch {
	case st == nil && !known:
		return contract.FileMissing, "", nil
	case st == nil:
		return contract.FileStale, fmt.Sprintf("%s was deleted since you last read it. Check whether that was intended before recreating it.", path), nil
	case !known:
		return contract.FileNeverRead, "", nil
	case st.Size == rec.size && st.ModTime.Equal(rec.modTime):
		return contract.FileUnchanged, "", nil
	}
	// Size or mtime moved: compare content, so a touch or an identical rewrite is fine.
	rc, err := env.OpenFile(ctx, path)
	if err != nil {
		return "", "", err
	}
	digest, err := Digest(rc)
	_ = rc.Close()
	if err != nil {
		return "", "", err
	}
	if digest == rec.digest {
		t.Record(path, *st, digest)
		return contract.FileUnchanged, "", nil
	}
	return contract.FileStale, fmt.Sprintf("%s changed on disk since you last read it (now %d bytes, was %d). Read it again before editing or overwriting it.",
		path, st.Size, rec.size), nil
}
