package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/TangerineGlacier/larp/core/internal/routeeval"
)

// rpcServe runs larp-rpc's command in process, for the routing eval (CORE-108).
func rpcServe(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := newRootCmd(stdin, stdout, stderr)
	cmd.SetArgs(args)
	cmd.SetOut(stderr)
	cmd.SetErr(stderr)
	return cmd.ExecuteContext(ctx)
}

// TestRoutingEvalOverRPC runs the routing eval's harness against larp-rpc itself, headless and
// without a key: a scripted model writes the fix for one task over the RPC protocol, and the
// task's tests decide (CORE-108).
func TestRoutingEvalOverRPC(t *testing.T) {
	tasks, err := routeeval.LoadTasks("../../internal/routeeval/testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	var sum routeeval.Task
	for _, task := range tasks {
		if task.Name == "sum" {
			sum = task
		}
	}
	fix, err := os.ReadFile("../../internal/routeeval/testdata/solutions/sum/sum.go")
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"path": "sum.go", "content": string(fix)})
	script := filepath.Join(t.TempDir(), "fix.json")
	body := `{"turns":[{"toolCalls":[{"name":"read","args":{"path":"sum.go"}}]},{"toolCalls":[{"name":"write","args":` + string(args) +
		`}]},{"text":"Fixed: the loop skipped the first element."}]}`
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	results, err := routeeval.Run(context.Background(), routeeval.Setup{
		Configs: []routeeval.Config{
			{Name: "scripted fix", Args: []string{"--mock", script}},
			{Name: "scripted nothing", Args: []string{"--mock", "../../examples/scripts/hello.json"}},
		},
		Tasks: []routeeval.Task{sum}, Serve: rpcServe, WorkDir: t.TempDir(), MaxTurns: 4,
		CheckEnv: []string{"GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GOPROXY=off"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := results[0]; !r.Passed || r.Turns != 3 || r.Reason != "completed" || r.Error != "" || r.ModelTurns["mock/mock-1"] != 3 || r.ToolErrors != 0 {
		t.Errorf("scripted fix: %+v", r)
	}
	if r := results[1]; r.Passed || r.Reason != "completed" {
		t.Errorf("scripted nothing: %+v", r)
	}
}
