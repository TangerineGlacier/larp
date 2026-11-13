package toolbin

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

const fakeBinary = "#!/bin/sh\necho \"fake 1.0\"\n"

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = zw.Close()
	return buf.Bytes()
}

func zipFile(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	return buf.Bytes()
}

func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// release serves one asset and counts the requests; it returns a manager pointed at it.
type release struct {
	hits atomic.Int32
	m    *Manager
	tool Tool
	ua   atomic.Value
}

func newRelease(t *testing.T, goos, goarch, assetName string, archive []byte, status func(n int32) int) *release {
	t.Helper()
	r := &release{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := r.hits.Add(1)
		r.ua.Store(req.Header.Get("User-Agent"))
		if want := "/o/r/releases/download/v1/" + assetName; req.URL.Path != want {
			http.Error(w, "no such asset "+req.URL.Path, http.StatusNotFound)
			return
		}
		if status != nil {
			if code := status(n); code != http.StatusOK {
				http.Error(w, "boom", code)
				return
			}
		}
		_, _ = w.Write(archive)
	}))
	t.Cleanup(srv.Close)
	r.tool = Tool{Name: "rg", Repo: "o/r", Tag: "v1", System: []string{"rg"}, Assets: map[string]Asset{goos + "/" + goarch: {assetName, digest(archive)}}}
	r.m = &Manager{
		Dir: filepath.Join(t.TempDir(), "bin"), BaseURL: srv.URL, GOOS: goos, GOARCH: goarch,
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
	}
	return r
}

func needUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
}

func TestEnsureDownloadsAndReuses(t *testing.T) {
	needUnix(t)
	t.Setenv("LARP_NO_DOWNLOAD", "")
	r := newRelease(t, "linux", "amd64", "rg-1-linux.tar.gz", tarGz(t, map[string]string{"rg-1/README": "docs", "rg-1/doc/rg.1": "man", "rg-1/rg": fakeBinary}), nil)
	r.m.GOOS, r.m.GOARCH = runtime.GOOS, runtime.GOARCH // run the fake binary here...
	r.tool.Assets = map[string]Asset{runtime.GOOS + "/" + runtime.GOARCH: r.tool.Assets["linux/amd64"]}
	// ...and serve the asset under the name the pin says.
	p, err := r.m.Ensure(context.Background(), r.tool)
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(r.m.Dir, "rg") {
		t.Errorf("path %s", p)
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("binary %v %v", st, err)
	}
	if ua, _ := r.ua.Load().(string); ua != "larp" {
		t.Errorf("User-Agent %q", ua)
	}
	// A second call reuses it; no download.
	if p2, err := r.m.Ensure(context.Background(), r.tool); err != nil || p2 != p || r.hits.Load() != 1 {
		t.Errorf("reuse: %s %v, %d downloads", p2, err, r.hits.Load())
	}
	// Nothing but the binary is left in the directory.
	entries, _ := os.ReadDir(r.m.Dir)
	if len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestEnsureUnpacksZipOnWindows(t *testing.T) {
	r := newRelease(t, "windows", "arm64", "rg-1-win.zip", zipFile(t, map[string]string{"rg-1/rg.exe": "MZ fake", "rg-1/other.txt": "x"}), nil)
	r.m.SkipVersionCheck = true
	p, err := r.m.Ensure(context.Background(), r.tool)
	if err != nil || filepath.Base(p) != "rg.exe" {
		t.Fatalf("%s %v", p, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "MZ fake" {
		t.Errorf("content %q", b)
	}
}

func TestEnsureRefusesAWrongChecksum(t *testing.T) {
	r := newRelease(t, "linux", "amd64", "rg-1.tar.gz", tarGz(t, map[string]string{"rg": fakeBinary}), nil)
	a := r.tool.Assets["linux/amd64"]
	a.SHA256 = strings.Repeat("0", 64)
	r.tool.Assets["linux/amd64"] = a
	_, err := r.m.Ensure(context.Background(), r.tool)
	if err == nil || !strings.Contains(err.Error(), "refusing rg-1.tar.gz") || !strings.Contains(err.Error(), "not the pinned") {
		t.Fatalf("%v", err)
	}
	if entries, _ := os.ReadDir(r.m.Dir); len(entries) != 0 {
		t.Errorf("the refused download left files: %v", entries)
	}
}

func TestEnsureOffline(t *testing.T) {
	r := newRelease(t, "linux", "amd64", "rg-1.tar.gz", tarGz(t, map[string]string{"rg": fakeBinary}), nil)
	for _, v := range []string{"1", "true", "YES"} {
		t.Setenv("LARP_NO_DOWNLOAD", v)
		if _, err := r.m.Ensure(context.Background(), r.tool); !errors.Is(err, ErrOffline) {
			t.Errorf("LARP_NO_DOWNLOAD=%s: %v", v, err)
		}
	}
	if r.hits.Load() != 0 {
		t.Error("downloaded although downloads were off")
	}
	t.Setenv("LARP_NO_DOWNLOAD", "0")
	if Offline() {
		t.Error(`"0" should not switch downloads off`)
	}
	// A binary that is already there is still used.
	t.Setenv("LARP_NO_DOWNLOAD", "1")
	r.m.LookPath = func(string) (string, error) { return "/usr/bin/rg", nil }
	if p, err := r.m.Ensure(context.Background(), r.tool); err != nil || p != "/usr/bin/rg" {
		t.Errorf("%s %v", p, err)
	}
}

func TestFindOrder(t *testing.T) {
	dir := t.TempDir()
	m := &Manager{Dir: dir, LookPath: func(name string) (string, error) {
		if name == "fdfind" {
			return "/usr/bin/fdfind", nil
		}
		return "", errors.New("no")
	}}
	if got := m.Find(Fd); got != "/usr/bin/fdfind" { // the system command wins, under any of its names
		t.Errorf("%q", got)
	}
	m.LookPath = func(string) (string, error) { return "", errors.New("no") }
	if got := m.Find(Fd); got != "" {
		t.Errorf("found %q with nothing installed", got)
	}
	name := "fd"
	if runtime.GOOS == "windows" {
		name = "fd.exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := m.Find(Fd); got != filepath.Join(dir, name) {
		t.Errorf("%q", got)
	}
}

func TestEnsureFailures(t *testing.T) {
	needUnix(t)
	t.Setenv("LARP_NO_DOWNLOAD", "")
	ctx := context.Background()
	good := tarGz(t, map[string]string{"rg": fakeBinary})

	// No pinned asset for the platform: no binary of another architecture is tried.
	r := newRelease(t, "linux", "amd64", "rg-1.tar.gz", good, nil)
	r.m.GOARCH = "386"
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "no pinned download for linux/386") {
		t.Errorf("%v", err)
	}
	// 404: no retry.
	r = newRelease(t, "linux", "amd64", "rg-1.tar.gz", good, func(int32) int { return http.StatusNotFound })
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "HTTP 404") || r.hits.Load() != 1 {
		t.Errorf("404: %v after %d requests", err, r.hits.Load())
	}
	// A server error is retried once.
	r = newRelease(t, runtime.GOOS, runtime.GOARCH, "rg-1.tar.gz", good, func(n int32) int {
		if n == 1 {
			return http.StatusBadGateway
		}
		return http.StatusOK
	})
	if _, err := r.m.Ensure(ctx, r.tool); err != nil || r.hits.Load() != 2 {
		t.Errorf("retry: %v after %d requests", err, r.hits.Load())
	}
	// The archive lacks the binary.
	r = newRelease(t, "linux", "amd64", "rg-1.tar.gz", tarGz(t, map[string]string{"README": "x"}), nil)
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "rg is not in the archive") {
		t.Errorf("%v", err)
	}
	// Only a regular file counts: a directory or link named rg is not the binary.
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	_ = tw.WriteHeader(&tar.Header{Name: "rg", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	_ = tw.Close()
	_ = zw.Close()
	r = newRelease(t, "linux", "amd64", "rg-1.tar.gz", buf.Bytes(), nil)
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "not in the archive") {
		t.Errorf("symlink: %v", err)
	}
	// A broken archive.
	r = newRelease(t, "linux", "amd64", "rg-1.tar.gz", []byte("not gzip"), nil)
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "unpacking") {
		t.Errorf("garbage: %v", err)
	}
	// A binary that does not run is not installed.
	r = newRelease(t, runtime.GOOS, runtime.GOARCH, "rg-1.tar.gz", tarGz(t, map[string]string{"rg": "not a program"}), nil)
	if _, err := r.m.Ensure(ctx, r.tool); err == nil || !strings.Contains(err.Error(), "does not run") {
		t.Errorf("broken binary: %v", err)
	}
	if entries, _ := os.ReadDir(r.m.Dir); len(entries) != 0 {
		t.Errorf("a binary that does not run was left behind: %v", entries)
	}
	// A cancelled context stops the download.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	r = newRelease(t, "linux", "amd64", "rg-1.tar.gz", good, nil)
	if _, err := r.m.Ensure(cctx, r.tool); err == nil {
		t.Error("a cancelled download succeeded")
	}
}

func TestCopyLimited(t *testing.T) {
	var sink bytes.Buffer
	if n, err := copyLimited(&sink, strings.NewReader("12345"), 5); err != nil || n != 5 {
		t.Errorf("%d %v", n, err)
	}
	if _, err := copyLimited(&sink, strings.NewReader("123456"), 5); err == nil {
		t.Error("an oversize source was accepted")
	}
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("LARP_HOME", "/custom/home")
	if d, err := DefaultDir(); err != nil || d != filepath.Join("/custom/home", "bin") {
		t.Errorf("%s %v", d, err)
	}
	t.Setenv("LARP_HOME", "")
	if d, err := DefaultDir(); err != nil || !strings.HasSuffix(d, filepath.Join(".larp", "bin")) {
		t.Errorf("%s %v", d, err)
	}
}

// The pinned table is complete and consistent.
func TestPinnedTable(t *testing.T) {
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	platforms := []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64", "windows/arm64", "windows/amd64"}
	for _, tool := range []Tool{Ripgrep, Fd} {
		version := strings.TrimPrefix(tool.Tag, "v")
		if len(tool.Assets) != len(platforms) {
			t.Errorf("%s has %d assets", tool.Name, len(tool.Assets))
		}
		seen := map[string]bool{}
		for _, p := range platforms {
			a, ok := tool.Assets[p]
			if !ok {
				t.Errorf("%s: no asset for %s", tool.Name, p)
				continue
			}
			if !hex64.MatchString(a.SHA256) || seen[a.SHA256] || !strings.Contains(a.Name, version) {
				t.Errorf("%s %s: %+v", tool.Name, p, a)
			}
			seen[a.SHA256] = true
			if strings.HasPrefix(p, "windows") != strings.HasSuffix(a.Name, ".zip") || (strings.HasPrefix(p, "linux") && !strings.Contains(a.Name, "musl")) {
				t.Errorf("%s %s: unexpected asset %s", tool.Name, p, a.Name)
			}
			arch := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[p[strings.Index(p, "/")+1:]]
			if !strings.Contains(a.Name, arch) {
				t.Errorf("%s %s: %s is for another architecture", tool.Name, p, a.Name)
			}
		}
	}
	if Ripgrep.Tag != RipgrepVersion || Fd.Tag != "v"+FdVersion {
		t.Error("the tags and the version constants disagree")
	}
}

// With LARP_TEST_NETWORK=1 the real asset for this platform is downloaded and checked against the pin.
func TestRealDownload(t *testing.T) {
	if os.Getenv("LARP_TEST_NETWORK") != "1" {
		t.Skip("set LARP_TEST_NETWORK=1 to download the pinned release for this platform")
	}
	t.Setenv("LARP_NO_DOWNLOAD", "")
	for _, tool := range []Tool{Ripgrep, Fd} {
		m := &Manager{Dir: t.TempDir(), LookPath: func(string) (string, error) { return "", errors.New("no") }}
		p, err := m.Ensure(context.Background(), tool)
		if err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		t.Logf("%s installed at %s", tool.Name, p)
	}
}
