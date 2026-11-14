package builtin

import (
	"archive/tar"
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
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/toolbin"
)

// remoteEnv is an environment that is not the local machine, with a PATH of its own.
type remoteEnv struct {
	contract.ExecEnv
	path map[string]string
}

func (r remoteEnv) LookPath(name string) (string, error) {
	if p, ok := r.path[name]; ok {
		return p, nil
	}
	return "", errors.New("not found")
}

func resetBins(t *testing.T, m *toolbin.Manager) {
	t.Helper()
	old := bins
	bins = m
	warned.Range(func(k, _ any) bool { warned.Delete(k); return true })
	t.Cleanup(func() {
		bins = old
		warned.Range(func(k, _ any) bool { warned.Delete(k); return true })
	})
}

func TestResolveBinaryPrefersTheEnvironmentsPath(t *testing.T) {
	te := newEnv(t)
	resetBins(t, &toolbin.Manager{Dir: t.TempDir()})
	tc := *te.tc
	tc.Env = remoteEnv{ExecEnv: te.tc.Env, path: map[string]string{"rg": "/usr/local/bin/rg", "fdfind": "/usr/bin/fdfind"}}
	if p, ok := resolveBinary(context.Background(), &tc, toolbin.Ripgrep); !ok || p != "/usr/local/bin/rg" {
		t.Errorf("rg: %q %v", p, ok)
	}
	if p, ok := resolveBinary(context.Background(), &tc, toolbin.Fd); !ok || p != "/usr/bin/fdfind" { // Debian's name for fd
		t.Errorf("fd: %q %v", p, ok)
	}
}

func TestResolveBinaryNeverDownloadsForARemoteEnvironment(t *testing.T) {
	te := newEnv(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	resetBins(t, &toolbin.Manager{Dir: t.TempDir(), BaseURL: srv.URL})
	t.Setenv("LARP_NO_DOWNLOAD", "")
	tc := *te.tc
	tc.Env = remoteEnv{ExecEnv: te.tc.Env}
	if p, ok := resolveBinary(context.Background(), &tc, toolbin.Ripgrep); ok || p != "" {
		t.Errorf("%q %v", p, ok)
	}
	if hits.Load() != 0 || len(te.updates) != 0 {
		t.Errorf("%d downloads, %d updates", hits.Load(), len(te.updates))
	}
}

// skipUnlessLocal skips a test of downloads and the fallback warning, which only a local ExecEnv has;
// the docker job's container brings its own rg.
func skipUnlessLocal(t *testing.T) {
	t.Helper()
	if os.Getenv("LARP_TEST_DOCKER") != "" {
		t.Skip("downloads are for a local ExecEnv")
	}
}

func TestResolveBinaryDownloadsForTheLocalMachine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	skipUnlessLocal(t)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	body := "#!/bin/sh\necho 'ripgrep 0.0'\n"
	_ = tw.WriteHeader(&tar.Header{Name: "rg-x/rg", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	_ = zw.Close()
	sum := sha256.Sum256(buf.Bytes())
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	fake := toolbin.Tool{
		Name: "rg", Repo: "o/r", Tag: "1", System: []string{"rg"},
		Assets: map[string]toolbin.Asset{runtime.GOOS + "/" + runtime.GOARCH: {Name: "rg.tar.gz", SHA256: hex.EncodeToString(sum[:])}},
	}
	te := newEnv(t)
	resetBins(t, &toolbin.Manager{Dir: filepath.Join(t.TempDir(), "bin"), BaseURL: srv.URL})
	t.Setenv("LARP_NO_DOWNLOAD", "")
	t.Setenv("PATH", t.TempDir()) // no rg anywhere
	p, ok := resolveBinary(context.Background(), te.tc, fake)
	if !ok || !strings.HasSuffix(p, string(filepath.Separator)+"bin"+string(filepath.Separator)+"rg") || hits.Load() != 1 {
		t.Fatalf("%q %v, %d downloads", p, ok, hits.Load())
	}
	// The next call finds the installed copy.
	if p2, ok := resolveBinary(context.Background(), te.tc, fake); !ok || p2 != p || hits.Load() != 1 {
		t.Errorf("second call: %q %v, %d downloads", p2, ok, hits.Load())
	}
	if len(te.updates) != 0 {
		t.Errorf("a successful download reported %v", te.updates)
	}
	// BackendRipgrep and Auto both use it; Go never does.
	if b, path := chooseBackend(context.Background(), te.tc, BackendAuto, fake); b != BackendRipgrep || path != p {
		t.Errorf("auto: %s %q", b, path)
	}
	if b, _ := chooseBackend(context.Background(), te.tc, BackendGo, fake); b != BackendGo {
		t.Errorf("go: %s", b)
	}
}

func TestResolveBinaryFallsBackAndWarnsOnce(t *testing.T) {
	skipUnlessLocal(t)
	te := newEnv(t)
	resetBins(t, &toolbin.Manager{Dir: t.TempDir()})
	t.Setenv("LARP_NO_DOWNLOAD", "1")
	t.Setenv("PATH", t.TempDir())
	for i := 0; i < 3; i++ {
		if _, ok := resolveBinary(context.Background(), te.tc, toolbin.Ripgrep); ok {
			t.Fatal("found a binary")
		}
	}
	if len(te.updates) != 1 || te.updates[0].Kind != contract.UpdateProgress ||
		!strings.Contains(te.updates[0].Message, "rg is not available") || !strings.Contains(te.updates[0].Message, "LARP_NO_DOWNLOAD") {
		t.Fatalf("updates %+v", te.updates)
	}
	// Each tool reports separately, once.
	resolveBinary(context.Background(), te.tc, toolbin.Fd)
	resolveBinary(context.Background(), te.tc, toolbin.Fd)
	if len(te.updates) != 2 {
		t.Errorf("%d updates", len(te.updates))
	}
	// Auto then falls back to the Go walker; Ripgrep insists and lets the exec fail clearly.
	if b, _ := chooseBackend(context.Background(), te.tc, BackendAuto, toolbin.Ripgrep); b != BackendGo {
		t.Errorf("auto: %s", b)
	}
	if b, p := chooseBackend(context.Background(), te.tc, BackendRipgrep, toolbin.Ripgrep); b != BackendRipgrep || p != "rg" {
		t.Errorf("rg: %s %q", b, p)
	}
	// A call with no Update callback or a cancelled context stays quiet.
	warned.Delete("rg")
	quiet := *te.tc
	quiet.Update = nil
	resolveBinary(context.Background(), &quiet, toolbin.Ripgrep)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resolveBinary(ctx, te.tc, toolbin.Ripgrep)
	if len(te.updates) != 2 {
		t.Errorf("%d updates after quiet calls", len(te.updates))
	}
}
