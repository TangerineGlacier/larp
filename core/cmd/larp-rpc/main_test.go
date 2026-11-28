package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// Tests do not depend on the local model servers this machine runs (llama.cpp, LM Studio,
// Ollama): discovery is off unless a test turns it on.
func init() { _ = os.Setenv("LARP_NO_LOCAL_DISCOVERY", "1") }

func runCmd(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newRootCmd(strings.NewReader(stdin), &out, &errOut)
	cmd.SetArgs(args)
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func TestServeWithMockScript(t *testing.T) {
	out, err := runCmd(t, `{"id":"1","type":"prompt","message":"hi"}`+"\n",
		"--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--memory")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.HasPrefix(lines[0], `{"type":"ready"`) || !strings.Contains(lines[1], `"command":"prompt","success":true`) {
		t.Errorf("output:\n%s", out)
	}
	var events []contract.Event
	for _, l := range lines[2:] {
		ol, err := contract.UnmarshalRPCOutLine([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		if ol.Event != nil {
			events = append(events, ol.Event.Event)
		}
	}
	// stdin closed right after the prompt: the run is aborted cleanly or completes.
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Error(err)
	}
}

func TestPersistentStoreUsesHome(t *testing.T) {
	home := t.TempDir()
	if _, err := runCmd(t, `{"id":"1","type":"get_state"}`+"\n", "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LARP_HOME", home)
	if _, err := runCmd(t, "", "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "-v", "--compactor", "summary"); err != nil {
		t.Fatal(err)
	}
}

func TestRecordFlag(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec.json")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errOut bytes.Buffer
	cmd := newRootCmd(inR, outW, &errOut)
	cmd.SetArgs([]string{"--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--memory", "--record", rec})
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	done := make(chan error, 1)
	go func() {
		done <- cmd.ExecuteContext(context.Background())
		_ = outW.Close()
	}()
	go func() { _, _ = io.WriteString(inW, `{"id":"1","type":"prompt","message":"hi"}`+"\n") }()
	sc := bufio.NewScanner(outR)
	for sc.Scan() {
		if strings.Contains(sc.Text(), `"type":"agent_end"`) {
			break
		}
	}
	_ = inW.Close()
	go func() {
		for sc.Scan() { // drain until the server exits
		}
	}()
	if err := <-done; err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	m, err := larptest.LoadScript(rec)
	if err != nil {
		t.Fatalf("recording does not replay: %v", err)
	}
	n := 0
	for range m.Stream(context.Background(), &contract.Request{}) {
		n++
	}
	if n == 0 {
		t.Error("recording is empty")
	}
}

var registerOnce sync.Once

// isolate clears every provider key and points LARP_HOME at an empty directory, so the result does
// not depend on the developer's environment; it returns the home.
func isolate(t *testing.T) string {
	t.Helper()
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			t.Setenv(env, "")
		}
	}
	home := t.TempDir()
	t.Setenv("LARP_HOME", home)
	return home
}

func TestProviderFlagErrors(t *testing.T) {
	isolate(t)
	cases := map[string][]string{
		"no model":       {},
		"both":           {"--mock", "x.json", "--provider", "p"},
		"mock and model": {"--mock", "x.json", "--model", "anthropic/claude-sonnet-5-5"},
		"missing model":  {"--provider", "p"},
		"unknown":        {"--provider", "nobody", "--model", "m"},
		"bad script":     {"--mock", "missing.json"},
		"bad compactor":  {"--mock", "../../examples/scripts/hello.json", "--compactor", "magic"},
	}
	for name, args := range cases {
		if _, err := runCmd(t, "", append(args, "--memory")...); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	registerOnce.Do(func() {
		contract.RegisterProvider("cmd-test", func(string) (contract.Provider, error) { return larptest.NewMockProvider(), nil })
	})
	if _, err := runCmd(t, "", "--memory"); err == nil || !strings.Contains(err.Error(), "cmd-test") {
		t.Errorf("listing registered providers: %v", err)
	}
	if _, err := runCmd(t, "", "--provider", "cmd-test", "--model", "m", "--memory", "--cwd", t.TempDir()); err != nil {
		t.Errorf("registered provider: %v", err)
	}
}

// --model goes through the shared resolver: references, typos with suggestions, and the settings
// default. Opening a Bifrost provider makes no request, so no key or network is needed until a prompt.
func TestModelResolution(t *testing.T) {
	home := isolate(t)
	if _, err := runCmd(t, "", "--model", "anthropic/claude-sonnet-5-5:high", "--memory", "--cwd", t.TempDir()); err != nil {
		t.Errorf("a catalog model: %v", err)
	}
	_, err := runCmd(t, "", "--model", "anthropic/claude-sonet-5-5", "--memory")
	if err == nil || !strings.Contains(err.Error(), "did you mean anthropic/claude-sonnet-5-5") {
		t.Errorf("typo: %v", err)
	}
	if _, err := runCmd(t, "", "--memory"); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("no key, no settings: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"defaultModel":"anthropic/claude-opus-5-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, "", "--memory", "--cwd", t.TempDir()); err != nil {
		t.Errorf("settings default: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, "", "--memory"); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("broken settings: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, "", "--memory", "--cwd", t.TempDir()); err != nil {
		t.Errorf("a key picks pi's default model: %v", err)
	}
}

func TestPermissionModeFlagAndCommand(t *testing.T) {
	home := t.TempDir()
	// The settings can lift the refusal of writes outside the working directory, and name a mode.
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"mode":"off","allowWritesOutsideCWD":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdin := `{"id":"1","type":"set_permission_mode","permissionMode":"ask"}` + "\n" +
		`{"id":"2","type":"set_permission_mode","permissionMode":"yolo"}` + "\n"
	out, err := runCmd(t, stdin, "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home, "--memory")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"set_permission_mode"`) {
		t.Fatalf("output:\n%s", out)
	}
	if !strings.Contains(lines[1], `"success":true`) || !strings.Contains(lines[1], `"mode":"ask"`) {
		t.Errorf("set to ask: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"success":false`) || !strings.Contains(lines[2], "invalid_params") {
		t.Errorf("a bad mode: %s", lines[2])
	}

	// The flag wins over the settings; a bad one stops the server.
	out, err = runCmd(t, `{"id":"1","type":"set_permission_mode","permissionMode":"auto"}`+"\n",
		"--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home, "--memory", "--permission-mode", "ask")
	if err != nil || !strings.Contains(out, `"mode":"auto"`) {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := runCmd(t, "", "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home, "--memory", "--permission-mode", "yolo"); err == nil || !strings.Contains(err.Error(), "ask, auto or off") {
		t.Errorf("bad flag: %v", err)
	}
}

// TestRelativeHomeProtectsCredentials: with a relative --home, reading its auth.json still asks
// (D-089), although a read inside the working directory would just run. A client that never answers gets the call denied.
func TestRelativeHomeProtectsCredentials(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll("h", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("h", "auth.json"), []byte(`{"anthropic":{"type":"api_key","key":"sk-secret-7"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "read.json")
	read := `{"turns":[{"toolCalls":[{"name":"read","args":{"path":` + strconvQuote(filepath.Join(dir, "h", "auth.json")) + `}}]},{"text":"done"}]}`
	if err := os.WriteFile(script, []byte(read), 0o600); err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errOut bytes.Buffer
	cmd := newRootCmd(inR, outW, &errOut)
	cmd.SetArgs([]string{"--mock", script, "--cwd", dir, "--home", "h", "--memory", "--permission-mode", "ask", "--approval-timeout", "50ms"})
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	done := make(chan error, 1)
	go func() {
		done <- cmd.ExecuteContext(context.Background())
		_ = outW.Close()
	}()
	go func() { _, _ = io.WriteString(inW, `{"id":"1","type":"prompt","message":"read it"}`+"\n") }()
	var out strings.Builder
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		out.WriteString(sc.Text() + "\n")
		if strings.Contains(sc.Text(), `"type":"agent_end"`) {
			break
		}
	}
	_ = inW.Close()
	go func() {
		for sc.Scan() { // drain until the server exits
		}
	}()
	if err := <-done; err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"type":"extension_ui_request"`) {
		t.Errorf("reading auth.json under a relative home did not ask:\n%s", out.String())
	}
	if strings.Contains(out.String(), "sk-secret-7") {
		t.Errorf("the stored key reached the model:\n%s", out.String())
	}
}

func strconvQuote(s string) string { return strconv.Quote(s) }

// TestModelTiersAreResolved: larp-rpc resolves settings.json's models.tiers like larp does; a
// tier that does not resolve stops the server with the resolver's message (CORE-105).
func TestModelTiersAreResolved(t *testing.T) {
	home := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"models":{"tiers":{"mid":"anthropic/claude-sonnet-5-5:high"}}}`)
	if _, err := runCmd(t, "", "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home, "--memory"); err != nil {
		t.Fatal(err)
	}
	write(`{"models":{"tiers":{"mid":"anthropic/claude-sonet-5-5"}}}`)
	if _, err := runCmd(t, "", "--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--home", home, "--memory"); err == nil ||
		!strings.Contains(err.Error(), "models.tiers.mid") {
		t.Errorf("bad tier: %v", err)
	}
}

// TestReadsTheCachedModelCatalog: larp-rpc uses the models.dev copy larp's TUI cached in the home
// (CORE-129): a model only that copy lists is found by its bare ID.
func TestReadsTheCachedModelCatalog(t *testing.T) {
	home := isolate(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if _, err := runCmd(t, "", "--model", "claude-rpc-cache-test", "--memory", "--cwd", t.TempDir()); err == nil {
		t.Fatal("a model no catalog lists was found")
	}
	cache := filepath.Join(home, "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	dev := `{"anthropic": {"models": {"claude-rpc-cache-test": {"name": "RPC Cache Test", "release_date": "2099-01-01",
		"modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1000, "output": 100}}}}}`
	if err := os.WriteFile(filepath.Join(cache, "models.dev.json"), []byte(dev), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, "", "--model", "claude-rpc-cache-test", "--memory", "--cwd", t.TempDir()); err != nil {
		t.Errorf("the cached copy was not read: %v", err)
	}
}
