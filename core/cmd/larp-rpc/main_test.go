package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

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
	out, err := runCmd(t, `{"id":"1","type":"prompt","content":"hi"}`+"\n",
		"--mock", "../../examples/scripts/hello.json", "--cwd", t.TempDir(), "--memory")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.HasPrefix(lines[0], `{"type":"ready"`) || !strings.Contains(lines[1], `"command":"prompt","ok":true`) {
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
	go func() { _, _ = io.WriteString(inW, `{"id":"1","type":"prompt","content":"hi"}`+"\n") }()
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

func TestProviderFlagErrors(t *testing.T) {
	cases := map[string][]string{
		"no model":      {},
		"both":          {"--mock", "x.json", "--provider", "p"},
		"missing model": {"--provider", "p"},
		"unknown":       {"--provider", "nobody", "--model", "m"},
		"bad script":    {"--mock", "missing.json"},
		"bad compactor": {"--mock", "../../examples/scripts/hello.json", "--compactor", "magic"},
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
