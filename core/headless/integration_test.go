package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

var update = flag.Bool("update", false, "rewrite golden files")

const (
	buggyMath = "package mathx\n\n// Add returns a + b.\nfunc Add(a, b int) int {\n\treturn a\n}\n"
	mathTest  = "package mathx\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif got := Add(2, 3); got != 5 {\n\t\tt.Fatalf(\"Add(2, 3) = %d, want 5\", got)\n\t}\n}\n"
)

// TestReadEditBashFixesBug is the end-to-end scenario: the agent reads a buggy file and
// its test in parallel, fixes the bug with edit, runs the tests with bash, and reports.
func TestReadEditBashFixesBug(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		larptest.SkipMissing(t, "go toolchain not on PATH")
	}
	if runtime.GOOS == "windows" && strings.EqualFold(execenv.Shell(), "cmd.exe") {
		larptest.SkipMissing(t, "needs a POSIX shell (Git Bash) on Windows")
	}
	dir := tempDir(t)
	for name, content := range map[string]string{
		"go.mod":       "module example.com/mathx\n\ngo 1.21\n",
		"math.go":      buggyMath,
		"math_test.go": mathTest,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := larptest.NewMockProvider(
		larptest.Turn().Thinking("Look at the code and its test.", "sig1").
			ToolCall("read", `{"path":"math.go"}`).ToolCall("read", `{"path":"math_test.go"}`).Usage(300, 40).Build(),
		larptest.Turn().Text("Add ignores b; fixing it.").
			ToolCall("edit", `{"path":"math.go","edits":[{"oldText":"\treturn a\n","newText":"\treturn a + b\n"}]}`).Usage(900, 60).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"go test ./...","timeoutSec":300}`).Usage(1000, 20).Build(),
		larptest.Turn().Text("Fixed Add to return a + b; go test passes.").Usage(1100, 15).Build(),
	)
	res := RunTask(context.Background(), contract.TaskOptions{Prompt: "TestAdd fails. Fix it.", CWD: dir, Provider: p})
	if res.EndReason != contract.EndCompleted {
		t.Fatalf("run ended %s: %s", res.EndReason, res.Error)
	}

	// The file was fixed, byte for byte.
	got, err := os.ReadFile(filepath.Join(dir, "math.go"))
	if err != nil || string(got) != strings.Replace(buggyMath, "\treturn a\n", "\treturn a + b\n", 1) {
		t.Errorf("math.go = %q", got)
	}
	// The tests really ran and passed.
	var bashEnd *contract.ToolExecutionEnd
	for _, e := range res.Events {
		if end, ok := e.(*contract.ToolExecutionEnd); ok && end.ToolName == "bash" {
			bashEnd = end
		}
	}
	if bashEnd == nil || bashEnd.Result.IsError || !strings.Contains(bashEnd.Result.Content.Text(), "ok") ||
		!strings.HasSuffix(bashEnd.Result.Content.Text(), "[exit code: 0]") {
		t.Errorf("bash result: %+v", bashEnd)
	}
	if res.ToolCallCount != 4 || res.Usage.InputTokens != 3300 {
		t.Errorf("metrics: %d calls, usage %+v", res.ToolCallCount, res.Usage)
	}

	// Ordering rules, consistency, and JSON round trip of every event.
	if err := larptest.CheckEventOrder(res.Events); err != nil {
		t.Fatal(err)
	}
	larptest.AssertConsistent(t, res.Messages)
	for _, e := range res.Events {
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("%s: %v", e.Type(), err)
		}
		back, err := contract.UnmarshalEvent(data)
		if err != nil {
			t.Fatalf("%s does not round trip: %v", e.Type(), err)
		}
		if again, _ := json.Marshal(back); !bytes.Equal(again, data) {
			t.Fatalf("%s changed in a round trip", e.Type())
		}
	}

	// The event sequence matches the golden file.
	golden := filepath.Join("testdata", "sequences", "read-edit-bash.golden")
	seq := renderSequence(res.Events)
	if *update {
		if err := os.WriteFile(golden, []byte(seq), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if seq != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("event sequence differs from %s (run with -update after checking the change):\n%s", golden, diffLines(string(want), seq))
	}
}

// renderSequence describes events one per line, without seq/ts/run IDs or anything that
// varies between runs. Consecutive tool-execution events (which interleave freely for
// parallel calls) are sorted; their exact ordering rules are checked by CheckEventOrder.
func renderSequence(events []contract.Event) string {
	var lines, batch []string
	flush := func() {
		// Starts before ends, then by text: stable regardless of completion order.
		sort.Slice(batch, func(i, j int) bool {
			si, sj := strings.HasPrefix(batch[i], "tool_execution_start"), strings.HasPrefix(batch[j], "tool_execution_start")
			if si != sj {
				return si
			}
			return batch[i] < batch[j]
		})
		lines = append(lines, batch...)
		batch = nil
	}
	for _, e := range events {
		var line string
		switch e := e.(type) {
		case *contract.MessageStart:
			line = "message_start " + string(e.Message.Role())
		case *contract.MessageEnd:
			line = "message_end " + string(e.Message.Role())
			if am, ok := e.Message.(*contract.AssistantMessage); ok {
				line += " " + string(am.StopReason)
			}
		case *contract.ToolCallStart:
			line = "tool_call_start " + e.ToolName
		case *contract.ToolCallEnd:
			line = "tool_call_end"
		case *contract.ToolExecutionStart:
			batch = append(batch, "tool_execution_start "+e.ToolName+" "+string(e.Args))
			continue
		case *contract.ToolExecutionUpdate:
			continue // the number of output chunks depends on timing
		case *contract.ToolExecutionEnd:
			batch = append(batch, "tool_execution_end "+e.ToolName+" error="+strconv.FormatBool(e.Result.IsError))
			continue
		case *contract.TurnStart:
			line = fmt.Sprintf("turn_start %d", e.Turn)
		case *contract.AgentEnd:
			line = "agent_end " + string(e.Reason)
		case *contract.TextDelta, *contract.ThinkingDelta, *contract.ToolCallArgsDelta:
			continue // chunking is a provider detail
		default:
			line = string(e.Type())
		}
		flush()
		lines = append(lines, line)
	}
	flush()
	return strings.Join(lines, "\n") + "\n"
}

func diffLines(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var sb strings.Builder
	for i := 0; i < max(len(w), len(g)); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		mark := " "
		if a != b {
			mark = "!"
		}
		fmt.Fprintf(&sb, "%s %-60s | %s\n", mark, a, b)
	}
	return sb.String()
}
