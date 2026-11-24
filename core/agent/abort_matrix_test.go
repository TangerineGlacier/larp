package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// abortCase cancels a run at one stage of the loop.
type abortCase struct {
	name string
	// first is the scripted first response; "again" prompts always get a text reply.
	first larptest.TurnScript
	// pause, when set, aborts once the provider reaches the n-th event of this kind.
	pauseKind string
	pauseN    int
	// tools are registered on the agent. A tool may call abortNow() itself.
	tools func(abortNow func()) []contract.Tool
	// transform, when set, is used as Options.TransformContext.
	transform func(abortNow func()) contract.TransformContextHook
	// exts, when set, are the agent's extensions.
	exts func(abortNow func()) []contract.Extension
	// approver, when set, is Options.Approver.
	approver func(abortNow func()) contract.Approver
	// preCancel aborts through the caller's context before the run starts.
	preCancel bool
	// check runs extra assertions after the abort.
	check func(t *testing.T, a *Agent, events []contract.Event)
}

// blockingTool waits for the run to be cancelled.
func blockingTool(name string, conc contract.Concurrency, started func()) contract.Tool {
	return schedTool{name: name, conc: fixed(conc), run: func(ctx context.Context, _ string) (contract.ToolResult, error) {
		if started != nil {
			started()
		}
		<-ctx.Done()
		return contract.ToolResult{}, ctx.Err()
	}}
}

// abortingConcurrency is a tool whose Concurrency call (the prepare phase) aborts the run.
type abortingConcurrency struct {
	contract.Tool
	abortNow func()
}

func (a abortingConcurrency) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	a.abortNow()
	return tool.Exclusive()
}

func abortMatrix() []abortCase {
	text := larptest.Turn().Chunk(1).Thinking("think", "sig").Text("abcdef").Build()
	calls := larptest.Turn().Chunk(2).Text("calling").ToolCall("echo", `{"text":"a"}`).ToolCall("echo", `{"text":"bb"}`).Build()
	return []abortCase{
		{
			name: "before first provider call", first: text, preCancel: true,
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				for _, ms := range ofType[*contract.MessageStart](events) {
					if ms.Message.Role() != contract.RoleUser {
						t.Errorf("a %s message started although the run was cancelled first", ms.Message.Role())
					}
				}
			},
		},
		{
			name: "during TransformContext", first: text,
			transform: func(abortNow func()) contract.TransformContextHook {
				var fired atomic.Bool
				return func(ctx context.Context, req *contract.Request, _ contract.TurnInfo) (*contract.Request, error) {
					if fired.CompareAndSwap(false, true) { // only the first run is aborted
						abortNow()
						<-ctx.Done()
					}
					return req, nil
				}
			},
		},
		{name: "after stream start", first: text, pauseKind: contract.StreamTypeThinkingDelta, pauseN: 1},
		{name: "mid thinking", first: text, pauseKind: contract.StreamTypeThinkingDelta, pauseN: 3},
		{name: "mid text", first: text, pauseKind: contract.StreamTypeTextDelta, pauseN: 3},
		{name: "mid tool-call args", first: calls, pauseKind: contract.StreamTypeToolCallArgs, pauseN: 2},
		{name: "after done, before tools", first: calls, pauseKind: contract.StreamTypeDone, pauseN: 1},
		{
			name: "during prepare (Concurrency)", first: calls,
			tools: func(abortNow func()) []contract.Tool {
				return []contract.Tool{abortingConcurrency{Tool: echoTool(), abortNow: abortNow}}
			},
		},
		{
			name:  "during shared tools",
			first: larptest.Turn().ToolCall("wait", `{"id":"1"}`).ToolCall("wait", `{"id":"2"}`).ToolCall("echo", `{"text":"x"}`).Build(),
			tools: func(abortNow func()) []contract.Tool {
				var n atomic.Int32
				return []contract.Tool{echoTool(), blockingTool("wait", tool.Shared(), func() {
					if n.Add(1) == 2 {
						abortNow()
					}
				})}
			},
		},
		{
			name: "during BeforeToolCall", first: calls,
			exts: func(abortNow func()) []contract.Extension {
				var fired atomic.Bool
				return []contract.Extension{testExt{"aborter", func(api contract.ExtensionAPI) error {
					api.BeforeToolCall(func(ctx context.Context, _ contract.ToolCallInfo) (contract.BeforeDecision, error) {
						if fired.CompareAndSwap(false, true) {
							abortNow()
							<-ctx.Done() // the hook sees the run context end
						}
						return contract.BeforeDecision{}, nil
					})
					return nil
				}}}
			},
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				for _, e := range ofType[*contract.ToolExecutionEnd](events) {
					if !strings.Contains(e.Result.Content.Text(), "Aborted by user before this tool call ran.") {
						t.Errorf("call ran after an abort in BeforeToolCall: %q", e.Result.Content.Text())
					}
				}
				if errs := hookErrors(events); len(errs) != 0 {
					t.Errorf("abort reported as hook failure: %+v", errs)
				}
			},
		},
		{
			// Every call asks and the approver aborts the run on the first request, then waits.
			name: "while waiting for approval", first: calls,
			exts: func(func()) []contract.Extension {
				return []contract.Extension{asker("gate", []string{"echo"}, func(contract.ToolCallInfo) *contract.ApprovalRequest {
					return &contract.ApprovalRequest{Title: "t"}
				})}
			},
			approver: func(abortNow func()) contract.Approver {
				var fired atomic.Bool
				return contract.ApproverFunc(func(ctx context.Context, _ contract.ApprovalRequest) (contract.ApprovalResponse, error) {
					if fired.CompareAndSwap(false, true) {
						abortNow()
					}
					<-ctx.Done()
					return contract.ApprovalResponse{}, ctx.Err()
				})
			},
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				ends := ofType[*contract.ToolExecutionEnd](events)
				if len(ends) != 2 {
					t.Fatalf("%d tool results, want one per call", len(ends))
				}
				for _, e := range ends {
					if !strings.Contains(e.Result.Content.Text(), "Aborted by user before this tool call ran.") {
						t.Errorf("call ran or was answered otherwise after the abort: %q", e.Result.Content.Text())
					}
				}
				resolved := ofType[*contract.ApprovalResolved](events)
				if len(resolved) != 1 || resolved[0].By != contract.ByAbort || resolved[0].Choice != contract.Deny {
					t.Errorf("approval_resolved %+v: the waiting request must resolve by abort, and the second call must never be asked", resolved)
				}
				if errs := hookErrors(events); len(errs) != 0 {
					t.Errorf("abort reported as hook failure: %+v", errs)
				}
			},
		},
		{
			name: "during AfterToolCall", first: calls,
			exts: func(abortNow func()) []contract.Extension {
				var fired atomic.Bool
				return []contract.Extension{testExt{"aborter", func(api contract.ExtensionAPI) error {
					api.AfterToolCall(func(ctx context.Context, _ contract.ToolCallInfo, _ contract.ToolResult) (*contract.ResultOverride, error) {
						if fired.CompareAndSwap(false, true) {
							abortNow()
							<-ctx.Done()
							return nil, ctx.Err()
						}
						return nil, nil
					})
					return nil
				}}}
			},
			check: func(t *testing.T, _ *Agent, events []contract.Event) {
				if errs := hookErrors(events); len(errs) != 0 {
					t.Errorf("abort reported as hook failure: %+v", errs)
				}
			},
		},
		{
			name:  "between turns",
			first: larptest.Turn().ToolCall("stop", `{}`).Build(),
			tools: func(abortNow func()) []contract.Tool {
				return []contract.Tool{funcTool{"stop", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
					abortNow()
					return tool.Text("done"), nil
				}}}
			},
		},
	}
}

func TestAbortMatrix(t *testing.T) {
	for _, tc := range abortMatrix() {
		t.Run(tc.name, func(t *testing.T) {
			larptest.CheckNoLeaks(t)
			runAbortCase(t, tc, nil, nil)
		})
	}
}

// runAbortCase runs one case and returns the agent for further checks. env and files are
// optional tool-environment settings.
func runAbortCase(t *testing.T, tc abortCase, env contract.ExecEnv, files contract.FileTracker) *Agent {
	t.Helper()
	m := larptest.NewMockProviderFunc(func(req *contract.Request, call int) larptest.TurnScript {
		if last, ok := req.Messages[len(req.Messages)-1].(*contract.UserMessage); ok && last.Content.Text() == "again" {
			return larptest.Turn().Text("recovered").Build()
		}
		if call == 0 {
			return tc.first
		}
		return larptest.Turn().Text("unexpected extra turn").Build()
	})
	var a *Agent
	abortNow := func() { a.Abort() }
	var tools []contract.Tool
	if tc.tools != nil {
		tools = tc.tools(abortNow)
	} else {
		tools = []contract.Tool{echoTool()}
	}
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Provider: m, Tools: reg, Env: env, Files: files, NewID: counterIDs()}
	if env != nil {
		opts.CWD = env.CWD()
	}
	if tc.transform != nil {
		opts.TransformContext = tc.transform(abortNow)
	}
	if tc.exts != nil {
		opts.Extensions = tc.exts(abortNow)
	}
	if tc.approver != nil {
		opts.Approver = tc.approver(abortNow)
	}
	a, err = New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)

	var pause *larptest.Pause
	if tc.pauseKind != "" {
		pause = m.PauseAt(tc.pauseKind, tc.pauseN)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if tc.preCancel {
		cancel()
	}
	r, err := a.PromptText(ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	if pause != nil {
		go func() {
			select {
			case <-pause.Reached():
				a.Abort()
			case <-r.Done():
			}
		}()
	}
	events := collectWithTimeout(t, r, 30*time.Second)
	res := r.Wait()

	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatalf("event order:\n%v", err)
	}
	ends := ofType[*contract.AgentEnd](events)
	if len(ends) != 1 || ends[0].Reason != contract.EndAborted || res.Reason != contract.EndAborted {
		t.Fatalf("want exactly one agent_end{aborted}; got %d ends, result %s\nevents: %s", len(ends), res.Reason, types(events))
	}
	larptest.AssertConsistent(t, a.Messages())
	if tc.check != nil {
		tc.check(t, a, events)
	}

	// The agent is reusable and sends a consistent context.
	r2, err := a.PromptText(context.Background(), "again")
	if err != nil {
		t.Fatalf("prompt after abort: %v", err)
	}
	collectWithTimeout(t, r2, 30*time.Second)
	if res2 := r2.Wait(); res2.Reason != contract.EndCompleted || res2.FinalMessage.Content.Text() != "recovered" {
		t.Fatalf("run after abort: %+v", res2)
	}
	reqs := m.Requests()
	larptest.AssertConsistent(t, reqs[len(reqs)-1].Messages)
	return a
}

func TestAbortMatrixBashWithGrandchild(t *testing.T) {
	if runtime.GOOS == "windows" && strings.EqualFold(execenv.Shell(), "cmd.exe") {
		larptest.SkipMissing(t, "needs a POSIX shell (Git Bash) on Windows")
	}
	larptest.CheckNoLeaks(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env, err := execenv.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.ToSlash(filepath.Join(dir, "child.pid"))
	cmd := `sleep 60 & echo ` + osPID("$!") + ` > "` + pidFile + `"; echo started; wait`
	tc := abortCase{
		name:  "during bash with grandchild",
		first: larptest.Turn().ToolCall("bash", `{"command":`+strconv.Quote(cmd)+`}`).Build(),
		tools: func(abortNow func()) []contract.Tool {
			return []contract.Tool{onExecute{Tool: builtin.Bash(), start: func() {
				go func() { // abort once the grandchild exists
					for range 1000 {
						if b, err := os.ReadFile(filepath.FromSlash(pidFile)); err == nil && len(strings.TrimSpace(string(b))) > 0 {
							abortNow()
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}}}
		},
		check: func(t *testing.T, _ *Agent, events []contract.Event) {
			end := ofType[*contract.ToolExecutionEnd](events)[0]
			if !strings.Contains(end.Result.Content.Text(), "Command aborted.") {
				t.Errorf("bash result: %q", end.Result.Content.Text())
			}
			b, _ := os.ReadFile(filepath.FromSlash(pidFile))
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatalf("pid file: %q", b)
			}
			deadline := time.Now().Add(3 * time.Second)
			for processExists(pid) {
				if time.Now().After(deadline) {
					t.Fatalf("grandchild %d survived the abort", pid)
				}
				time.Sleep(20 * time.Millisecond)
			}
		},
	}
	runAbortCase(t, tc, env, execenv.NewTracker())
}

// onExecute wraps a tool and calls start when it begins executing (the agent is fully
// constructed by then, unlike while tools are being built).
type onExecute struct {
	contract.Tool
	start func()
}

func (o onExecute) Execute(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
	o.start()
	return o.Tool.Execute(ctx, args, tc)
}
