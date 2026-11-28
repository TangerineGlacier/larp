package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

var subagentProviderOnce sync.Once

// TestSubagentOverRPC (TUI-012): larp-rpc offers the subagent tool, built through the shared
// extensions; a child's question reaches the client titled "Subagent <name>: …", the client's
// answer goes back to the child, and the child's report comes back to the parent.
func TestSubagentOverRPC(t *testing.T) {
	// "rpc-sub/parent" calls the subagent tool; its model info names "rpc-sub/kid", the model the
	// child opens (a child runs on its parent's model), which runs bash and reports.
	subagentProviderOnce.Do(func() {
		contract.RegisterProvider("rpc-sub", func(model string) (contract.Provider, error) {
			info := larptest.DefaultModel
			info.Provider, info.ID = "rpc-sub", "kid"
			if model == "parent" {
				return larptest.NewMockProvider(
					larptest.Turn().ToolCall("subagent", `{"agent":"runner","task":"say hello"}`).Build(),
					larptest.Turn().Text("The child is done.").Build(),
				).WithInfo(info), nil
			}
			return larptest.NewMockProvider(
				larptest.Turn().ToolCall("bash", `{"command":"echo hello > from-the-child.txt"}`).Build(), // writes: ask mode asks
				larptest.Turn().Text("I said hello.").Build(),
			).WithInfo(info), nil
		})
	})
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	agent := "---\nname: runner\ndescription: runs shell commands\ntools: bash\n---\nRun what you are asked to.\n"
	if err := os.WriteFile(filepath.Join(home, "agents", "runner.md"), []byte(agent), 0o600); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errOut strings.Builder
	cmd := newRootCmd(inR, outW, &errOut)
	cmd.SetArgs([]string{"--provider", "rpc-sub", "--model", "parent", "--home", home, "--cwd", t.TempDir(), "--memory", "--permission-mode", "ask", "--approval-timeout", "5s"})
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	done := make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(context.Background()); outW.Close() }()

	// Writes go from their own goroutines: the pipes are unbuffered, and the server may be
	// writing a line while the test writes one.
	send := func(v map[string]any) {
		b, _ := json.Marshal(v)
		go func() { _, _ = fmt.Fprintf(inW, "%s\n", b) }()
	}
	send(map[string]any{"id": "1", "type": "prompt", "message": "get a child to say hello"})

	var question map[string]any
	var toolResult string
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	deadline := time.AfterFunc(20*time.Second, func() { inW.Close() })
	defer deadline.Stop()
	for sc.Scan() {
		var line map[string]any
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		switch line["type"] {
		case "extension_ui_request":
			question = line
			send(map[string]any{"type": "extension_ui_response", "id": line["id"], "value": "Allow once"})
		case "tool_execution_end":
			if line["toolName"] == "subagent" {
				b, _ := json.Marshal(line["result"])
				toolResult = string(b)
			}
		case "agent_end":
			inW.Close()
		}
	}
	if err := <-done; err != nil {
		t.Fatalf("larp-rpc: %v\n%s", err, errOut.String())
	}
	if question == nil {
		t.Fatal("the child's bash call asked nothing")
	}
	if title, _ := question["title"].(string); !strings.HasPrefix(title, "Subagent runner: ") {
		t.Errorf("question title %q", title)
	}
	if !strings.Contains(toolResult, "I said hello.") {
		t.Errorf("the child's report did not reach the parent: %s", toolResult)
	}
}
