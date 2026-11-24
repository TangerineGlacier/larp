package background

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func longCommand() string {
	if runtime.GOOS == "windows" {
		return "ping -n 60 127.0.0.1"
	}
	return "sleep 60"
}

type rig struct {
	m  *manager
	tc *contract.ToolContext
}

func newRig(t *testing.T, opts Options) *rig {
	t.Helper()
	env, err := execenv.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newManager(New(opts).opts)
	t.Cleanup(func() { _ = m.closeAll(context.Background()) })
	return &rig{m: m, tc: &contract.ToolContext{CWD: env.CWD(), Env: env, Update: func(contract.ToolUpdate) {}}}
}

func (r *rig) call(t *testing.T, name string, args any) contract.ToolResult {
	t.Helper()
	data, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range r.m.tools() {
		if tl.Spec().Name == name {
			res, err := tl.Execute(context.Background(), data, r.tc)
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
	}
	t.Fatalf("no tool %s", name)
	return contract.ToolResult{}
}

func text(r contract.ToolResult) string {
	var sb strings.Builder
	for _, b := range r.Content {
		if tb, ok := b.(*contract.TextBlock); ok {
			sb.WriteString(tb.Text)
		}
	}
	return sb.String()
}

func TestFastJobOutputIsInTheStartResult(t *testing.T) {
	r := newRig(t, Options{})
	start := text(r.call(t, ToolStart, startParams{Command: "echo hello"}))
	if !strings.Contains(start, "already ended") || !strings.Contains(start, "hello") {
		t.Fatalf("start should report the finished job and its output:\n%s", start)
	}
	again := text(r.call(t, ToolOutput, outputParams{ID: 1}))
	if strings.Contains(again, "hello") || !strings.Contains(again, "no new output") ||
		!strings.Contains(again, "exited with code 0") {
		t.Fatalf("output was already delivered:\n%s", again)
	}
	all := text(r.call(t, ToolOutput, outputParams{ID: 1, All: true}))
	if !strings.Contains(all, "hello") {
		t.Fatalf("all=true should return the output again:\n%s", all)
	}
}

func TestLateOutputIsReadWithWait(t *testing.T) {
	r := newRig(t, Options{})
	cmd := "sleep 1; echo late"
	if runtime.GOOS == "windows" {
		cmd = "ping -n 2 127.0.0.1 >nul & echo late"
	}
	start := text(r.call(t, ToolStart, startParams{Command: cmd}))
	if strings.Contains(start, "already ended") {
		t.Skip("the command finished within the start window on this machine")
	}
	got := text(r.call(t, ToolOutput, outputParams{ID: 1, WaitSec: 10}))
	if !strings.Contains(got, "late") {
		t.Fatalf("waiting should return the late output:\n%s", got)
	}
}

func TestExitCodeIsReported(t *testing.T) {
	r := newRig(t, Options{})
	r.call(t, ToolStart, startParams{Command: "exit 3"})
	got := text(r.call(t, ToolOutput, outputParams{ID: 1, WaitSec: 10}))
	if !strings.Contains(got, "exited with code 3") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestKillStopsARunningJob(t *testing.T) {
	r := newRig(t, Options{})
	r.call(t, ToolStart, startParams{Command: longCommand(), Name: "sleeper"})
	if got := text(r.call(t, ToolOutput, outputParams{ID: 1})); !strings.Contains(got, "running") {
		t.Fatalf("job should be running:\n%s", got)
	}
	if got := text(r.call(t, ToolList, struct{}{})); !strings.Contains(got, "sleeper") {
		t.Fatalf("list should show the job:\n%s", got)
	}
	killed := r.call(t, ToolKill, killParams{ID: 1})
	if !strings.Contains(text(killed), "killed") {
		t.Fatalf("kill result:\n%s", text(killed))
	}
	j, _ := r.m.get(1)
	if !j.finished() {
		t.Fatal("the job should have ended")
	}
}

func TestCloseAllKillsEverythingAndBlocksNewJobs(t *testing.T) {
	r := newRig(t, Options{})
	r.call(t, ToolStart, startParams{Command: longCommand()})
	r.call(t, ToolStart, startParams{Command: longCommand()})
	if err := r.m.closeAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, j := range r.m.list() {
		if !j.finished() {
			t.Fatalf("job %d still running", j.id)
		}
	}
	if res := r.call(t, ToolStart, startParams{Command: "echo x"}); !res.IsError {
		t.Fatal("starting after close should fail")
	}
}

func TestMaxJobs(t *testing.T) {
	r := newRig(t, Options{MaxJobs: 1})
	r.call(t, ToolStart, startParams{Command: longCommand()})
	res := r.call(t, ToolStart, startParams{Command: longCommand()})
	if !res.IsError || !strings.Contains(text(res), "limit") {
		t.Fatalf("second job should be refused: %s", text(res))
	}
}

func TestUnknownJob(t *testing.T) {
	r := newRig(t, Options{})
	for _, name := range []string{ToolOutput, ToolKill} {
		var args any = outputParams{ID: 99}
		if name == ToolKill {
			args = killParams{ID: 99}
		}
		if res := r.call(t, name, args); !res.IsError {
			t.Fatalf("%s on an unknown job should fail", name)
		}
	}
	if got := text(r.call(t, ToolList, struct{}{})); !strings.Contains(got, "No background jobs") {
		t.Fatalf("got %q", got)
	}
}

func TestBufferKeepsTailAndTracksReads(t *testing.T) {
	var b buffer
	b.write([]byte("first\n"))
	if out, lost := b.next(); out != "first\n" || lost != 0 {
		t.Fatalf("got %q lost=%d", out, lost)
	}
	b.write([]byte(strings.Repeat("x", bufferTrimLimit+10)))
	if !b.pending() {
		t.Fatal("new output should be pending")
	}
	out, lost := b.next()
	if lost == 0 || len(out) > maxReturnBytes {
		t.Fatalf("expected dropped output; len=%d lost=%d", len(out), lost)
	}
	if b.pending() {
		t.Fatal("everything was delivered")
	}
}

func TestSnapshotAndHelpers(t *testing.T) {
	if got := shorten("a   b   c", 100); got != "a b c" {
		t.Fatalf("shorten = %q", got)
	}
	if got := shorten(strings.Repeat("é", 20), 5); !strings.HasSuffix(got, "…") {
		t.Fatalf("shorten = %q", got)
	}
	code := 2
	for _, s := range []snapshot{
		{State: stateRunning},
		{State: stateExited, ExitCode: &code},
		{State: stateTimedOut},
		{State: stateFailed, Err: "boom"},
		{State: stateKilled, Signal: "SIGKILL"},
		{State: stateKilled},
	} {
		if s.String() == "" {
			t.Fatalf("empty description for %+v", s)
		}
	}
}
