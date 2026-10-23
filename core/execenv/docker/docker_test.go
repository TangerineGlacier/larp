package docker

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

var bg = context.Background()

func TestParseStatLine(t *testing.T) {
	st, err := parseStatLine("regular file|12|1700000000|644")
	if err != nil || st.Type != contract.TypeFile || st.Size != 12 || st.Mode != 0o644 || st.ModTime.Unix() != 1700000000 {
		t.Errorf("%+v %v", st, err)
	}
	if st, _ := parseStatLine("regular empty file|0|1|600"); st.Type != contract.TypeFile {
		t.Error("empty file")
	}
	if st, _ := parseStatLine("directory|4096|1|755"); st.Type != contract.TypeDir || !st.Mode.IsDir() {
		t.Errorf("dir %+v", st)
	}
	if st, _ := parseStatLine("fifo|0|1|644"); st.Type != contract.TypeOther {
		t.Error("fifo")
	}
	for _, bad := range []string{"", "a|b|c", "regular file|x|1|644", "regular file|1|1|999"} {
		if _, err := parseStatLine(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestParseDirEntries(t *testing.T) {
	out := []byte("f|10|b.txt\x00d|4096|a dir\x00l|7|link\x00p|0|pipe\x00junk\x00")
	got := parseDirEntries(out)
	want := []contract.DirEntry{
		{Name: "a dir", Type: contract.TypeDir},
		{Name: "b.txt", Type: contract.TypeFile, Size: 10},
		{Name: "link", Type: contract.TypeSymlink},
		{Name: "pipe", Type: contract.TypeOther},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if e := parseDirEntries(nil); e == nil || len(e) != 0 {
		t.Error("empty listing")
	}
}

func TestFsErrorAndResolvePath(t *testing.T) {
	cases := []struct {
		code   int
		stderr string
		is     error
		text   string
	}{
		{codeNotExist, "", fs.ErrNotExist, ""},
		{1, "cat: x: No such file or directory", fs.ErrNotExist, ""},
		{codePerm, "", fs.ErrPermission, ""},
		{1, "sh: x: Permission denied", fs.ErrPermission, ""},
		{codeIsDir, "", nil, "is a directory"},
		{codeNotDir, "", nil, "not a directory"},
		{9, "boom", nil, "exit status 9: boom"},
	}
	for _, c := range cases {
		err := fsError("op", "/p", c.code, c.stderr)
		if c.is != nil && !errors.Is(err, c.is) || c.text != "" && !strings.Contains(err.Error(), c.text) {
			t.Errorf("code %d %q: %v", c.code, c.stderr, err)
		}
	}
	d := &Env{cwd: "/work", home: "/root"}
	for in, want := range map[string]string{"a/b": "/work/a/b", "/x/../y": "/y", "~": "/root", "~/c": "/root/c", "../z": "/z"} {
		if got, err := d.ResolvePath(in); err != nil || got != want {
			t.Errorf("ResolvePath(%q) = %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "  ", "a\x00b"} {
		if _, err := d.ResolvePath(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := (&Env{cwd: "/w"}).ResolvePath("~"); err == nil {
		t.Error("~ without a home")
	}
	if d.CWD() != "/work" || d.OS() != "linux" || flag(true) != "1" || flag(false) != "0" {
		t.Error("accessors")
	}
}

// env returns an Env for the container named by LARP_TEST_DOCKER, rooted at a fresh
// directory inside the container.
func env(t *testing.T) *Env {
	t.Helper()
	c := os.Getenv("LARP_TEST_DOCKER")
	if c == "" {
		t.Skip("set LARP_TEST_DOCKER to a running container (see README) to test the Docker env")
	}
	probe, err := New(bg, c, "/")
	if err != nil {
		t.Fatal(err)
	}
	dir := path.Join(probe.tmp, "larp-docker-test-"+strings.ReplaceAll(t.Name(), "/", "_"))
	_, _, _, _ = probe.sh(bg, nil, `rm -rf -- "$1"; mkdir -p -- "$1"`, dir)
	t.Cleanup(func() { _, _, _, _ = probe.sh(bg, nil, `rm -rf -- "$1"`, dir) })
	d, err := New(bg, c, dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFilesInContainer(t *testing.T) {
	d := env(t)
	f := path.Join(d.CWD(), "sub", "a.txt")
	if err := d.WriteFile(bg, f, []byte("x"), contract.WriteOptions{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("write without parent: %v", err)
	}
	if err := d.WriteFile(bg, f, []byte("hello"), contract.WriteOptions{MkdirAll: true, Atomic: true, Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	if b, err := d.ReadFile(bg, f); err != nil || string(b) != "hello" {
		t.Fatalf("read %q %v", b, err)
	}
	st, err := d.Stat(bg, f)
	if err != nil || st.Type != contract.TypeFile || st.Size != 5 || st.Mode.Perm() != 0o600 {
		t.Errorf("stat %+v %v", st, err)
	}
	// An existing file keeps its mode, and writes go through a symlink to its target.
	if err := d.WriteFile(bg, f, []byte("again"), contract.WriteOptions{Atomic: true, Mode: 0o644}); err != nil {
		t.Fatal(err)
	}
	if st, _ := d.Stat(bg, f); st.Mode.Perm() != 0o600 {
		t.Errorf("mode changed to %v", st.Mode)
	}
	link := path.Join(d.CWD(), "link")
	if _, code, _, _ := d.sh(bg, nil, `ln -s "$1" "$2"`, f, link); code != 0 {
		t.Fatal("ln failed")
	}
	if err := d.WriteFile(bg, link, []byte("via link"), contract.WriteOptions{Atomic: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := d.ReadFile(bg, f); string(b) != "via link" {
		t.Errorf("target holds %q", b)
	}
	if real, err := d.Realpath(bg, path.Join(link)); err != nil || real != f {
		t.Errorf("realpath %q %v", real, err)
	}
	if real, err := d.Realpath(bg, path.Join(d.CWD(), "sub", "new", "x.go")); err != nil || real != path.Join(d.CWD(), "sub", "new", "x.go") {
		t.Errorf("realpath of a missing path %q %v", real, err)
	}
	entries, err := d.ReadDir(bg, d.CWD())
	if err != nil || len(entries) != 2 || entries[0].Name != "link" || entries[0].Type != contract.TypeSymlink || entries[1].Type != contract.TypeDir {
		t.Errorf("readdir %+v %v", entries, err)
	}
	rc, err := d.OpenFile(bg, f)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "via link" {
		t.Errorf("open %q", b)
	}
	// Errors.
	missing := path.Join(d.CWD(), "missing")
	if st, err := d.Stat(bg, missing); st != nil || err != nil {
		t.Errorf("stat missing %+v %v", st, err)
	}
	for name, err := range map[string]error{
		"read":    func() error { _, err := d.ReadFile(bg, missing); return err }(),
		"open":    func() error { _, err := d.OpenFile(bg, missing); return err }(),
		"readdir": func() error { _, err := d.ReadDir(bg, missing); return err }(),
		"remove":  d.Remove(bg, missing),
	} {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s of a missing path: %v", name, err)
		}
	}
	if _, err := d.ReadFile(bg, d.CWD()); err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("read a directory: %v", err)
	}
	if err := d.MkdirAll(bg, f); err == nil {
		t.Error("mkdir over a file")
	}
	if err := d.MkdirAll(bg, path.Join(d.CWD(), "x", "y")); err != nil {
		t.Error(err)
	}
	if err := d.Remove(bg, path.Join(d.CWD(), "x", "y")); err != nil {
		t.Error(err)
	}
	if err := d.Remove(bg, link); err != nil {
		t.Error(err)
	}
	if p, err := d.LookPath("sh"); err != nil || !strings.HasSuffix(p, "/sh") {
		t.Errorf("LookPath(sh) = %q %v", p, err)
	}
	if _, err := d.LookPath("no-such-program-xyz"); err == nil {
		t.Error("LookPath found a missing program")
	}
	tmp, err := d.CreateTemp(bg, "larp-*.log")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tmp.Write([]byte("spilled"))
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	if b, _ := d.ReadFile(bg, tmp.Path()); string(b) != "spilled" || !strings.HasSuffix(tmp.Path(), ".log") {
		t.Errorf("temp %s holds %q", tmp.Path(), b)
	}
	_ = d.Remove(bg, tmp.Path())
	if _, err := d.CreateTemp(bg, "a/b*"); err == nil {
		t.Error("pattern with a separator")
	}
}

func TestExecInContainer(t *testing.T) {
	d := env(t)
	var out, errOut strings.Builder
	res, err := d.Exec(bg, contract.ExecSpec{Shell: `echo "$GREETING from $(pwd)"; echo oops >&2; exit 3`},
		contract.ExecOptions{Env: []string{"GREETING=hi"}, OnStdout: func(b []byte) { out.Write(b) }, OnStderr: func(b []byte) { errOut.Write(b) }})
	if err != nil || res.ExitCode != 3 || out.String() != "hi from "+d.CWD()+"\n" || errOut.String() != "oops\n" {
		t.Errorf("%+v %v %q %q", res, err, out.String(), errOut.String())
	}
	out.Reset()
	if res, _ := d.Exec(bg, contract.ExecSpec{File: "cat"}, contract.ExecOptions{Stdin: []byte("in"), OnStdout: func(b []byte) { out.Write(b) }}); res.ExitCode != 0 || out.String() != "in" {
		t.Errorf("stdin %+v %q", res, out.String())
	}
	if res, _ := d.Exec(bg, contract.ExecSpec{Shell: "kill -9 $$"}, contract.ExecOptions{}); res.ExitCode != -1 || res.Signal != "killed" {
		t.Errorf("signal %+v", res)
	}
	if _, err := d.Exec(bg, contract.ExecSpec{}, contract.ExecOptions{}); err == nil {
		t.Error("empty spec")
	}
	if _, err := d.Exec(bg, contract.ExecSpec{Shell: "x", File: "y"}, contract.ExecOptions{}); err == nil {
		t.Error("both set")
	}
}

// TestExecKillsTreeInContainer: the docker client dying does not stop the container
// process, so cancellation must find and kill the whole tree inside the container.
func TestExecKillsTreeInContainer(t *testing.T) {
	d := env(t)
	defer func(g time.Duration) { killGrace = g }(killGrace)
	killGrace = 300 * time.Millisecond
	alive := func() string {
		out, _, _, _ := d.sh(bg, nil, `ps -eo args | grep -c "[s]leep 4242"`)
		return strings.TrimSpace(string(out))
	}
	for name, cmd := range map[string]string{
		"abort":           "sleep 4242 & sleep 4242",
		"ignores SIGTERM": "trap '' TERM; sleep 4242 & wait",
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(bg)
			done := make(chan contract.ExecResult, 1)
			go func() {
				res, _ := d.Exec(ctx, contract.ExecSpec{Shell: cmd}, contract.ExecOptions{})
				done <- res
			}()
			deadline := time.Now().Add(10 * time.Second)
			for alive() == "0" && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			cancel()
			select {
			case res := <-done:
				if !res.Aborted || res.ExitCode != -1 {
					t.Errorf("%+v", res)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Exec did not return")
			}
			if n := alive(); n != "0" {
				t.Errorf("%s sleep processes survived in the container", n)
			}
		})
	}
	res, _ := d.Exec(bg, contract.ExecSpec{Shell: "sleep 4242"}, contract.ExecOptions{Timeout: 300 * time.Millisecond})
	if !res.TimedOut || res.Aborted || alive() != "0" {
		t.Errorf("timeout %+v, %s left", res, alive())
	}
}

func TestNewErrors(t *testing.T) {
	c := os.Getenv("LARP_TEST_DOCKER")
	if c == "" {
		t.Skip("set LARP_TEST_DOCKER to a running container to test the Docker env")
	}
	if _, err := New(bg, c, "/no/such/dir"); err == nil {
		t.Error("missing cwd")
	}
	if _, err := New(bg, "larp-no-such-container", "/"); err == nil {
		t.Error("missing container")
	}
}
