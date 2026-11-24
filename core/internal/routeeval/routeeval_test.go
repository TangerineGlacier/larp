package routeeval

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// goEnv runs the tasks' checks offline, on the installed toolchain, outside any workspace.
var goEnv = []string{"GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GOPROXY=off"}

func overlay(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		return copyFile(path, filepath.Join(dst, rel))
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestTaskSet: there are at least 10 tasks; each fails as given and passes with its reference
// solution, and the protected tests are restored before the check (CORE-108).
func TestTaskSet(t *testing.T) {
	tasks, err := LoadTasks("testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) < 10 {
		t.Fatalf("%d tasks, want at least 10", len(tasks))
	}
	levels := map[string]int{}
	for _, task := range tasks {
		levels[task.Difficulty]++
		t.Run(task.Name, func(t *testing.T) {
			if runtime.GOOS == "windows" && slices.Contains(task.Check, "-race") {
				t.Skip("the race detector needs cgo")
			}
			if len(task.Protect) == 0 {
				t.Fatal("no protected files")
			}
			ws := t.TempDir()
			if err := task.Workspace(ws); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(ws, TaskFile)); err == nil {
				t.Error("task.json was copied into the workspace")
			}
			if ok, out, err := task.RunCheck(context.Background(), ws, goEnv); ok || err != nil {
				t.Fatalf("passes before any change (%v):\n%s", err, out)
			}
			overlay(t, filepath.Join("testdata/solutions", task.Name), ws)
			// Weakening a test does not help: the check restores it.
			if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(task.Protect[0])), []byte("package task\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if ok, out, err := task.RunCheck(context.Background(), ws, goEnv); !ok || err != nil {
				t.Fatalf("the reference solution fails (%v):\n%s", err, out)
			}
		})
	}
	if levels["easy"] == 0 || levels["medium"] == 0 || levels["hard"] == 0 {
		t.Errorf("difficulties %v: want a mix", levels)
	}
}

func TestLoadTasksErrors(t *testing.T) {
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		"no prompt":              `{"check":["true"]}`,
		"no check":               `{"prompt":"x"}`,
		"unknown key":            `{"prompt":"x","check":["true"],"extra":1}`,
		"bad json":               `{`,
		"missing protected file": `{"prompt":"x","check":["true"],"protect":["gone_test.go"]}`,
	} {
		dir := t.TempDir()
		write(filepath.Join(dir, "t"), TaskFile, body)
		if _, err := LoadTasks(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := LoadTasks(t.TempDir()); err == nil {
		t.Error("an empty task set was accepted")
	}
	if _, err := LoadTasks(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing directory was accepted")
	}
	// Directories without task.json, and files, are not tasks.
	dir := t.TempDir()
	write(filepath.Join(dir, "a"), TaskFile, `{"prompt":"x","check":["true"]}`)
	write(filepath.Join(dir, "notes"), "README", "x")
	write(dir, "file.txt", "x")
	if tasks, err := LoadTasks(dir); err != nil || len(tasks) != 1 || tasks[0].Name != "a" {
		t.Errorf("tasks %v, %v", tasks, err)
	}
	if _, _, err := (Task{Dir: dir, Check: []string{filepath.Join(dir, "no-such-command")}}).RunCheck(context.Background(), dir, nil); err == nil {
		t.Error("a check that cannot start is not an error")
	}
}

// fakeClock drives a Limiter without waiting.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
	return nil
}

func fakeLimiter(l Limit) (*Limiter, *fakeClock) {
	c := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	lim := NewLimiter(l)
	lim.now, lim.sleep = c.Now, c.Sleep
	return lim, c
}

// TestLimiter: requests wait until the last minute's requests and tokens leave room; the actual
// token count replaces the estimate; an oversized request goes alone.
func TestLimiter(t *testing.T) {
	ctx := context.Background()
	lim, clock := fakeLimiter(Limit{RPM: 2, TPM: 1000})
	start := clock.Now()
	at1, _ := lim.Wait(ctx, 400)
	at2, _ := lim.Wait(ctx, 400)
	if !at1.Equal(start) || !at2.Equal(start) {
		t.Fatalf("the first two requests waited")
	}
	// A third request breaks the RPM limit: it waits for the first to leave the window.
	at3, _ := lim.Wait(ctx, 10)
	if d := at3.Sub(start); d < time.Minute {
		t.Errorf("third request after %s", d)
	}
	// Tokens: 800 settled down to 100, so 850 more fit at once (RPM is not the limit here).
	lim, clock = fakeLimiter(Limit{TPM: 1000})
	start = clock.Now()
	a, _ := lim.Wait(ctx, 800)
	lim.Settle(a, 100)
	if b, _ := lim.Wait(ctx, 850); !b.Equal(start) {
		t.Errorf("a settled request still counted its estimate")
	}
	if c, _ := lim.Wait(ctx, 500); c.Sub(start) < time.Minute {
		t.Errorf("TPM not enforced: waited %s", c.Sub(start))
	}
	// A request larger than the budget goes alone once the window is empty.
	lim, clock = fakeLimiter(Limit{TPM: 100})
	start = clock.Now()
	if a, _ := lim.Wait(ctx, 5000); !a.Equal(start) {
		t.Error("an oversized request waited for an empty window")
	}
	if b, _ := lim.Wait(ctx, 5000); b.Sub(start) < time.Minute {
		t.Error("the second oversized request did not wait")
	}
	lim.Settle(time.Unix(1, 0), 5) // unknown: ignored
	// No limits: nothing waits.
	lim, clock = fakeLimiter(Limit{})
	for range 100 {
		if a, _ := lim.Wait(ctx, 1_000_000); !a.Equal(clock.Now()) {
			t.Fatal("waited with no limits")
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	lim, _ = fakeLimiter(Limit{RPM: 1})
	_, _ = lim.Wait(ctx, 1)
	if _, err := lim.Wait(cancelled, 1); err == nil {
		t.Error("a cancelled wait succeeded")
	}
	if err := sleepCtx(cancelled, time.Hour); err == nil {
		t.Error("sleepCtx ignored a cancelled context")
	}
	if err := sleepCtx(ctx, time.Millisecond); err != nil {
		t.Error(err)
	}
}

// TestLimitedProvider: the wrapper reports its own provider name, streams the inner response and
// settles the request's tokens from the reported usage.
func TestLimitedProvider(t *testing.T) {
	inner := larptest.NewMockProvider(larptest.Turn().Text("hi").Usage(30, 5).Build())
	lim, _ := fakeLimiter(Limit{TPM: 1_000_000})
	p := NewLimited(inner, "eval-mock", lim)
	if info := p.Info(); info.Provider != "eval-mock" || info.ID != inner.Info().ID {
		t.Errorf("info %+v", info)
	}
	var text strings.Builder
	var done bool
	for e := range p.Stream(context.Background(), &contract.Request{Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hello"}}}}}) {
		switch e := e.(type) {
		case *contract.StreamTextDelta:
			text.WriteString(e.Delta)
		case *contract.StreamDone:
			done = true
		}
	}
	if text.String() != "hi" || !done {
		t.Errorf("streamed %q, done %v", text.String(), done)
	}
	lim.mu.Lock()
	got := lim.sent[0].tokens
	lim.mu.Unlock()
	if got != 35 {
		t.Errorf("settled tokens %d, want 35", got)
	}

	// A cancelled wait ends the stream with an error; a reader that stops early does not leak.
	lim, _ = fakeLimiter(Limit{RPM: 1})
	p = NewLimited(larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text(strings.Repeat("b", 50)).Build()), "eval-mock", lim)
	for range p.Stream(context.Background(), &contract.Request{}) {
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var failed bool
	for e := range p.Stream(ctx, &contract.Request{}) {
		if _, ok := e.(*contract.StreamError); ok {
			failed = true
		}
	}
	if !failed {
		t.Error("a cancelled wait did not end in an error")
	}
	lim, _ = fakeLimiter(Limit{})
	p = NewLimited(larptest.NewMockProvider(larptest.Turn().Text(strings.Repeat("c", 200)).Build()), "eval-mock", lim)
	ctx, cancel = context.WithCancel(context.Background())
	ch := p.Stream(ctx, &contract.Request{})
	<-ch
	cancel()
	for range ch {
	}
	if estimateTokens(&contract.Request{Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: strings.Repeat("x", 400)}}}}}) < 100 {
		t.Error("estimateTokens")
	}
}

// fakeServer is a ServeFunc that answers one prompt with the events in script, after calling act
// with the workspace (to edit it as an agent would).
func fakeServer(t *testing.T, act func(ws string), events ...contract.Event) ServeFunc {
	return func(ctx context.Context, args []string, stdin io.Reader, stdout, _ io.Writer) error {
		ws := args[slices.Index(args, "--cwd")+1]
		sc := bufio.NewScanner(stdin)
		if !sc.Scan() {
			return errors.New("no prompt")
		}
		var cmd map[string]string
		if err := json.Unmarshal(sc.Bytes(), &cmd); err != nil || cmd["type"] != "prompt" {
			return fmt.Errorf("bad command %s", sc.Bytes())
		}
		if act != nil {
			act(ws)
		}
		enc := json.NewEncoder(stdout)
		_ = enc.Encode(map[string]any{"type": "response", "id": "1", "command": "prompt", "success": true})
		for _, e := range events {
			if err := enc.Encode(e); err != nil {
				return err
			}
		}
		for sc.Scan() { // until stdin closes
		}
		return ctx.Err()
	}
}

// TestRunAndReport: each setup runs each task over RPC; the check decides; the decisions, models,
// usage and cost are collected; the report has a row per setup (CORE-108).
func TestRunAndReport(t *testing.T) {
	tasks, err := LoadTasks("testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	var sum Task
	for _, task := range tasks {
		if task.Name == "sum" {
			sum = task
		}
	}
	cost := 0.25
	solve := func(ws string) { overlay(t, filepath.Join("testdata/solutions", "sum"), ws) }
	escalated := []contract.Event{
		&contract.MessageEnd{Message: &contract.AssistantMessage{Provider: "p", Model: "mid"}},
		&contract.DecisionMade{Hook: "escalate", Action: "escalate", Acted: true},
		&contract.DecisionMade{Hook: "route", Action: "route:frontier", Acted: true},
		&contract.DecisionMade{Hook: "route", Action: "route:small", Acted: false}, // shadow: not counted
		&contract.MessageEnd{Message: &contract.AssistantMessage{Provider: "p", Model: "frontier"}},
		&contract.ToolExecutionEnd{Result: contract.ToolResult{IsError: true}},
		&contract.ProviderRetry{Attempt: 1},
		&contract.AgentEnd{
			Reason: contract.EndCompleted, Turns: 2, Usage: contract.Usage{InputTokens: 100, OutputTokens: 10, Cost: &contract.Cost{Total: cost}},
			FinalMessage: &contract.AssistantMessage{StopReason: contract.StopEndTurn, Content: contract.Blocks{&contract.TextBlock{Text: strings.Repeat("d", 600)}}},
		},
	}
	var progress bytes.Buffer
	results, err := Run(context.Background(), Setup{
		Settings: json.RawMessage(`{"models":{"tiers":{}}}`),
		Configs: []Config{
			{Name: "solves it", Model: "p/mid", Hooks: json.RawMessage(`{"hooks":{}}`)},
		},
		Tasks: []Task{sum}, Serve: fakeServer(t, solve, escalated...), WorkDir: t.TempDir(), MaxTurns: 5, MaxOutputTokens: 1000, CheckEnv: goEnv, Progress: &progress,
	})
	if err != nil {
		t.Fatal(err)
	}
	r := results[0]
	if !r.Passed || r.Turns != 2 || r.CostUSD != cost || r.Escalations != 1 || r.Routes != 1 || r.ModelTurns["p/frontier"] != 1 || r.Reason != "completed" || r.ToolErrors != 1 || r.Retries != 1 || r.DurationMs <= 0 || r.StopReason != "stop" || len(r.FinalText) != 500+len("…") ||
		r.Decisions["route:route:small"] != 1 || r.Decisions["escalate:escalate"] != 1 {
		t.Errorf("result %+v", r)
	}
	if !strings.Contains(progress.String(), "pass") {
		t.Errorf("progress %q", progress.String())
	}

	// A server that does nothing fails the check; one that stops early is an error; the spend cap
	// skips the rest.
	plain := []contract.Event{&contract.ErrorEvent{Message: "boom", Fatal: true}, &contract.AgentEnd{Reason: contract.EndError, Turns: 1, Usage: contract.Usage{Cost: &contract.Cost{Total: 1}}}}
	stopper := func(context.Context, []string, io.Reader, io.Writer, io.Writer) error { return errors.New("crashed") }
	more, err := Run(context.Background(), Setup{
		Configs: []Config{{Name: "does nothing", Args: []string{"--mock", "x"}}},
		Tasks:   []Task{sum, sum}, Serve: fakeServer(t, nil, plain...), WorkDir: t.TempDir(), CheckEnv: goEnv, SpendCap: 0.5,
	})
	if err != nil || len(more) != 2 || more[0].Passed || more[0].Error != "boom" || more[0].CheckOutput == "" || !more[1].Skipped {
		t.Fatalf("results %+v, %v", more, err)
	}
	crashed, _ := Run(context.Background(), Setup{Configs: []Config{{Name: "crash"}}, Tasks: []Task{sum}, Serve: stopper, WorkDir: t.TempDir(), CheckEnv: goEnv, Timeout: time.Minute})
	if len(crashed) != 1 || !strings.Contains(crashed[0].Error, "crashed") {
		t.Errorf("crash: %+v", crashed)
	}
	all := append(append(results, more...), crashed...)

	sums := Summarize(all)
	if len(sums) != 3 || sums[0].PassRate() != 1 || sums[1].Tasks != 1 || sums[1].Skipped != 1 || sums[1].Errors != 1 || sums[2].Errors != 1 || sums[0].ToolErrors != 1 || (Summary{}).PassRate() != 0 {
		t.Errorf("summaries %+v", sums)
	}
	var report, lines bytes.Buffer
	if err := WriteReport(&report, all); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| solves it | 1/1 (100%) | 0.2500 | 110 | 2 | 1 | 1 | 0 | 1 |", "escalate:escalate 1, route:route:frontier 1, route:route:small 1", "1 skipped", "p/frontier 1", "| does nothing | sum | skipped |"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, report.String())
		}
	}
	if err := WriteJSONL(&lines, all); err != nil || strings.Count(lines.String(), "\n") != len(all) {
		t.Errorf("jsonl: %v\n%s", err, lines.String())
	}

	if _, err := Run(context.Background(), Setup{}); err == nil {
		t.Error("a setup without Serve was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, Setup{Configs: []Config{{Name: "x"}}, Tasks: []Task{sum}, Serve: stopper}); err == nil {
		t.Error("a cancelled run did not stop")
	}
	if slug("Mid + escalation") != "mid---escalation" || oneLine(strings.Repeat("x", 200)) == strings.Repeat("x", 200) || tail("abc", 2) != "…bc" {
		t.Error("helpers")
	}
}

// flaky fails its first fails responses with a retryable error, after content when midStream
// is set, and then answers "ok".
type flaky struct {
	mu        sync.Mutex
	calls     int
	fails     int
	midStream bool
}

func (f *flaky) Info() contract.ModelInfo { return contract.ModelInfo{ID: "flaky", Provider: "real"} }

func (f *flaky) Stream(ctx context.Context, _ *contract.Request) <-chan contract.ProviderEvent {
	f.mu.Lock()
	f.calls++
	failing := f.calls <= f.fails
	f.mu.Unlock()
	out := make(chan contract.ProviderEvent, 8)
	go func() {
		defer close(out)
		out <- &contract.StreamStart{Model: "flaky"}
		if failing {
			if f.midStream {
				out <- &contract.StreamTextDelta{Delta: "partial"}
			}
			out <- &contract.StreamError{Error: contract.ProviderError{Message: "overloaded", Code: contract.ErrOverloaded, Retryable: true}}
			return
		}
		out <- &contract.StreamTextDelta{Delta: "ok"}
		out <- &contract.StreamDone{StopReason: contract.StopEndTurn}
	}()
	return out
}

func collect(ch <-chan contract.ProviderEvent) (starts, retries int, text string, err *contract.ProviderError) {
	for e := range ch {
		switch e := e.(type) {
		case *contract.StreamStart:
			starts++
		case *contract.StreamRetry:
			retries++
		case *contract.StreamTextDelta:
			text += e.Delta
		case *contract.StreamError:
			err = &e.Error
		}
	}
	return starts, retries, text, err
}

// TestLimitedRetries: a retryable failure before any content is retried with a StreamRetry and one
// StreamStart in all; a failure after content, or past the retries, is passed on.
func TestLimitedRetries(t *testing.T) {
	lim, _ := fakeLimiter(Limit{})
	f := &flaky{fails: 2}
	p := NewLimited(f, "eval", lim)
	starts, retries, text, err := collect(p.Stream(context.Background(), &contract.Request{}))
	if starts != 1 || retries != 2 || text != "ok" || err != nil || f.calls != 3 {
		t.Errorf("retried: %d starts, %d retries, %q, %v, %d calls", starts, retries, text, err, f.calls)
	}
	f = &flaky{fails: 1, midStream: true}
	_, retries, text, err = collect(NewLimited(f, "eval", lim).Stream(context.Background(), &contract.Request{}))
	if retries != 0 || text != "partial" || err == nil || f.calls != 1 {
		t.Errorf("mid-stream: %d retries, %q, %v", retries, text, err)
	}
	f = &flaky{fails: 10}
	p = NewLimited(f, "eval", lim)
	p.Retries = 2
	_, retries, _, err = collect(p.Stream(context.Background(), &contract.Request{}))
	if retries != 2 || err == nil || f.calls != 3 {
		t.Errorf("past the retries: %d retries, %v, %d calls", retries, err, f.calls)
	}
	// A cancelled wait between attempts ends the stream.
	ctx, cancel := context.WithCancel(context.Background())
	p = NewLimited(&flaky{fails: 10}, "eval", lim)
	p.limiter = &Limiter{limit: Limit{}, window: time.Minute, now: time.Now, sleep: func(context.Context, time.Duration) error { cancel(); return context.Canceled }}
	if _, retries, _, _ = collect(p.Stream(ctx, &contract.Request{})); retries != 1 {
		t.Errorf("cancelled between attempts: %d retries", retries)
	}
}

// TestRerunAfterTransientErrors: a run that ends in an overload is run again from the start; one
// that fails on its merits is not.
func TestRerunAfterTransientErrors(t *testing.T) {
	tasks, err := LoadTasks("testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	sum := tasks[slices.IndexFunc(tasks, func(t Task) bool { return t.Name == "sum" })]
	var mu sync.Mutex
	runs := 0
	overloaded := []contract.Event{&contract.ErrorEvent{Message: "busy", Code: "overloaded", Fatal: true}, &contract.AgentEnd{Reason: contract.EndError, Usage: contract.Usage{Cost: &contract.Cost{Total: 0.1}}}}
	finished := []contract.Event{&contract.AgentEnd{Reason: contract.EndCompleted, Turns: 1, Usage: contract.Usage{Cost: &contract.Cost{Total: 0.2}}}}
	serve := func(ctx context.Context, args []string, in io.Reader, out, errw io.Writer) error {
		mu.Lock()
		runs++
		n := runs
		mu.Unlock()
		if n == 1 {
			return fakeServer(t, nil, overloaded...)(ctx, args, in, out, errw)
		}
		return fakeServer(t, func(ws string) { overlay(t, "testdata/solutions/sum", ws) }, finished...)(ctx, args, in, out, errw)
	}
	var log bytes.Buffer
	results, err := Run(context.Background(), Setup{
		Configs: []Config{{Name: "c"}}, Tasks: []Task{sum}, Serve: serve,
		WorkDir: t.TempDir(), CheckEnv: goEnv, Reruns: 2, RerunWait: time.Millisecond, Progress: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := results[0]; !r.Passed || r.Attempts != 2 || r.CostUSD < 0.29 || !strings.Contains(log.String(), "transient overloaded") {
		t.Errorf("result %+v\n%s", r, log.String())
	}
	// Not transient: no rerun.
	runs = 0
	plain := []contract.Event{&contract.AgentEnd{Reason: contract.EndCompleted}}
	results, _ = Run(context.Background(), Setup{
		Configs: []Config{{Name: "c"}}, Tasks: []Task{sum}, Serve: fakeServer(t, nil, plain...),
		WorkDir: t.TempDir(), CheckEnv: goEnv, Reruns: 2, RerunWait: time.Millisecond,
	})
	if results[0].Attempts != 1 || results[0].Passed {
		t.Errorf("a plain failure was rerun: %+v", results[0])
	}
}

// TestResultsResumeAndCredits: each result is written as it comes; an eval given the results of
// an earlier one runs only what has no finished result there; once the provider says the account
// is out of credits, the runs left are skipped and the failed one is not rerun.
func TestResultsResumeAndCredits(t *testing.T) {
	tasks, err := LoadTasks("testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	sum := tasks[slices.IndexFunc(tasks, func(t Task) bool { return t.Name == "sum" })]
	other := sum
	other.Name = "other"
	var mu sync.Mutex
	runs := 0
	broke := []contract.Event{
		&contract.ErrorEvent{Message: "This request would exceed your available credits (unknown, HTTP 402)", Code: "network", Fatal: true},
		&contract.AgentEnd{Reason: contract.EndError},
	}
	serve := func(ctx context.Context, args []string, in io.Reader, out, errw io.Writer) error {
		mu.Lock()
		runs++
		mu.Unlock()
		return fakeServer(t, nil, broke...)(ctx, args, in, out, errw)
	}
	earlier := []Result{
		{Config: "a", Task: "sum", Passed: true, CostUSD: 0.5},                         // finished: kept
		{Config: "a", Task: "other", Error: "busy", ErrorCode: "overloaded"},           // a provider error: run again
		{Config: "b", Task: "sum", Skipped: true, Error: "spend cap $1.00 reached"},    // skipped: run again
		{Config: "b", Task: "other", Error: "available credits", ErrorCode: "unknown"}, // out of credits: run again
	}
	var buf bytes.Buffer
	results, err := Run(context.Background(), Setup{
		Configs: []Config{{Name: "a"}, {Name: "b"}}, Tasks: []Task{sum, other}, Serve: serve, Done: earlier,
		WorkDir: t.TempDir(), CheckEnv: goEnv, Reruns: 3, RerunWait: time.Millisecond, Results: &buf, SpendCap: 0.1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Errorf("%d runs; want 1: a finished result kept, no rerun out of credits, the rest skipped", runs)
	}
	var got []string
	for _, r := range results {
		got = append(got, fmt.Sprintf("%s/%s passed=%v skipped=%v", r.Config, r.Task, r.Passed, r.Skipped))
	}
	want := []string{"a/sum passed=true skipped=false", "a/other passed=false skipped=false", "b/sum passed=false skipped=true", "b/other passed=false skipped=true"}
	if !slices.Equal(got, want) {
		t.Errorf("results\n%q\nwant\n%q", got, want)
	}
	if r := results[2]; !strings.Contains(r.Error, "out of credits") {
		t.Errorf("skipped for %q, not credits (the spend cap counts only this eval's spending)", r.Error)
	}
	written, err := ReadJSONL(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 3 || written[0].Task != "other" || written[0].Attempts != 1 {
		t.Errorf("written as they came: %+v", written)
	}
	// Read back, a later line for the same setup and task replaces the earlier one.
	var both bytes.Buffer
	_ = WriteJSONL(&both, earlier)
	_ = WriteJSONL(&both, []Result{{Config: "a", Task: "other", Passed: true}})
	read, err := ReadJSONL(&both)
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != 4 || !read[1].Passed {
		t.Errorf("read %+v", read)
	}
}

// TestLongTaskSet checks the context eval's tasks (CORE-112): at least five, each a session of
// several prompts; each fails as given and passes with its reference solution, and its hidden
// acceptance tests are not in the workspace the agent starts from.
func TestLongTaskSet(t *testing.T) {
	tasks, err := LoadTasks("testdata/longtasks")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) < 5 {
		t.Errorf("%d long tasks, want at least 5", len(tasks))
	}
	for _, task := range tasks {
		t.Run(task.Name, func(t *testing.T) {
			if len(task.Prompts) < 4 {
				t.Errorf("%d prompts, want a session of at least 4", len(task.Prompts))
			}
			if len(task.Protect) == 0 || len(task.Hidden) == 0 {
				t.Fatal("a long task needs protected and hidden tests")
			}
			ws := t.TempDir()
			if err := task.Workspace(ws); err != nil {
				t.Fatal(err)
			}
			hiddenTest := regexp.MustCompile(`(?m)^func (Test\w*)\(`)
			for _, h := range task.Hidden {
				if _, err := os.Stat(filepath.Join(ws, filepath.FromSlash(h))); err == nil {
					t.Errorf("hidden file %s is in the workspace", h)
				}
				// The agent writes tests of its own beside them: a hidden test named like one it
				// would write (TestBatch) breaks the build, and the check fails for nothing.
				data, err := os.ReadFile(filepath.Join(task.Dir, filepath.FromSlash(h)))
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range hiddenTest.FindAllStringSubmatch(string(data), -1) {
					if !strings.HasPrefix(m[1], "TestAccept") {
						t.Errorf("hidden test %s in %s: name it TestAccept…, apart from the agent's own tests", m[1], h)
					}
				}
			}
			if ok, out, err := task.RunCheck(context.Background(), ws, goEnv); ok || err != nil {
				t.Fatalf("passes before any change (%v):\n%s", err, out)
			}
			ws = t.TempDir()
			if err := task.Workspace(ws); err != nil {
				t.Fatal(err)
			}
			overlay(t, filepath.Join("testdata/longsolutions", task.Name), ws)
			if ok, out, err := task.RunCheck(context.Background(), ws, goEnv); !ok || err != nil {
				t.Fatalf("the reference solution fails (%v):\n%s", err, out)
			}
		})
	}
}

func TestMergeSettings(t *testing.T) {
	got, err := MergeSettings(
		json.RawMessage(`{"models":{"tiers":{"mid":"a"}},"compaction":{"enabled":true,"reserveTokens":100},"x":[1]}`),
		json.RawMessage(`{"compaction":{"reserveTokens":5},"eviction":{"everyTurns":2},"x":[2]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"compaction":{"enabled":true,"reserveTokens":5},"eviction":{"everyTurns":2},"models":{"tiers":{"mid":"a"}},"x":[2]}`
	if string(got) != want {
		t.Errorf("merged %s\nwant   %s", got, want)
	}
	if got, _ := MergeSettings(nil, json.RawMessage(`{"a":1}`)); string(got) != `{"a":1}` {
		t.Errorf("no base: %s", got)
	}
	if _, err := MergeSettings(json.RawMessage(`{}`), json.RawMessage(`{`)); err == nil {
		t.Error("a bad overlay is not an error")
	}
}

func TestContextReport(t *testing.T) {
	results := []Result{
		{
			Config: "baseline", Task: "a", Passed: true, Runs: 3, Turns: 9, CostUSD: 0.01, ContextTokens: []int64{1000, 3000, 5000, 9000}, RunStarts: []int{0, 2, 3},
			CacheReadTokens: 9000, Usage: contract.Usage{OutputTokens: 400}, CacheWaste: contract.CacheWaste{MissedTokens: 2000, MissCount: 1},
		},
		{Config: "baseline", Task: "b", Skipped: true},
		{
			Config: "evict", Task: "a", Runs: 3, Turns: 8, ContextTokens: []int64{1000, 3000, 2000, 4000}, RunStarts: []int{0, 2, 3},
			CacheReadTokens: 2500, Compactions: map[string]int{"threshold": 1}, CompactionsFailed: 1, Evictions: 2, Error: "a | b",
		},
	}
	sums := SummarizeContext(results)
	if len(sums) != 2 {
		t.Fatalf("%d summaries", len(sums))
	}
	b := sums[0]
	if b.Tasks != 1 || b.Skipped != 1 || b.Calls != 4 || b.PromptTokens != 18000 || b.MaxContext != 9000 || b.LastContext != 9000 || b.MeanContext() != 4500 || b.HitRatio() != 0.5 {
		t.Errorf("baseline %+v", b)
	}
	if e := sums[1]; e.Compactions != 1 || e.CompactionsFailed != 1 || e.Evictions != 2 || e.HitRatio() != 0.25 {
		t.Errorf("evict %+v", e)
	}
	var out strings.Builder
	if err := WriteContextReport(&out, results); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| baseline | 1/1, 1 skipped | 0.0100 | 4 | 4.5k | 9.0k | 9.0k | 18000 | 400 | 50.0% | 0 | 2000 (1) | 0 | 0 |",
		"| evict | a | fail | 3 | 8 | 0.0000 | 25.0% | 1 | 2 | 1.0k, 2.0k, 4.0k → 4.0k | a \\| b |",
		"| 1 (+1 failed) | 2 |",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
}
