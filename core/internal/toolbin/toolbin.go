package toolbin

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Pinned releases. Each asset's SHA-256 is the digest GitHub shows for it, checked against a
// download when it was pinned. Bumping a version means replacing every digest below.
const (
	// RipgrepVersion is the pinned ripgrep release (tag "15.2.0").
	RipgrepVersion = "15.2.0"
	// FdVersion is the pinned fd release (tag "v10.5.2").
	FdVersion = "10.5.2"
)

// Asset is one release file and the SHA-256 it must have.
type Asset struct {
	Name   string
	SHA256 string
}

// Tool describes a downloadable tool.
type Tool struct {
	// Name is the command ("rg" or "fd").
	Name string
	// Repo is the GitHub repository, Tag the release tag.
	Repo, Tag string
	// System lists the command names tried on the PATH before downloading.
	System []string
	// Assets maps "goos/goarch" to the release file for that platform.
	Assets map[string]Asset
}

// Ripgrep and Fd are the pinned tools. Only x64 and arm64 are listed, and Linux uses the static
// musl builds; other platforms get an error rather than a binary of another architecture.
var (
	Ripgrep = Tool{Name: "rg", Repo: "BurntSushi/ripgrep", Tag: RipgrepVersion, System: []string{"rg"}, Assets: map[string]Asset{
		"darwin/arm64":  {"ripgrep-15.2.0-aarch64-apple-darwin.tar.gz", "3750b2e93f37e0c692657da574d7019a101c0084da05a790c83fd335bad973e4"},
		"darwin/amd64":  {"ripgrep-15.2.0-x86_64-apple-darwin.tar.gz", "af7825fcc69a2afc7a7aea55fc9af90e26421d8f20fe59df32e233c0b8a231c1"},
		"linux/arm64":   {"ripgrep-15.2.0-aarch64-unknown-linux-musl.tar.gz", "800b1e7206afe799dfb5a6901f23147cfaabe0e52210538100f61e86e1740915"},
		"linux/amd64":   {"ripgrep-15.2.0-x86_64-unknown-linux-musl.tar.gz", "33e15bcf1624b25cdd2a55813a47a2f95dbe126268203e76aa6a585d1e7b149c"},
		"windows/arm64": {"ripgrep-15.2.0-aarch64-pc-windows-msvc.zip", "e4abca10c3a64ebea742667dd7009449d49403db5460dd6873e389fa2945360f"},
		"windows/amd64": {"ripgrep-15.2.0-x86_64-pc-windows-msvc.zip", "71b2fef860abe467217a538ff31de02f5258807c0129f771846f87bd029aafc5"},
	}}
	Fd = Tool{Name: "fd", Repo: "sharkdp/fd", Tag: "v" + FdVersion, System: []string{"fd", "fdfind"}, Assets: map[string]Asset{
		"darwin/arm64":  {"fd-v10.5.2-aarch64-apple-darwin.tar.gz", "81bf98a16d3d7230e4a9123fcede243d71ea31a577113476ed43f1cdf4773162"},
		"darwin/amd64":  {"fd-v10.5.2-x86_64-apple-darwin.tar.gz", "0f02e6000a8c896cd254cf4dccc7da1e604e77a32c6783609eed5e4cb07785e3"},
		"linux/arm64":   {"fd-v10.5.2-aarch64-unknown-linux-musl.tar.gz", "63ea52cb31586e6d98efa2f06d73d542f16c7d0c4af0f07b579aaf9714cf907a"},
		"linux/amd64":   {"fd-v10.5.2-x86_64-unknown-linux-musl.tar.gz", "7e2d07fa2b8807642aaec67b7e2972a9fbe4db26fcb340a7372392db42b26694"},
		"windows/arm64": {"fd-v10.5.2-aarch64-pc-windows-msvc.zip", "0ee570ad513e6e1909642dbd79bf7177cf3457652e912c27726582c0f49df86e"},
		"windows/amd64": {"fd-v10.5.2-x86_64-pc-windows-msvc.zip", "7edac75ef96b7e9a01ebb251a21ee86ea365a09adcfb865f1ec3346a906153b6"},
	}}
)

// Download limits.
const (
	maxArchiveBytes = 64 << 20
	maxBinaryBytes  = 128 << 20
	downloadTimeout = 2 * time.Minute
)

// ErrOffline is returned when downloads are switched off (LARP_NO_DOWNLOAD).
var ErrOffline = errors.New("downloads are disabled (LARP_NO_DOWNLOAD is set)")

// Manager finds and installs tools. The zero value uses the real system; tests replace the fields.
type Manager struct {
	// Dir is where downloaded binaries live; "" means $LARP_HOME/bin (default ~/.larp/bin).
	Dir string
	// BaseURL is the release host; "" means https://github.com.
	BaseURL string
	// Client downloads; nil means a client with a timeout.
	Client *http.Client
	// GOOS and GOARCH override the platform.
	GOOS, GOARCH string
	// LookPath finds a command on the PATH; nil means exec.LookPath.
	LookPath func(string) (string, error)
	// SkipVersionCheck skips running the installed binary with --version.
	SkipVersionCheck bool

	mu sync.Mutex
}

// Offline reports whether LARP_NO_DOWNLOAD asks for no downloads (1, true or yes).
func Offline() bool {
	switch strings.ToLower(os.Getenv("LARP_NO_DOWNLOAD")) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// DefaultDir is $LARP_HOME/bin, or ~/.larp/bin.
func DefaultDir() (string, error) {
	if h := os.Getenv("LARP_HOME"); h != "" {
		return filepath.Join(h, "bin"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("toolbin: no home directory for the binaries: %w", err)
	}
	return filepath.Join(home, ".larp", "bin"), nil
}

// Find returns a usable binary for t without downloading: one on the PATH, then one this package
// installed earlier. It returns "" when there is none.
func (m *Manager) Find(t Tool) string {
	look := m.LookPath
	if look == nil {
		look = exec.LookPath
	}
	for _, name := range t.System {
		if p, err := look(name); err == nil {
			return p
		}
	}
	if dir, err := m.dir(); err == nil {
		if p := filepath.Join(dir, m.binaryName(t)); isFile(p) {
			return p
		}
	}
	return ""
}

// Ensure returns a binary for t: one on the PATH, one installed earlier, or the pinned release
// downloaded now into the binary directory. It fails with ErrOffline when a download is needed and
// switched off, and with a descriptive error when the platform has no pinned asset, the download fails,
// or its SHA-256 differs from the pinned one (the file is then discarded).
func (m *Manager) Ensure(ctx context.Context, t Tool) (string, error) {
	if p := m.Find(t); p != "" {
		return p, nil
	}
	if Offline() {
		return "", fmt.Errorf("%s is not installed: %w", t.Name, ErrOffline)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.Find(t); p != "" { // another caller installed it meanwhile
		return p, nil
	}
	return m.install(ctx, t)
}

func (m *Manager) dir() (string, error) {
	if m.Dir != "" {
		return m.Dir, nil
	}
	return DefaultDir()
}

func (m *Manager) platform() (string, string) {
	goos, goarch := m.GOOS, m.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

func (m *Manager) binaryName(t Tool) string {
	if goos, _ := m.platform(); goos == "windows" {
		return t.Name + ".exe"
	}
	return t.Name
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func (m *Manager) install(ctx context.Context, t Tool) (string, error) {
	goos, goarch := m.platform()
	asset, ok := t.Assets[goos+"/"+goarch]
	if !ok {
		return "", fmt.Errorf("%s has no pinned download for %s/%s; install it and put it on the PATH", t.Name, goos, goarch)
	}
	dir, err := m.dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("toolbin: %w", err)
	}
	base := m.BaseURL
	if base == "" {
		base = "https://github.com"
	}
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(base, "/"), t.Repo, t.Tag, asset.Name)

	archive, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", fmt.Errorf("toolbin: %w", err)
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	sum, err := m.fetch(ctx, url, archive)
	if err != nil {
		return "", fmt.Errorf("downloading %s: %w", asset.Name, err)
	}
	if !strings.EqualFold(sum, asset.SHA256) {
		return "", fmt.Errorf("refusing %s: its SHA-256 is %s, not the pinned %s", asset.Name, sum, asset.SHA256)
	}

	want := m.binaryName(t)
	out, err := os.CreateTemp(dir, ".binary-*")
	if err != nil {
		return "", fmt.Errorf("toolbin: %w", err)
	}
	outName := out.Name()
	defer os.Remove(outName) // gone after the rename; cleans up on failure
	extract := extractTarGz
	if strings.HasSuffix(asset.Name, ".zip") {
		extract = extractZip
	}
	if err := extract(archive.Name(), want, out); err != nil {
		out.Close()
		return "", fmt.Errorf("unpacking %s: %w", asset.Name, err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("toolbin: %w", err)
	}
	if err := os.Chmod(outName, 0o755); err != nil {
		return "", fmt.Errorf("toolbin: %w", err)
	}
	if !m.SkipVersionCheck {
		vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if msg, err := exec.CommandContext(vctx, outName, "--version").CombinedOutput(); err != nil {
			return "", fmt.Errorf("the downloaded %s does not run: %w (%s)", t.Name, err, strings.TrimSpace(string(msg)))
		}
	}
	final := filepath.Join(dir, want)
	if err := replaceFile(outName, final); err != nil {
		return "", fmt.Errorf("toolbin: installing %s: %w", t.Name, err)
	}
	return final, nil
}

// replaceFile renames src over dst; on Windows a running binary cannot be replaced, so an existing
// one is tried for removal first.
func replaceFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	_ = os.Remove(dst)
	return os.Rename(src, dst)
}

// fetch downloads url into w and returns the SHA-256 of what it wrote, as hex.
func (m *Manager) fetch(ctx context.Context, url string, w io.Writer) (string, error) {
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: downloadTimeout}
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ { // one retry for a transient failure
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "larp") // nothing about the user or the project
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		h := sha256.New()
		n, err := copyLimited(io.MultiWriter(w, h), resp.Body, maxArchiveBytes)
		resp.Body.Close()
		switch {
		case resp.StatusCode != http.StatusOK:
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			if resp.StatusCode < 500 {
				return "", lastErr // not worth retrying
			}
		case err != nil:
			lastErr = err
		default:
			_ = n
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if f, ok := w.(*os.File); ok { // start the retry from an empty file
			_, _ = f.Seek(0, io.SeekStart)
			_ = f.Truncate(0)
		}
	}
	return "", lastErr
}

// copyLimited copies at most limit bytes and fails if the source has more.
func copyLimited(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("larger than %d bytes", limit)
	}
	return n, err
}

// extractTarGz copies the regular file named want (at any depth) from a .tar.gz into dst.
func extractTarGz(archivePath, want string, dst io.Writer) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s is not in the archive", want)
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || path.Base(h.Name) != want {
			continue
		}
		if h.Size > maxBinaryBytes {
			return fmt.Errorf("%s is %d bytes, more than %d", want, h.Size, maxBinaryBytes)
		}
		_, err = copyLimited(dst, tr, maxBinaryBytes)
		return err
	}
}

// extractZip copies the regular file named want (at any depth) from a .zip into dst.
func extractZip(archivePath, want string, dst io.Writer) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !f.Mode().IsRegular() || path.Base(f.Name) != want {
			continue
		}
		if f.UncompressedSize64 > maxBinaryBytes {
			return fmt.Errorf("%s is %d bytes, more than %d", want, f.UncompressedSize64, maxBinaryBytes)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		_, err = copyLimited(dst, rc, maxBinaryBytes)
		return err
	}
	return fmt.Errorf("%s is not in the archive", want)
}
