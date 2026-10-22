package execenv

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

func TestMain(m *testing.M) {
	if os.Getenv("LARP_EXECENV_HELPER") == "ignore-term" {
		ignoreTermHelper()
		return
	}
	larptest.VerifyNoLeaks(m)
}

// ignoreTermHelper runs when the test binary is started as a helper process: it ignores
// SIGTERM, writes its PID to $LARP_HELPER_PIDFILE, and sleeps, so tests can check that
// Exec escalates to SIGKILL.
func ignoreTermHelper() {
	signal.Ignore(syscall.SIGTERM)
	if p := os.Getenv("LARP_HELPER_PIDFILE"); p != "" {
		_ = os.WriteFile(p, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

var bg = context.Background()

func newLocal(t *testing.T) (*Local, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	return l, dir
}

func TestNewLocal(t *testing.T) {
	l, dir := newLocal(t)
	if l.CWD() != dir || l.OS() != runtime.GOOS {
		t.Errorf("cwd %s os %s", l.CWD(), l.OS())
	}
	if _, err := NewLocal(filepath.Join(dir, "missing")); err == nil {
		t.Error("accepted a missing cwd")
	}
	f := filepath.Join(dir, "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocal(f); err == nil {
		t.Error("accepted a file as cwd")
	}
	wd, _ := os.Getwd()
	rel, err := NewLocal(".")
	if err != nil || rel.CWD() != wd {
		t.Errorf("relative cwd = %v, %v", rel, err)
	}
}

func TestResolvePath(t *testing.T) {
	l, dir := newLocal(t)
	l.home = filepath.Join(dir, "home")
	tests := map[string]string{
		"a.go":                                   filepath.Join(dir, "a.go"),
		"./src/../b.go":                          filepath.Join(dir, "b.go"),
		"~":                                      l.home,
		"~/notes.md":                             filepath.Join(l.home, "notes.md"),
		"sub//dir/":                              filepath.Join(dir, "sub", "dir"),
		"../outside":                             filepath.Join(filepath.Dir(dir), "outside"),
		"~user/not-home":                         filepath.Join(dir, "~user", "not-home"),
		filepath.Join(dir, "x", "..", "abs.txt"): filepath.Join(dir, "abs.txt"),
	}
	for in, want := range tests {
		got, err := l.ResolvePath(in)
		if err != nil || got != want {
			t.Errorf("ResolvePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "a\x00b"} {
		if _, err := l.ResolvePath(bad); err == nil {
			t.Errorf("ResolvePath(%q) accepted", bad)
		}
	}
	l.home = ""
	if _, err := l.ResolvePath("~/x"); err == nil {
		t.Error("~ expanded without a home directory")
	}
}

func TestResolvePathWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows path forms")
	}
	l, dir := newLocal(t)
	l.home = `C:\Users\me`
	cases := map[string]string{
		`src/a.go`:      filepath.Join(dir, "src", "a.go"),
		`src\a.go`:      filepath.Join(dir, "src", "a.go"),
		`~\x`:           `C:\Users\me\x`,
		`D:\data\f.txt`: `D:\data\f.txt`,
	}
	for in, want := range cases {
		if got, err := l.ResolvePath(in); err != nil || got != want {
			t.Errorf("ResolvePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := l.ResolvePath(`C:relative`); err == nil {
		t.Error("drive-relative path accepted")
	}
}

func TestRealpath(t *testing.T) {
	l, dir := newLocal(t)
	target := filepath.Join(dir, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cases := map[string]string{
		link:                                   target,
		filepath.Join(link, "new.txt"):         filepath.Join(target, "new.txt"),
		filepath.Join(link, "a", "b", "c.txt"): filepath.Join(target, "a", "b", "c.txt"),
		filepath.Join(dir, "plain", "missing.txt"): filepath.Join(dir, "plain", "missing.txt"),
	}
	for in, want := range cases {
		got, err := l.Realpath(bg, in)
		if err != nil || got != want {
			t.Errorf("Realpath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestReadWriteAtomic(t *testing.T) {
	l, dir := newLocal(t)
	p := filepath.Join(dir, "deep", "nested", "f.txt")
	if err := l.WriteFile(bg, p, []byte("one"), contract.WriteOptions{Atomic: true}); err == nil {
		t.Error("wrote into a missing directory without MkdirAll")
	}
	if err := l.WriteFile(bg, p, []byte("one"), contract.WriteOptions{Atomic: true, MkdirAll: true}); err != nil {
		t.Fatal(err)
	}
	got, err := l.ReadFile(bg, p)
	if err != nil || string(got) != "one" {
		t.Fatalf("read %q %v", got, err)
	}
	st, _ := os.Stat(p)
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o644 {
		t.Errorf("new file mode = %v, want 0644", st.Mode().Perm())
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(p, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.WriteFile(bg, p, []byte("two"), contract.WriteOptions{Atomic: true}); err != nil {
		t.Fatal(err)
	}
	st, _ = os.Stat(p)
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o750 {
		t.Errorf("existing mode not kept: %v", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
	if err := l.WriteFile(bg, p, []byte("three"), contract.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "three" {
		t.Errorf("non-atomic write = %q", b)
	}
	newMode := filepath.Join(dir, "x.sh")
	if err := l.WriteFile(bg, newMode, []byte("#!"), contract.WriteOptions{Mode: 0o700}); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(newMode); runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("Mode option ignored: %v", st.Mode().Perm())
	}
	if err := l.WriteFile(bg, dir, []byte("x"), contract.WriteOptions{Atomic: true}); err == nil {
		t.Error("wrote over a directory")
	}
}

func TestAtomicWriteFailureLeavesOriginalIntact(t *testing.T) {
	l, dir := newLocal(t)
	p := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(p, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	renameFile = func(string, string) error { return errors.New("simulated crash before rename") }
	defer func() { renameFile = os.Rename }()
	if err := l.WriteFile(bg, p, []byte("replacement"), contract.WriteOptions{Atomic: true}); err == nil {
		t.Fatal("write succeeded despite failed rename")
	}
	if b, _ := os.ReadFile(p); string(b) != "original" {
		t.Errorf("original changed: %q", b)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("temp file not cleaned up: %v", entries)
	}
}

func TestRenameRetry(t *testing.T) {
	calls := 0
	var slept []time.Duration
	renameFile = func(string, string) error {
		calls++
		if calls < 3 {
			return &os.LinkError{Op: "rename", Err: fs.ErrPermission}
		}
		return nil
	}
	sleep = func(d time.Duration) { slept = append(slept, d) }
	defer func() { renameFile, sleep = os.Rename, time.Sleep }()
	err := renameWithRetry("a", "b")
	if runtime.GOOS == "windows" {
		if err != nil || calls != 3 || len(slept) != 2 || slept[1] != 2*slept[0] {
			t.Errorf("windows retry: err %v calls %d slept %v", err, calls, slept)
		}
		return
	}
	if err == nil || calls != 1 {
		t.Errorf("non-windows must not retry: err %v calls %d", err, calls)
	}
	// Persistent failure on Windows gives up after 5 attempts; elsewhere after 1.
	calls = 0
	renameFile = func(string, string) error { calls++; return &os.LinkError{Op: "rename", Err: fs.ErrPermission} }
	if err := renameWithRetry("a", "b"); err == nil || calls != 1 {
		t.Errorf("err %v calls %d", err, calls)
	}
}

func TestWriteThroughSymlinkKeepsLink(t *testing.T) {
	l, dir := newLocal(t)
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := l.WriteFile(bg, link, []byte("new"), contract.WriteOptions{Atomic: true}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(link)
	if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a regular file")
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target = %q", b)
	}
}

func TestStatReadDirOpen(t *testing.T) {
	l, dir := newLocal(t)
	if st, err := l.Stat(bg, filepath.Join(dir, "nope")); st != nil || err != nil {
		t.Errorf("missing: %v %v", st, err)
	}
	f := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(f, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.MkdirAll(bg, filepath.Join(dir, "a", "deeper")); err != nil {
		t.Fatal(err)
	}
	st, err := l.Stat(bg, f)
	if err != nil || st.Type != contract.TypeFile || st.Size != 5 || st.ModTime.IsZero() {
		t.Errorf("stat = %+v %v", st, err)
	}
	if st, _ := l.Stat(bg, dir); st.Type != contract.TypeDir {
		t.Errorf("dir type = %s", st.Type)
	}
	hasLink := os.Symlink(f, filepath.Join(dir, "c.lnk")) == nil
	entries, err := l.ReadDir(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]contract.DirEntry{}
	for _, e := range entries {
		got[e.Name] = e
	}
	if got["a"].Type != contract.TypeDir || got["b.txt"].Type != contract.TypeFile || got["b.txt"].Size != 5 || got["a"].Size != 0 {
		t.Errorf("entries = %+v", entries)
	}
	if hasLink && got["c.lnk"].Type != contract.TypeSymlink {
		t.Errorf("symlink entry = %+v", got["c.lnk"])
	}
	if _, err := l.ReadDir(bg, f); err == nil {
		t.Error("ReadDir on a file succeeded")
	}
	rc, err := l.OpenFile(bg, f)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "12345" {
		t.Errorf("OpenFile read %q", b)
	}
	if _, err := l.OpenFile(bg, filepath.Join(dir, "nope")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("OpenFile missing err = %v", err)
	}
	if _, err := l.ReadFile(bg, filepath.Join(dir, "nope")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadFile missing err = %v", err)
	}
	if err := l.Remove(bg, f); err != nil {
		t.Fatal(err)
	}
	if st, _ := l.Stat(bg, f); st != nil {
		t.Error("Remove did not remove")
	}
}

func TestStatPermissionError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	l, dir := newLocal(t)
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755) //nolint:errcheck
	if _, err := l.Stat(bg, filepath.Join(locked, "x")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("err = %v, want permission error", err)
	}
	if err := l.WriteFile(bg, filepath.Join(locked, "x"), []byte("x"), contract.WriteOptions{}); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("write err = %v", err)
	}
	if _, err := l.Realpath(bg, filepath.Join(locked, "a", "b")); err == nil {
		t.Error("Realpath through an unreadable dir succeeded")
	}
}

func TestLookPathAndTemp(t *testing.T) {
	l, _ := newLocal(t)
	if _, err := l.LookPath("definitely-not-a-real-binary-xyz"); err == nil {
		t.Error("found a fake binary")
	}
	go1 := "go"
	if _, err := l.LookPath(go1); err != nil {
		t.Errorf("go not found: %v", err)
	}
	l.tempDir = t.TempDir()
	tf, err := l.CreateTemp(bg, "larp-*.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tf.Write([]byte("out")); err != nil {
		t.Fatal(err)
	}
	if err := tf.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(tf.Path()), "larp-") {
		t.Errorf("temp path %s", tf.Path())
	}
	if b, _ := os.ReadFile(tf.Path()); string(b) != "out" {
		t.Errorf("temp content %q", b)
	}
	l.tempDir = filepath.Join(l.tempDir, "missing")
	if _, err := l.CreateTemp(bg, "x"); err == nil {
		t.Error("CreateTemp in a missing dir succeeded")
	}
}

func TestCancelledContext(t *testing.T) {
	l, dir := newLocal(t)
	ctx, cancel := context.WithCancel(bg)
	cancel()
	p := filepath.Join(dir, "x")
	checks := map[string]error{}
	_, checks["ReadFile"] = l.ReadFile(ctx, p)
	_, checks["OpenFile"] = l.OpenFile(ctx, p)
	checks["WriteFile"] = l.WriteFile(ctx, p, nil, contract.WriteOptions{})
	_, checks["Stat"] = l.Stat(ctx, p)
	_, checks["ReadDir"] = l.ReadDir(ctx, dir)
	checks["MkdirAll"] = l.MkdirAll(ctx, p)
	checks["Remove"] = l.Remove(ctx, p)
	_, checks["Realpath"] = l.Realpath(ctx, p)
	_, checks["CreateTemp"] = l.CreateTemp(ctx, "x")
	_, checks["Exec"] = l.Exec(ctx, contract.ExecSpec{Shell: "true"}, contract.ExecOptions{})
	for name, err := range checks {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s with cancelled ctx: %v", name, err)
		}
	}
}
