// Command minimal wires the L.A.R.P. engine to a scripted MockProvider and prints every
// event. It proves the engine works end to end; it is not the TUI.
//
//	go run ./examples/minimal                    # styled, one line per event
//	go run ./examples/minimal -json | jq -c .    # raw JSON lines
//	go run ./examples/minimal -scenario echo     # pick a scenario (see -h)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/log/v2"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
	"github.com/sreevatsansridhar/larp/core/tool/builtin"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "minimal:", err)
		os.Exit(1)
	}
}

// scenario is a scripted demo: a provider script, the tools it uses, and the prompt.
// setup receives a fresh, empty working directory.
type scenario struct {
	about  string
	prompt string
	setup  func(dir string) (contract.Provider, []contract.Tool, error)
	// drive, when set, sees every event and may act on the agent (abort, steer, …).
	drive func(a *agent.Agent, e contract.Event)
	// want is the expected end reason; empty means completed.
	want contract.EndReason
}

var scenarios = map[string]scenario{
	"echo": {
		about:  "one tool call to a demo echo tool, then a text answer",
		prompt: "Say hello through the echo tool.",
		setup: func(string) (contract.Provider, []contract.Tool, error) {
			p := larptest.NewMockProvider(
				larptest.Turn().Thinking("The user wants a greeting via echo.", "sig-demo").
					Text("I'll use the echo tool.").ToolCall("echo", `{"text":"hello, world"}`).Usage(120, 30).Build(),
				larptest.Turn().Text("The echo tool said: hello, world.").Usage(180, 12).Build(),
			)
			return p, []contract.Tool{echoTool()}, nil
		},
	},
	"bash": {
		about:  "run shell commands with streamed output",
		prompt: "Show me what is in the workspace and greet me from the shell.",
		setup: func(string) (contract.Provider, []contract.Tool, error) {
			p := larptest.NewMockProvider(
				larptest.Turn().Text("Running a command.").ToolCall("bash", `{"command":"echo hello from bash; echo warning >&2; ls -a"}`).Build(),
				larptest.Turn().Text("The shell said hello; the workspace is empty.").Build(),
			)
			return p, builtin.All(builtin.Options{}), nil
		},
	},
	"abort": {
		about:  "abort mid-command: the process tree is killed and every tool call is answered",
		prompt: "Start a long build.",
		setup: func(string) (contract.Provider, []contract.Tool, error) {
			p := larptest.NewMockProvider(
				larptest.Turn().Text("Starting.").ToolCall("bash", `{"command":"echo working; sleep 60 & wait"}`).Build(),
			)
			return p, builtin.All(builtin.Options{}), nil
		},
		drive: func(a *agent.Agent, e contract.Event) {
			if u, ok := e.(*contract.ToolExecutionUpdate); ok && strings.Contains(u.Update.Chunk, "working") {
				a.Abort()
			}
		},
		want: contract.EndAborted,
	},
	"steer": {
		about:  "steer the agent while a tool runs; the message is injected at the next turn",
		prompt: "Print step one.",
		setup: func(string) (contract.Provider, []contract.Tool, error) {
			p := larptest.NewMockProvider(
				larptest.Turn().ToolCall("bash", `{"command":"echo step one"}`).Build(),
				larptest.Turn().ToolCall("bash", `{"command":"echo step two"}`).Build(),
				larptest.Turn().Text("Printed both steps, as you asked mid-way.").Build(),
			)
			return p, builtin.All(builtin.Options{}), nil
		},
		drive: func(a *agent.Agent, e contract.Event) {
			if s, ok := e.(*contract.ToolExecutionStart); ok && strings.Contains(string(s.Args), "step one") {
				_, _, _ = a.Steer(context.Background(), contract.Blocks{&contract.TextBlock{Text: "Also print step two."}})
			}
		},
	},
	"fix-bug": {
		about:  "fix a failing Go test end to end: read, edit, run go test",
		prompt: "TestAdd fails. Fix it.",
		setup: func(dir string) (contract.Provider, []contract.Tool, error) {
			files := map[string]string{
				"go.mod":       "module example.com/mathx\n\ngo 1.21\n",
				"math.go":      "package mathx\n\n// Add returns a + b.\nfunc Add(a, b int) int {\n\treturn a\n}\n",
				"math_test.go": "package mathx\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif got := Add(2, 3); got != 5 {\n\t\tt.Fatalf(\"Add(2, 3) = %d, want 5\", got)\n\t}\n}\n",
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					return nil, nil, err
				}
			}
			p := larptest.NewMockProvider(
				larptest.Turn().ToolCall("read", `{"path":"math.go"}`).ToolCall("read", `{"path":"math_test.go"}`).Build(),
				larptest.Turn().Text("Add ignores b.").ToolCall("edit", `{"path":"math.go","edits":[{"oldText":"\treturn a\n","newText":"\treturn a + b\n"}]}`).Build(),
				larptest.Turn().ToolCall("bash", `{"command":"go test ./...","timeoutSec":300}`).Build(),
				larptest.Turn().Text("Fixed: Add now returns a + b, and go test passes.").Build(),
			)
			return p, builtin.All(builtin.Options{}), nil
		},
	},
	"files": {
		about:  "write a file, then read it back and list the directory in parallel",
		prompt: "Create notes.md with a short todo list, then show me the workspace.",
		setup: func(string) (contract.Provider, []contract.Tool, error) {
			p := larptest.NewMockProvider(
				larptest.Turn().Text("Creating the file.").
					ToolCall("write", `{"path":"notes/todo.md","content":"# Todo\n\n- [ ] ship sprint 2\n- [ ] demo\n"}`).Build(),
				larptest.Turn().Text("Checking it.").
					ToolCall("read", `{"path":"notes/todo.md"}`).ToolCall("ls", `{"path":"notes"}`).Build(),
				larptest.Turn().Text("notes/todo.md has two open items.").Build(),
			)
			return p, builtin.All(builtin.Options{}), nil
		},
	},
}

type echoParams struct {
	Text string `json:"text"`
}

func echoTool() contract.Tool {
	spec := contract.ToolSpec{
		Name:        "echo",
		Description: "Echo the given text back. A demo tool.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string","description":"Text to echo."}},"required":["text"],"additionalProperties":false}`),
	}
	return tool.New(spec, func(_ context.Context, p echoParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: "echoing " + p.Text})
		return tool.Text(p.Text), nil
	}).WithConcurrency(func(echoParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("minimal", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print raw JSON events, one per line")
	name := fs.String("scenario", "echo", "scenario to run: "+strings.Join(scenarioNames(), ", "))
	verbose := fs.Bool("v", false, "log engine diagnostics to stderr")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sc, ok := scenarios[*name]
	if !ok {
		return fmt.Errorf("unknown scenario %q (have %s)", *name, strings.Join(scenarioNames(), ", "))
	}
	dir, err := os.MkdirTemp("", "larp-minimal-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	env, err := execenv.NewLocal(dir)
	if err != nil {
		return err
	}
	provider, tools, err := sc.setup(dir)
	if err != nil {
		return err
	}
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		return err
	}
	level := log.WarnLevel
	if *verbose {
		level = log.DebugLevel
	}
	logger := slog.New(log.NewWithOptions(stderr, log.Options{Level: level, Prefix: "larp"}))

	a, err := agent.New(agent.Options{
		Provider: provider, Tools: reg, Logger: logger,
		Env: env, Files: execenv.NewTracker(), CWD: env.CWD(),
	})
	if err != nil {
		return err
	}
	defer a.Close()

	r, err := a.PromptText(ctx, sc.prompt)
	if err != nil {
		return err
	}
	var printErr error
	for e := range r.Events() {
		if printErr != nil {
			continue // keep draining so the run can finish
		}
		if sc.drive != nil {
			sc.drive(a, e)
		}
		if *asJSON {
			printErr = printJSON(stdout, e)
		} else {
			_, printErr = lipgloss.Fprintln(stdout, render(e))
		}
	}
	res := r.Wait()
	if printErr != nil {
		return printErr
	}
	want := sc.want
	if want == "" {
		want = contract.EndCompleted
	}
	if res.Reason != want {
		return errors.Join(fmt.Errorf("run ended with %s", res.Reason), res.Err)
	}
	return nil
}

func scenarioNames() []string {
	names := make([]string, 0, len(scenarios))
	for n := range scenarios {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func printJSON(w io.Writer, e contract.Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

var (
	dim       = lipgloss.NewStyle().Foreground(lipgloss.Color("#7a7a7a"))
	lifecycle = lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true)
	message   = lipgloss.NewStyle().Foreground(lipgloss.Color("#3FA7D6"))
	delta     = lipgloss.NewStyle().Foreground(lipgloss.Color("#9CCC65"))
	toolStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB74D"))
	errStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#EF5350")).Bold(true)
)

// render formats one event as "seq type summary".
func render(e contract.Event) string {
	style, summary := describe(e)
	return fmt.Sprintf("%s %s %s", dim.Render(fmt.Sprintf("%4d", e.Meta().Seq)), style.Render(fmt.Sprintf("%-21s", e.Type())), summary)
}

func describe(e contract.Event) (lipgloss.Style, string) {
	switch e := e.(type) {
	case *contract.AgentStart:
		return lifecycle, fmt.Sprintf("model=%s contract=%s", e.Model.ID, e.ContractVersion)
	case *contract.TurnStart:
		return lifecycle, fmt.Sprintf("turn %d", e.Turn)
	case *contract.TurnEnd:
		return lifecycle, fmt.Sprintf("turn %d, %d tool result(s)", e.Turn, len(e.ToolResults))
	case *contract.AgentEnd:
		return lifecycle, fmt.Sprintf("%s after %d turn(s), %d in / %d out tokens", e.Reason, e.Turns, e.Usage.InputTokens, e.Usage.OutputTokens)
	case *contract.MessageStart:
		return message, string(e.Message.Role())
	case *contract.MessageEnd:
		return message, describeMessage(e.Message)
	case *contract.TextDelta:
		return delta, fmt.Sprintf("%q", e.Delta)
	case *contract.ThinkingDelta:
		return delta, dim.Render(fmt.Sprintf("%q", e.Delta))
	case *contract.ToolCallStart:
		return toolStyle, fmt.Sprintf("%s (%s)", e.ToolName, e.ToolCallID)
	case *contract.ToolCallArgsDelta:
		return toolStyle, e.Delta
	case *contract.ToolCallEnd:
		return toolStyle, string(e.Args)
	case *contract.ToolExecutionStart:
		return toolStyle, fmt.Sprintf("%s %s", e.ToolName, e.Args)
	case *contract.ToolExecutionUpdate:
		if e.Update.Kind == contract.UpdateOutput {
			return toolStyle, fmt.Sprintf("%s: %q", e.Update.Stream, e.Update.Chunk)
		}
		return toolStyle, e.Update.Message
	case *contract.ToolExecutionEnd:
		status := "ok"
		if e.Result.IsError {
			status = errStyle.Render("error")
		}
		return toolStyle, fmt.Sprintf("%s %s in %dms: %q", e.ToolName, status, e.DurationMs, preview(e.Result.Content.Text()))
	case *contract.UsageReport:
		return dim, fmt.Sprintf("turn %d: %d in / %d out", e.Turn, e.Usage.InputTokens, e.Usage.OutputTokens)
	case *contract.ErrorEvent:
		return errStyle, fmt.Sprintf("[%s] %s", e.Source, e.Message)
	case *contract.QueueUpdate:
		return dim, fmt.Sprintf("queued: %d steering, %d follow-up", e.Steering, e.FollowUp)
	default:
		return dim, ""
	}
}

func describeMessage(m contract.Message) string {
	switch m := m.(type) {
	case *contract.AssistantMessage:
		return fmt.Sprintf("assistant (%s): %q", m.StopReason, preview(m.Content.Text()))
	case *contract.ToolResultMessage:
		return fmt.Sprintf("tool_result for %s", m.ToolCallID)
	default:
		return fmt.Sprintf("%s: %q", m.Role(), preview(m.(*contract.UserMessage).Content.Text()))
	}
}

func preview(s string) string {
	const n = 60
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
