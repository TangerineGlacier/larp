package rpc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
)

var (
	buildOnce sync.Once
	binPath   string
	buildErr  error
)

// larpRPC builds the larp-rpc binary once per test process.
func larpRPC(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "larp-rpc-bin-*")
		if err != nil {
			buildErr = err
			return
		}
		binPath = filepath.Join(dir, "larp-rpc")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		out, err := exec.Command("go", "build", "-o", binPath, "../cmd/larp-rpc").CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("build larp-rpc: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binPath
}

// proc is a running larp-rpc process.
type proc struct {
	t     *testing.T
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan []byte
	exit  chan error
}

func startProc(t *testing.T, script string) *proc {
	t.Helper()
	cwd, _ := filepath.EvalSymlinks(t.TempDir())
	cmd := exec.Command(larpRPC(t), "--mock", script, "--memory", "--cwd", cwd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &proc{t: t, cmd: cmd, stdin: stdin, lines: make(chan []byte, 100000), exit: make(chan error, 1)}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
		for sc.Scan() {
			p.lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(p.lines)
		p.exit <- cmd.Wait()
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		select {
		case err := <-p.exit:
			if err != nil {
				t.Logf("larp-rpc exit: %v", err)
			}
		case <-time.After(15 * time.Second):
			_ = cmd.Process.Kill()
			t.Errorf("larp-rpc did not exit after stdin closed; stderr:\n%s", stderr.String())
		}
	})
	return p
}

func (p *proc) next() []byte {
	p.t.Helper()
	select {
	case l, ok := <-p.lines:
		if !ok {
			p.t.Fatal("larp-rpc closed stdout")
		}
		return l
	case <-time.After(15 * time.Second):
		p.t.Fatal("timed out waiting for output")
	}
	return nil
}

func (p *proc) write(s string) {
	p.t.Helper()
	if _, err := io.WriteString(p.stdin, s+"\n"); err != nil {
		p.t.Fatal(err)
	}
}

// matches reports whether got contains every field of want (recursively for objects).
func matches(got, want any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, wv := range w {
			if !matches(g[k], wv) {
				return false
			}
		}
		return true
	default:
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		return bytes.Equal(gb, wb)
	}
}

func TestConformance(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the larp-rpc binary")
	}
	files, err := filepath.Glob("testdata/conformance/*.jsonl")
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".jsonl")
		t.Run(name, func(t *testing.T) {
			if name == "abort" && runtime.GOOS == "windows" && strings.EqualFold(execenv.Shell(), "cmd.exe") {
				larptest.SkipMissing(t, "scenario uses a POSIX shell command; needs Git Bash on Windows")
			}
			runScenario(t, file, strings.TrimSuffix(file, ".jsonl")+".script.json")
		})
	}
}

func runScenario(t *testing.T, file, script string) {
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p := startProc(t, script)
	var ready map[string]any
	if err := json.Unmarshal(p.next(), &ready); err != nil || ready["type"] != "ready" {
		t.Fatalf("first line is not ready: %v", ready)
	}
	var events []contract.Event
	for i, raw := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var step map[string]any
		if err := json.Unmarshal(raw, &step); err != nil {
			t.Fatalf("step %d: %v", i+1, err)
		}
		switch {
		case step["send"] != nil:
			b, _ := json.Marshal(step["send"])
			p.write(string(b))
		case step["sendRaw"] != nil:
			p.write(step["sendRaw"].(string))
		case step["expect"] != nil || step["until"] != nil:
			wantType, want := "response", step["expect"]
			if want == nil {
				wantType, want = "event", step["until"]
			}
			for {
				line := p.next()
				var got map[string]any
				if err := json.Unmarshal(line, &got); err != nil {
					t.Fatalf("invalid line %s", line)
				}
				isEvent := got["type"] != "response" && got["type"] != "ready" && got["type"] != "extension_ui_request" // events are written bare
				if isEvent {
					e, err := contract.UnmarshalEvent(line)
					if err != nil {
						t.Fatalf("event does not decode: %v", err)
					}
					events = append(events, e)
				}
				if wantType == "response" && got["type"] == "response" && matches(got, want) {
					break
				}
				if wantType == "response" && got["type"] == "response" && got["id"] == want.(map[string]any)["id"] {
					t.Fatalf("step %d: response %s does not match %s", i+1, line, mustMarshal(want))
				}
				if wantType == "event" && isEvent && matches(got, want) {
					break
				}
			}
		case step["ask"] != nil:
			// Read until a question (extension_ui_request) matching "ask", then send "answer" as
			// its extension_ui_response, with the question's id (TUI-012).
			for {
				line := p.next()
				var got map[string]any
				if err := json.Unmarshal(line, &got); err != nil {
					t.Fatalf("invalid line %s", line)
				}
				if got["type"] != "extension_ui_request" {
					if got["type"] != "response" && got["type"] != "ready" {
						if e, err := contract.UnmarshalEvent(line); err == nil {
							events = append(events, e)
						}
					}
					continue
				}
				if !matches(got, step["ask"]) {
					t.Fatalf("step %d: question %s does not match %s", i+1, line, mustMarshal(step["ask"]))
				}
				answer, _ := step["answer"].(map[string]any)
				answer["type"], answer["id"] = "extension_ui_response", got["id"]
				b, _ := json.Marshal(answer)
				p.write(string(b))
				break
			}
		case step["exit"] != nil:
			select {
			case err := <-p.exit:
				p.exit <- err // for cleanup
				if err != nil {
					t.Fatalf("larp-rpc exited with %v", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("larp-rpc did not exit")
			}
		default:
			t.Fatalf("step %d: unknown step %s", i+1, raw)
		}
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Errorf("event order over the process boundary:\n%v", err)
	}
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestConformanceTenThousandDeltas(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the larp-rpc binary")
	}
	script := filepath.Join(t.TempDir(), "big.json")
	text := strings.Repeat("x", 10000)
	if err := os.WriteFile(script, []byte(`{"turns":[{"text":"`+text+`","chunk":1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := startProc(t, script)
	p.next() // ready
	p.write(`{"id":"1","type":"prompt","message":"go"}`)
	var deltas strings.Builder
	var lastSeq int64
	n := 0
	for {
		line := p.next()
		ol, err := contract.UnmarshalRPCOutLine(line)
		if err != nil {
			t.Fatal(err)
		}
		if ol.Event == nil {
			continue
		}
		e := ol.Event.Event
		if e.Meta().Seq <= lastSeq {
			t.Fatalf("seq %d after %d", e.Meta().Seq, lastSeq)
		}
		lastSeq = e.Meta().Seq
		if d, ok := e.(*contract.TextDelta); ok {
			deltas.WriteString(d.Delta)
			n++
		}
		if e.Type() == contract.EventAgentEnd {
			break
		}
	}
	if n != 10000 || deltas.String() != text {
		t.Errorf("received %d deltas, %d bytes", n, deltas.Len())
	}
}

func TestMatches(t *testing.T) {
	got := map[string]any{"id": "1", "success": true, "data": map[string]any{"a": 1.0, "b": map[string]any{"c": "x"}}}
	cases := []struct {
		want any
		ok   bool
	}{
		{map[string]any{"id": "1"}, true},
		{map[string]any{"data": map[string]any{"b": map[string]any{"c": "x"}}}, true},
		{map[string]any{"id": "2"}, false},
		{map[string]any{"success": false}, false},
		{map[string]any{"data": map[string]any{"a": 2.0}}, false},
		{map[string]any{"missing": "x"}, false},
		{map[string]any{"id": map[string]any{"x": 1}}, false},
	}
	for i, c := range cases {
		if matches(got, c.want) != c.ok {
			t.Errorf("case %d: matches = %v", i, !c.ok)
		}
	}
}
