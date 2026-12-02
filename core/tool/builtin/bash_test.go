package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func needShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" && strings.EqualFold(execenv.Shell(), "cmd.exe") {
		larptest.SkipMissing(t, "bash tool tests need a POSIX shell (Git Bash) on Windows")
	}
}

func bashArgs(cmd string, extra string) string { return `{"command":` + mustJSON(cmd) + extra + `}` }

// countTo prints 1..n, one per line. awk is portable; BSD seq prints large numbers as 1e+06.
func countTo(n int) string {
	return fmt.Sprintf(`awk 'BEGIN { for (i = 1; i <= %d; i++) print i }'`, n)
}

func TestBashOutputAndExitCode(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	// stdout and stderr are separate pipes, so their relative order is not guaranteed.
	res := te.call(Bash(), bashArgs("echo out; echo err >&2", ""))
	if text := res.Content.Text(); res.IsError || !strings.HasSuffix(text, "\n\n[exit code: 0]") ||
		!strings.Contains(text, "out\n") || !strings.Contains(text, "err\n") {
		t.Errorf("%q", text)
	}
	d := details[BashDetails](t, res)
	if d.ExitCode == nil || *d.ExitCode != 0 || d.Truncated || d.TimedOut || d.FullOutputPath != "" {
		t.Errorf("details %+v", d)
	}
	fail := te.call(Bash(), bashArgs("echo nope; exit 3", ""))
	if !fail.IsError || !strings.HasSuffix(fail.Content.Text(), "[exit code: 3]") || *details[BashDetails](t, fail).ExitCode != 3 {
		t.Errorf("non-zero exit: %q", fail.Content.Text())
	}
	quiet := te.call(Bash(), bashArgs("true", ""))
	if quiet.Content.Text() != "(no output)\n\n[exit code: 0]" {
		t.Errorf("no output: %q", quiet.Content.Text())
	}
}

func TestBashRunsInCWDWithNonInteractiveEnv(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	te.write("marker.txt", "x")
	res := te.call(Bash(), bashArgs(`ls; echo "$PAGER $GIT_PAGER $GIT_TERMINAL_PROMPT"`, ""))
	if !strings.Contains(res.Content.Text(), "marker.txt") || !strings.Contains(res.Content.Text(), "cat cat 0") {
		t.Errorf("%q", res.Content.Text())
	}
}

func TestBashStreamsCoalescedUpdates(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	start := time.Now()
	res := te.call(Bash(), bashArgs(`for i in 1 2 3 4 5; do echo line$i; echo err$i >&2; sleep 0.12; done`, ""))
	elapsed := time.Since(start)
	if res.IsError {
		t.Fatal(res.Content.Text())
	}
	var out, errOut strings.Builder
	for _, u := range te.updates {
		if u.Kind != contract.UpdateOutput {
			t.Errorf("update kind %s", u.Kind)
		}
		if u.Stream == "stdout" {
			out.WriteString(u.Chunk)
		} else {
			errOut.WriteString(u.Chunk)
		}
	}
	if out.String() != "line1\nline2\nline3\nline4\nline5\n" || errOut.String() != "err1\nerr2\nerr3\nerr4\nerr5\n" {
		t.Errorf("streamed stdout %q stderr %q", out.String(), errOut.String())
	}
	if len(te.updates) < 4 {
		t.Errorf("only %d updates: output was not streamed", len(te.updates))
	}
	// At most two updates per 100ms tick, plus a final flush.
	if limit := int(elapsed/bashUpdateEvery)*2 + 2; len(te.updates) > limit {
		t.Errorf("%d updates in %s exceeds the ~20/s cap (%d)", len(te.updates), elapsed, limit)
	}
}

func TestBashTimeout(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	start := time.Now()
	res := te.call(Bash(), bashArgs("echo started; sleep 30", `,"timeoutSec":1`))
	if !res.IsError || !strings.Contains(res.Content.Text(), "started") || !strings.HasSuffix(res.Content.Text(), "Command timed out after 1s and was killed.") {
		t.Errorf("%q", res.Content.Text())
	}
	d := details[BashDetails](t, res)
	if !d.TimedOut || d.ExitCode != nil || time.Since(start) > 10*time.Second {
		t.Errorf("details %+v after %s", d, time.Since(start))
	}
	raw, _ := json.Marshal(d)
	if !strings.Contains(string(raw), `"exitCode":null`) {
		t.Errorf("killed process must report exitCode null: %s", raw)
	}
}

func TestBashAbort(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	ctx, cancel := context.WithCancel(bg)
	te.tc.Update = func(u contract.ToolUpdate) {
		if strings.Contains(u.Chunk, "ready") {
			cancel()
		}
	}
	res, err := Bash().Execute(ctx, json.RawMessage(bashArgs("echo ready; sleep 30", "")), te.tc)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.HasSuffix(res.Content.Text(), "Command aborted.") || !strings.Contains(res.Content.Text(), "ready") {
		t.Errorf("%q", res.Content.Text())
	}
	if d := details[BashDetails](t, res); !d.Aborted || d.ExitCode != nil {
		t.Errorf("details %+v", d)
	}
}

func TestBashTimeoutValidation(t *testing.T) {
	te := newEnv(t)
	for _, extra := range []string{`,"timeoutSec":0`, `,"timeoutSec":601`, `,"timeoutSec":1.5`} {
		if res := te.call(Bash(), bashArgs("true", extra)); !res.IsError || !strings.Contains(res.Content.Text(), "timeoutSec") {
			t.Errorf("%s accepted: %q", extra, res.Content.Text())
		}
	}
	if res := te.call(Bash(), `{"command":""}`); !res.IsError {
		t.Error("empty command accepted")
	}
}

func TestBashTruncatesAndSavesFullOutput(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	res := te.call(Bash(), bashArgs(countTo(5000), ""))
	text := res.Content.Text()
	d := details[BashDetails](t, res)
	if res.IsError || !d.Truncated || d.FullOutputPath == "" {
		t.Fatalf("details %+v", d)
	}
	defer func() { _ = te.tc.Env.Remove(bg, d.FullOutputPath) }() // the file lives in the env (maybe a container)
	if !strings.HasPrefix(text, "1\n2\n3\n") || !strings.Contains(text, "\n200\n") || strings.Contains(text, "\n201\n") {
		t.Errorf("head wrong: %q", text[:40])
	}
	if !strings.Contains(text, "\n3201\n") || strings.Contains(text, "\n3200\n") || !strings.Contains(text, "5000\n\n[exit code: 0]") {
		t.Error("tail wrong")
	}
	if !strings.Contains(text, "[... 3000 lines omitted (5000 lines, 23893 bytes in total); full output saved to "+d.FullOutputPath) {
		t.Errorf("note missing in:\n%s", text)
	}
	full, err := te.tc.Env.ReadFile(bg, d.FullOutputPath)
	if err != nil || bytes.Count(full, []byte("\n")) != 5000 {
		t.Errorf("full output file: %d lines, %v", bytes.Count(full, []byte("\n")), err)
	}
	if len(text) > 52*1024 {
		t.Errorf("result is %d bytes", len(text))
	}
}

func TestBashMillionLines(t *testing.T) {
	needShell(t)
	if testing.Short() {
		t.Skip("large output")
	}
	te := newEnv(t)
	start := time.Now()
	var res contract.ToolResult
	peak := larptest.PeakHeap(func() { res = te.call(Bash(), bashArgs(countTo(1000000), "")) })
	d := time.Since(start)
	t.Logf("1M lines: %s, peak heap %d MB", d, peak>>20)
	// The 5 s budget (docs/perf.md) is for a normal build; the race detector slows the copy loop
	// several times over, so under it the check only catches a hang.
	budget := 5 * time.Second
	if raceEnabled {
		budget = 30 * time.Second
	}
	if d > budget {
		t.Errorf("took %s (budget %s)", d, budget)
	}
	if peak > 200<<20 { // CORE-049 budget; docs/perf.md
		t.Errorf("peak heap %d MB (budget 200 MB)", peak>>20)
	}
	det := details[BashDetails](t, res)
	defer func() { _ = te.tc.Env.Remove(bg, det.FullOutputPath) }()
	text := res.Content.Text()
	if !det.Truncated || !strings.HasPrefix(text, "1\n2\n") || !strings.Contains(text, "999999\n1000000\n\n[exit code: 0]") ||
		!strings.Contains(text, "1000000 lines, 6888896 bytes in total") {
		t.Errorf("text head %q tail %q", text[:20], text[len(text)-60:])
	}
	if !strings.Contains(text, fmt.Sprintf("[... %d lines omitted", 1000000-bashHeadLines-bashTailLines)) {
		t.Error("omitted count wrong")
	}
	full, _ := te.tc.Env.ReadFile(bg, det.FullOutputPath)
	if bytes.Count(full, []byte("\n")) != 1000000 {
		t.Errorf("full file has %d lines", bytes.Count(full, []byte("\n")))
	}
}

func TestCaptureMemoryIsBounded(t *testing.T) {
	te := newEnv(t)
	c := &capture{ctx: bg, env: te.tc.Env}
	chunk := bytes.Repeat([]byte("0123456789abcdef\n"), 1000) // 17 KB
	for range 600 {                                           // ~10 MB
		c.write(chunk)
	}
	if c.all != nil || len(c.head) > bashHeadKeep || len(c.tail) > 2*bashTailKeep || c.spill == nil {
		t.Errorf("all=%d head=%d tail=%d spill=%v", len(c.all), len(c.head), len(c.tail), c.spill)
	}
	_, truncated, path := c.render(bg)
	defer func() { _ = te.tc.Env.Remove(bg, path) }()
	if fi, err := te.tc.Env.Stat(bg, path); !truncated || err != nil || fi == nil || fi.Size != int64(600*len(chunk)) {
		t.Errorf("spill file %v %v", fi, err)
	}
	c.write(nil) // no-op
}

// brokenEnv fails selected ExecEnv operations.
type brokenEnv struct {
	contract.ExecEnv
	execErr, tempErr error
}

func (b brokenEnv) Exec(ctx context.Context, s contract.ExecSpec, o contract.ExecOptions) (contract.ExecResult, error) {
	if b.execErr != nil {
		return contract.ExecResult{}, b.execErr
	}
	return b.ExecEnv.Exec(ctx, s, o)
}

func (b brokenEnv) CreateTemp(ctx context.Context, p string) (contract.TempFile, error) {
	if b.tempErr != nil {
		return nil, b.tempErr
	}
	return b.ExecEnv.CreateTemp(ctx, p)
}

func TestBashEnvFailures(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	te.tc.Env = brokenEnv{ExecEnv: te.tc.Env, execErr: errors.New("no shell here")}
	if res := te.call(Bash(), bashArgs("true", "")); !res.IsError || !strings.Contains(res.Content.Text(), "Cannot run the command: no shell here") {
		t.Errorf("%q", res.Content.Text())
	}
	te2 := newEnv(t)
	te2.tc.Env = brokenEnv{ExecEnv: te2.tc.Env, tempErr: errors.New("disk full")}
	res := te2.call(Bash(), bashArgs(countTo(5000), ""))
	if !strings.Contains(res.Content.Text(), "the full output could not be saved: disk full") || details[BashDetails](t, res).FullOutputPath != "" {
		t.Errorf("%q", res.Content.Text()[:300])
	}
	te3 := newEnv(t)
	te3.tc.Env = nil
	if res := te3.call(Bash(), bashArgs("true", "")); !res.IsError {
		t.Error("no env accepted")
	}
}

func TestBashInvalidUTF8OutputIsSanitizedInUpdates(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	te.call(Bash(), bashArgs(`printf 'ok\377\376\n'`, ""))
	for _, u := range te.updates {
		if !utf8.ValidString(u.Chunk) {
			t.Errorf("invalid chunk %q", u.Chunk)
		}
	}
}

func TestBashConcurrencyAndNoUpdateFunc(t *testing.T) {
	if c := Bash().Concurrency(json.RawMessage(`{"command":"x"}`), nil); c.Mode != contract.ConcurrencyExclusive {
		t.Errorf("%+v", c)
	}
	needShell(t)
	te := newEnv(t)
	te.tc.Update = nil
	if res := te.call(Bash(), bashArgs("echo hi", "")); res.IsError {
		t.Error(res.Content.Text())
	}
}

func TestBashKilledBySignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals are a POSIX concept")
	}
	te := newEnv(t)
	res := te.call(Bash(), bashArgs("echo before; kill -9 $$", ""))
	text := res.Content.Text()
	if !res.IsError || !strings.Contains(text, "before\n") || !strings.HasSuffix(text, "[killed by signal: killed]") {
		t.Errorf("%q", text)
	}
	if d := details[BashDetails](t, res); d.ExitCode != nil || d.Aborted || d.TimedOut {
		t.Errorf("details %+v", d)
	}
	if or("", "x") != "x" || or("y", "x") != "y" {
		t.Error("or")
	}
}

func TestRunUserBash(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	ctx := context.Background()
	res, err := RunUserBash(ctx, te.tc.Env, "echo out; echo err >&2")
	if err != nil || res.Cancelled || res.Truncated || res.ExitCode == nil || *res.ExitCode != 0 ||
		!strings.Contains(res.Output, "out") || !strings.Contains(res.Output, "err") || strings.Contains(res.Output, "exit code") {
		t.Errorf("%+v %v", res, err)
	}
	res, _ = RunUserBash(ctx, te.tc.Env, "echo bad; exit 7")
	if res.ExitCode == nil || *res.ExitCode != 7 || strings.TrimSpace(res.Output) != "bad" {
		t.Errorf("exit code: %+v", res)
	}
	if res, _ = RunUserBash(ctx, te.tc.Env, "true"); res.Output != "" || res.ExitCode == nil {
		t.Errorf("no output: %+v", res)
	}
	// Long output is cut and the full text saved, as for the tool.
	res, err = RunUserBash(ctx, te.tc.Env, countTo(50000))
	if err != nil || !res.Truncated || res.FullOutputPath == "" || !strings.Contains(res.Output, "lines omitted") || !strings.HasSuffix(strings.TrimSpace(res.Output), "50000") {
		t.Errorf("truncated: %v truncated=%v path=%q", err, res.Truncated, res.FullOutputPath)
	}
	full, _ := os.ReadFile(res.FullOutputPath)
	if full := string(full); !strings.HasPrefix(full, "1\n") || !strings.HasSuffix(strings.TrimSpace(full), "50000") {
		t.Error("the saved output is not the full output")
	}
	// Cancelling stops the command and reports it; there is no exit code.
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	res, err = RunUserBash(cctx, te.tc.Env, "echo begun; sleep 30")
	if err != nil || !res.Cancelled || res.ExitCode != nil || time.Since(start) > 10*time.Second || !strings.Contains(res.Output, "begun") {
		t.Errorf("cancelled: %+v %v after %v", res, err, time.Since(start))
	}
	if _, err := RunUserBash(ctx, nil, "true"); err == nil {
		t.Error("no environment accepted")
	}
}

// TestRunUserBashStream: the output also reaches the callback as it arrives, stdout and stderr.
func TestRunUserBashStream(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	var mu sync.Mutex
	var seen strings.Builder
	res, err := RunUserBashStream(context.Background(), te.tc.Env, "echo out; echo err >&2", func(chunk []byte) {
		mu.Lock()
		defer mu.Unlock()
		seen.Write(chunk)
	})
	mu.Lock()
	defer mu.Unlock()
	if err != nil || !strings.Contains(seen.String(), "out") || !strings.Contains(seen.String(), "err") || res.Output == "" {
		t.Errorf("streamed %q, result %+v, %v", seen.String(), res, err)
	}
}

// pi calls the parameter "timeout"; it is accepted next to timeoutSec.
func TestBashAcceptsPiTimeoutName(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	res := te.call(Bash(), `{"command":"sleep 5","timeout":1}`)
	if !res.IsError || !strings.Contains(res.Content.Text(), "timed out after 1s") {
		t.Errorf("%q", res.Content.Text())
	}
}

// A pipe reports the last command's status, so `go test | tail` exits 0 on a failing run. The result
// says so when the output looks like a failure (ISSUES.md #21).
func TestBashNotesAPipeThatHidesAFailure(t *testing.T) {
	needShell(t)
	te := newEnv(t)
	res := te.call(Bash(), bashArgs("printf -- '--- FAIL: TestX (0.00s)\\nFAIL\\n' | tail -5", ""))
	text := res.Content.Text()
	if res.IsError || !strings.Contains(text, "[exit code: 0]\n"+pipeNote) {
		t.Errorf("no note on a pipe that hid a failure: %q", text)
	}
	if d := details[BashDetails](t, res); !d.PipeMasksFailure || d.ExitCode == nil || *d.ExitCode != 0 {
		t.Errorf("details %+v", d)
	}

	for name, cmd := range map[string]string{
		"a failure line, no pipe":     "printf 'FAIL\\n'",
		"a pipe, nothing failed":      "printf 'ok\\nPASS\\n' | tail -5",
		"a pipe, the word mid-line":   "printf 'this does not FAIL\\n' | cat",
		"a list, not a pipe":          "printf 'FAIL\\n'; true",
		"a pipe that really failed":   "printf 'FAIL\\n' | tail -1; exit 1",
		"the pipe's last stage fails": "printf 'FAIL\\n' | grep nomatch",
	} {
		res := te.call(Bash(), bashArgs(cmd, ""))
		if strings.Contains(res.Content.Text(), pipeNote) || details[BashDetails](t, res).PipeMasksFailure {
			t.Errorf("%s: noted: %q", name, res.Content.Text())
		}
	}
}
