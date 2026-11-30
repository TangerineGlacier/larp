//go:build eval

package mcp_test

// The live tool selection eval (CORE-121). From core/:
//
//	LARP_TOOL_EVAL_MODEL=ollama/qwen3-8b-8k LARP_TOOL_EVAL_REPORT=/tmp/tool-eval \
//	  go test -tags eval -count=1 -run TestToolSelectionEval -timeout 6h -v ./mcp
//
// LARP_TOOL_EVAL_DECIDER is the tools hook's chat backend as provider/model (default: the model),
// LARP_TOOL_EVAL_TASKS limits the tasks (comma-separated names), LARP_TOOL_EVAL_SETUPS the setups,
// and LARP_TOOL_EVAL_TIMEOUT bounds one run (default 10m). The report directory gets report.md and
// results.jsonl.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/TangerineGlacier/larp/core/bifrostx" // registers the real providers
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
)

func TestToolSelectionEval(t *testing.T) {
	model, dir := os.Getenv("LARP_TOOL_EVAL_MODEL"), os.Getenv("LARP_TOOL_EVAL_REPORT")
	if model == "" || dir == "" {
		t.Skip("set LARP_TOOL_EVAL_MODEL (provider/model) and LARP_TOOL_EVAL_REPORT (a directory)")
	}
	decider := os.Getenv("LARP_TOOL_EVAL_DECIDER")
	if decider == "" {
		decider = model
	}
	timeout := 10 * time.Minute
	if v := os.Getenv("LARP_TOOL_EVAL_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			t.Fatal(err)
		}
		timeout = d
	}
	pick := func(env string, all []string) []string {
		v := os.Getenv(env)
		if v == "" {
			return all
		}
		var out []string
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); !slices.Contains(all, s) {
				t.Fatalf("%s: unknown %q (have %s)", env, s, strings.Join(all, ", "))
			}
			out = append(out, strings.TrimSpace(s))
		}
		return out
	}
	var taskNames, setupNames []string
	for _, task := range evalTasks {
		taskNames = append(taskNames, task.name)
	}
	for _, s := range evalSetups {
		setupNames = append(setupNames, string(s))
	}
	taskNames, setupNames = pick("LARP_TOOL_EVAL_TASKS", taskNames), pick("LARP_TOOL_EVAL_SETUPS", setupNames)

	mp, mid, _ := strings.Cut(model, "/")
	dp, did, _ := strings.Cut(decider, "/")
	cls, err := classify.Open(classify.BackendConfig{Type: classify.TypeChat, Provider: dp, Model: did})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	jsonl, err := os.Create(filepath.Join(dir, "results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = jsonl.Close() }()

	rig := &evalRig{
		t: t, maxTurns: 12, timeout: timeout, classifier: cls,
		provider: func(evalTask, evalSetup) contract.Provider {
			p, err := contract.OpenProvider(mp, mid)
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
	}
	started := time.Now()
	var results []evalResult
	for _, task := range evalTasks {
		if !slices.Contains(taskNames, task.name) {
			continue
		}
		for _, s := range evalSetups {
			if !slices.Contains(setupNames, string(s)) {
				continue
			}
			begin := time.Now()
			r := rig.run(task, s)
			results = append(results, r)
			line, _ := json.Marshal(r)
			_, _ = jsonl.Write(append(line, '\n'))
			t.Logf("%-10s %-9s passed=%-5v recall=%.2f first=%2d tokensIn=%6d turns=%d ended=%s (%s) %s",
				task.name, s, r.Passed, r.Recall, r.FirstDeclared, r.TokensIn, r.Turns, r.Ended, time.Since(begin).Round(time.Second), r.Error)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Tool selection eval (CORE-121)\n\nModel `%s`, tools hook backend `%s` (chat), %d tools (%d over MCP), %d tasks, run %s, %s.\n\n",
		model, decider, len(evalTools), countMCP(), len(taskNames), started.Format("2006-01-02 15:04"), time.Since(started).Round(time.Minute))
	b.WriteString(reportTable(results))
	b.WriteString("\n| Task | Setup | Passed | Recall | First request tools | Input tokens | Turns | Ended |\n|---|---|---|--:|--:|--:|--:|---|\n")
	for _, r := range results {
		fmt.Fprintf(&b, "| %s | %s | %v | %.2f | %d | %d | %d | %s |\n", r.Task, r.Setup, r.Passed, r.Recall, r.FirstDeclared, r.TokensIn, r.Turns, r.Ended)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + reportTable(results))
}

func countMCP() int {
	n := 0
	for _, e := range evalTools {
		if e.mcp {
			n++
		}
	}
	return n
}
