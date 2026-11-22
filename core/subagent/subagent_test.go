package subagent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

type updates struct {
	mu   sync.Mutex
	msgs []string
}

func (u *updates) add(up contract.ToolUpdate) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.msgs = append(u.msgs, up.Message)
}

func toolCtx(t *testing.T, u *updates) *contract.ToolContext {
	t.Helper()
	dir := t.TempDir()
	env, err := execenv.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &contract.ToolContext{CWD: env.CWD(), Env: env, Update: u.add}
}

func args(t *testing.T, p params) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func resultText(r contract.ToolResult) string {
	var sb strings.Builder
	for _, b := range r.Content {
		if tb, ok := b.(*contract.TextBlock); ok {
			sb.WriteString(tb.Text)
		}
	}
	return sb.String()
}

func TestReturnsFinalReportAndForwardsProgress(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{}`).Build(),
		larptest.Turn().Text("the directory is empty").Build(),
	)
	u := &updates{}
	ext := New(Options{Provider: m})
	res, err := ext.Tool().Execute(context.Background(), args(t, params{Description: "look around", Prompt: "list the directory"}), toolCtx(t, u))
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || resultText(res) != "the directory is empty" {
		t.Fatalf("unexpected result: error=%v text=%q", res.IsError, resultText(res))
	}
	var d Details
	if err := json.Unmarshal(res.Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.EndReason != "completed" || d.ToolCalls != 1 {
		t.Fatalf("details = %+v", d)
	}
	joined := strings.Join(u.msgs, "\n")
	if !strings.Contains(joined, "subagent started: look around") || !strings.Contains(joined, "subagent: ls") {
		t.Fatalf("missing progress updates:\n%s", joined)
	}
}

func TestEmptyPromptIsRejected(t *testing.T) {
	ext := New(Options{Provider: larptest.NewMockProvider()})
	res, err := ext.Tool().Execute(context.Background(), args(t, params{Description: "x", Prompt: "  "}), toolCtx(t, &updates{}))
	if err != nil || !res.IsError {
		t.Fatalf("want an error result, got %+v, %v", res, err)
	}
}

func TestMaxTurnsIsNotAnError(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("ls", `{}`).Build(),
		larptest.Turn().ToolCall("ls", `{}`).Build(),
	)
	ext := New(Options{Provider: m, MaxTurns: 1})
	res, err := ext.Tool().Execute(context.Background(), args(t, params{Description: "loop", Prompt: "keep listing"}), toolCtx(t, &updates{}))
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || !strings.Contains(resultText(res), "turn limit") {
		t.Fatalf("want a turn-limit note, got error=%v %q", res.IsError, resultText(res))
	}
}

func TestConcurrencyDefaultsToExclusive(t *testing.T) {
	a := args(t, params{Description: "x", Prompt: "y"})
	if m := New(Options{}).Tool().Concurrency(a, nil).Mode; m != contract.ConcurrencyExclusive {
		t.Fatalf("default mode = %s", m)
	}
	if m := New(Options{Parallel: true}).Tool().Concurrency(a, nil).Mode; m != contract.ConcurrencyShared {
		t.Fatalf("parallel mode = %s", m)
	}
}

func TestTruncateKeepsUTF8(t *testing.T) {
	got := truncate(strings.Repeat("é", 10), 5)
	if !strings.HasPrefix(got, "éé") || !strings.Contains(got, "[report truncated]") {
		t.Fatalf("got %q", got)
	}
}

func TestUnopenableProviderIsAnErrorResult(t *testing.T) {
	tc := toolCtx(t, &updates{})
	tc.Model = contract.ModelInfo{Provider: "no-such-provider", ID: "x"}
	res, err := New(Options{}).Tool().Execute(context.Background(), args(t, params{Description: "x", Prompt: "y"}), tc)
	if err != nil || !res.IsError || !strings.Contains(resultText(res), "cannot start a subagent") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestParallelRunStillReports(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("done").Build())
	ext := New(Options{Provider: m, Parallel: true, MaxConcurrent: 2})
	res, err := ext.Tool().Execute(context.Background(), args(t, params{Description: "x", Prompt: "y"}), toolCtx(t, &updates{}))
	if err != nil || res.IsError || resultText(res) != "done" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestAbortWhileWaitingForASlot(t *testing.T) {
	ext := New(Options{Provider: larptest.NewMockProvider(), Parallel: true, MaxConcurrent: 1})
	ext.sem <- struct{}{} // the only slot is taken
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := ext.Tool().Execute(ctx, args(t, params{Description: "x", Prompt: "y"}), toolCtx(t, &updates{}))
	if err != nil || !res.IsError || !strings.Contains(resultText(res), "aborted") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestHelpers(t *testing.T) {
	if finalText(nil) != "" {
		t.Fatal("nil message should give no text")
	}
	if got := truncate("short", 100); got != "short" {
		t.Fatalf("truncate = %q", got)
	}
	if got := shorten("a   b\n c", 100); got != "a b c" {
		t.Fatalf("shorten = %q", got)
	}
	if got := shorten(strings.Repeat("x", 50), 10); !strings.HasSuffix(got, "…") {
		t.Fatalf("shorten = %q", got)
	}
}