package execenv

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func record(t *testing.T, tr *Tracker, l *Local, path string) {
	t.Helper()
	st, err := l.Stat(bg, path)
	if err != nil || st == nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	data, _ := os.ReadFile(path)
	tr.Record(path, *st, DigestBytes(data))
}

func check(t *testing.T, tr *Tracker, l contract.ExecEnv, path string) (contract.FileStatus, string) {
	t.Helper()
	status, reason, err := tr.Check(bg, l, path)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return status, reason
}

func TestDigest(t *testing.T) {
	const empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if DigestBytes(nil) != empty {
		t.Error("DigestBytes(nil)")
	}
	d, err := Digest(strings.NewReader("abc"))
	if err != nil || d != DigestBytes([]byte("abc")) || len(d) != 64 {
		t.Errorf("Digest = %s %v", d, err)
	}
	if _, err := Digest(errReader{}); err == nil {
		t.Error("read error swallowed")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("disk gone") }

func TestTrackerStates(t *testing.T) {
	l, dir := newLocal(t)
	tr := NewTracker()
	p := filepath.Join(dir, "a.txt")

	if s, _ := check(t, tr, l, p); s != contract.FileMissing {
		t.Errorf("missing file: %s", s)
	}
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, _ := check(t, tr, l, p); s != contract.FileNeverRead {
		t.Errorf("unread file: %s", s)
	}
	record(t, tr, l, p)
	if s, _ := check(t, tr, l, p); s != contract.FileUnchanged {
		t.Errorf("after record: %s", s)
	}

	// Touch: mtime changes, content does not.
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	if s, _ := check(t, tr, l, p); s != contract.FileUnchanged {
		t.Errorf("touched file: %s", s)
	}
	// Identical rewrite: still unchanged.
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, _ := check(t, tr, l, p); s != contract.FileUnchanged {
		t.Errorf("identical rewrite: %s", s)
	}

	// Real change by someone else.
	if err := os.WriteFile(p, []byte("v2 longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, reason := check(t, tr, l, p)
	if s != contract.FileStale || !strings.Contains(reason, p) || !strings.Contains(reason, "Read it again") ||
		!strings.Contains(reason, "now 9 bytes, was 2") {
		t.Errorf("modified file: %s %q", s, reason)
	}
	// Same size, different content: the mtime change triggers a re-hash that catches it.
	record(t, tr, l, p)
	if err := os.WriteFile(p, []byte("v3 longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(10 * time.Second)
	_ = os.Chtimes(p, future, future)
	if s, _ := check(t, tr, l, p); s != contract.FileStale {
		t.Errorf("same-size change: %s", s)
	}

	// Deleted after reading.
	record(t, tr, l, p)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if s, reason := check(t, tr, l, p); s != contract.FileStale || !strings.Contains(reason, "deleted") {
		t.Errorf("deleted file: %s %q", s, reason)
	}
	tr.Forget(p)
	if s, _ := check(t, tr, l, p); s != contract.FileMissing {
		t.Errorf("after Forget: %s", s)
	}
}

func TestTrackerSymlinkSharesRecordViaRealpath(t *testing.T) {
	l, dir := newLocal(t)
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "l.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	tr := NewTracker()
	real, _ := l.Realpath(bg, link)
	record(t, tr, l, real)
	realTarget, _ := l.Realpath(bg, target)
	if s, _ := check(t, tr, l, realTarget); s != contract.FileUnchanged {
		t.Errorf("target via realpath: %s", s)
	}
}

func TestTrackerCaseFolding(t *testing.T) {
	tr := &Tracker{records: map[string]fileRecord{}, foldCase: true}
	tr.Record("/R/A.txt", contract.FileStat{Size: 1}, "d")
	if _, ok := tr.records["/r/a.txt"]; !ok {
		t.Error("key not folded")
	}
	tr2 := &Tracker{records: map[string]fileRecord{}}
	tr2.Record("/R/A.txt", contract.FileStat{Size: 1}, "d")
	if _, ok := tr2.records["/R/A.txt"]; !ok {
		t.Error("key folded on a case-sensitive platform")
	}
	if NewTracker().foldCase != (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		t.Error("foldCase default")
	}
}

// failingEnv lets tests inject Stat/OpenFile errors.
type failingEnv struct {
	*Local
	statErr, openErr error
	readErr          bool
}

func (f failingEnv) Stat(ctx context.Context, p string) (*contract.FileStat, error) {
	if f.statErr != nil {
		return nil, f.statErr
	}
	return f.Local.Stat(ctx, p)
}

func (f failingEnv) OpenFile(ctx context.Context, p string) (io.ReadCloser, error) {
	if f.openErr != nil {
		return nil, f.openErr
	}
	if f.readErr {
		return io.NopCloser(errReader{}), nil
	}
	return f.Local.OpenFile(ctx, p)
}

func TestTrackerErrors(t *testing.T) {
	l, dir := newLocal(t)
	p := filepath.Join(dir, "a")
	if err := os.WriteFile(p, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := NewTracker()
	tr.Record(p, contract.FileStat{Size: 99}, "old") // forces a re-hash
	for name, env := range map[string]failingEnv{
		"stat": {Local: l, statErr: errors.New("io")},
		"open": {Local: l, openErr: errors.New("busy")},
		"read": {Local: l, readErr: true},
	} {
		if _, _, err := tr.Check(bg, env, p); err == nil {
			t.Errorf("%s error swallowed", name)
		}
	}
}

func TestTrackerConcurrent(t *testing.T) {
	l, dir := newLocal(t)
	tr := NewTracker()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := filepath.Join(dir, strings.Repeat("f", i+1))
			_ = os.WriteFile(p, []byte("x"), 0o644)
			st, _ := l.Stat(bg, p)
			tr.Record(p, *st, DigestBytes([]byte("x")))
			_, _, _ = tr.Check(bg, l, p)
			tr.Forget(p)
		}()
	}
	wg.Wait()
	if len(tr.records) != 0 {
		t.Errorf("%d records left", len(tr.records))
	}
}
