package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// schedTool is a tool with a fixed concurrency whose behaviour is a function of its "id"
// argument.
type schedTool struct {
	name string
	conc func(args json.RawMessage) contract.Concurrency
	run  func(ctx context.Context, id string) (contract.ToolResult, error)
}

func (s schedTool) Spec() contract.ToolSpec {
	return contract.ToolSpec{Name: s.name, Description: s.name, InputSchema: json.RawMessage(
		`{"type":"object","properties":{"id":{"type":"string"},"key":{"type":"string"}},"required":["id"]}`)}
}

func (s schedTool) Concurrency(args json.RawMessage, _ *contract.ToolContext) contract.Concurrency {
	return s.conc(args)
}

func (s schedTool) Execute(ctx context.Context, args json.RawMessage, _ *contract.ToolContext) (contract.ToolResult, error) {
	var p struct{ ID string }
	_ = json.Unmarshal(args, &p)
	return s.run(ctx, p.ID)
}

func fixed(c contract.Concurrency) func(json.RawMessage) contract.Concurrency {
	return func(json.RawMessage) contract.Concurrency { return c }
}

func keyedByArg(args json.RawMessage) contract.Concurrency {
	var p struct{ Key string }
	_ = json.Unmarshal(args, &p)
	return tool.Keyed(p.Key)
}

// trace records start/end markers in the order they happen.
type trace struct {
	mu  sync.Mutex
	log []string
}

func (tr *trace) add(s string) {
	tr.mu.Lock()
	tr.log = append(tr.log, s)
	tr.mu.Unlock()
}

func (tr *trace) String() string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return strings.Join(tr.log, " ")
}

// scheduleRun runs one turn with the given tool calls (name + JSON args) and returns the
// events of the run.
func scheduleRun(t *testing.T, tools []contract.Tool, calls ...[2]string) []contract.Event {
	t.Helper()
	b := larptest.Turn()
	for _, c := range calls {
		b.ToolCall(c[0], c[1])
	}
	a := newAgent(t, larptest.NewMockProvider(b.Build(), larptest.Turn().Text("done").Build()), tools...)
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	events := collectWithTimeout(t, r, 10*time.Second)
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	return events
}

func collectWithTimeout(t *testing.T, r *Run, d time.Duration) []contract.Event {
	t.Helper()
	done := make(chan []contract.Event)
	go func() { done <- slices.Collect(r.Events()) }()
	select {
	case ev := <-done:
		return ev
	case <-time.After(d):
		t.Fatal("run did not finish (deadlock: calls that should overlap ran sequentially?)")
		return nil
	}
}

// meet returns a run function where every call blocks until all n calls have started:
// it only completes if the n calls really run at the same time.
func meet(n int) func(context.Context, string) (contract.ToolResult, error) {
	var wg sync.WaitGroup
	wg.Add(n)
	return func(context.Context, string) (contract.ToolResult, error) {
		wg.Done()
		wg.Wait()
		return tool.Text("met"), nil
	}
}

func TestSharedCallsRunConcurrently(t *testing.T) {
	larptest.CheckNoLeaks(t)
	tl := schedTool{name: "look", conc: fixed(tool.Shared()), run: meet(3)}
	events := scheduleRun(t, []contract.Tool{tl},
		[2]string{"look", `{"id":"1"}`}, [2]string{"look", `{"id":"2"}`}, [2]string{"look", `{"id":"3"}`})
	for _, e := range ofType[*contract.ToolExecutionEnd](events) {
		if e.Result.IsError {
			t.Errorf("%s: %s", e.ToolCallID, e.Result.Content.Text())
		}
	}
}

func TestKeyedCallsWithDifferentKeysRunConcurrently(t *testing.T) {
	tl := schedTool{name: "w", conc: keyedByArg, run: meet(2)}
	scheduleRun(t, []contract.Tool{tl}, [2]string{"w", `{"id":"1","key":"a.go"}`}, [2]string{"w", `{"id":"2","key":"b.go"}`})
}

func TestKeyedCallsWithSameKeySerialize(t *testing.T) {
	tr := &trace{}
	tl := schedTool{name: "w", conc: keyedByArg, run: func(_ context.Context, id string) (contract.ToolResult, error) {
		tr.add("start" + id)
		time.Sleep(5 * time.Millisecond) // widen the window in which an overlap would show
		tr.add("end" + id)
		return tool.Text(id), nil
	}}
	scheduleRun(t, []contract.Tool{tl},
		[2]string{"w", `{"id":"1","key":"same.go"}`}, [2]string{"w", `{"id":"2","key":"same.go"}`}, [2]string{"w", `{"id":"3","key":"same.go"}`})
	if got := tr.String(); got != "start1 end1 start2 end2 start3 end3" {
		t.Errorf("same-key calls overlapped or reordered: %s", got)
	}
}

func TestExclusiveIsABarrier(t *testing.T) {
	tr := &trace{}
	record := func(_ context.Context, id string) (contract.ToolResult, error) {
		tr.add("start" + id)
		time.Sleep(3 * time.Millisecond)
		tr.add("end" + id)
		return tool.Text(id), nil
	}
	shared := schedTool{name: "s", conc: fixed(tool.Shared()), run: record}
	excl := schedTool{name: "x", conc: fixed(tool.Exclusive()), run: record}
	scheduleRun(t, []contract.Tool{shared, excl},
		[2]string{"s", `{"id":"1"}`}, [2]string{"x", `{"id":"2"}`}, [2]string{"s", `{"id":"3"}`})
	if got := tr.String(); got != "start1 end1 start2 end2 start3 end3" {
		t.Errorf("exclusive call was not a barrier: %s", got)
	}
}

func TestResultsInCallOrderEndsInCompletionOrder(t *testing.T) {
	// The slow call may finish only after the fast call's tool_execution_end has been
	// emitted. Subscribers run synchronously on emit, so releasing from a subscriber (not
	// from inside the fast tool) makes the order deterministic.
	fastEnded := make(chan struct{})
	tl := schedTool{name: "s", conc: fixed(tool.Shared()), run: func(_ context.Context, id string) (contract.ToolResult, error) {
		if id == "slow" {
			<-fastEnded
		}
		return tool.Text("result " + id), nil
	}}
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("s", `{"id":"slow"}`).ToolCall("s", `{"id":"fast"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a := newAgent(t, m, tl)
	var once sync.Once
	a.Subscribe(func(e contract.Event) {
		if end, ok := e.(*contract.ToolExecutionEnd); ok && end.Result.Content.Text() == "result fast" {
			once.Do(func() { close(fastEnded) })
		}
	})
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	events := collectWithTimeout(t, r, 10*time.Second)
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	ends := ofType[*contract.ToolExecutionEnd](events)
	if ends[0].Result.Content.Text() != "result fast" || ends[1].Result.Content.Text() != "result slow" {
		t.Errorf("tool_execution_end order: %s, %s", ends[0].Result.Content.Text(), ends[1].Result.Content.Text())
	}
	te := ofType[*contract.TurnEnd](events)[0]
	if te.ToolResults[0].Content.Text() != "result slow" || te.ToolResults[1].Content.Text() != "result fast" {
		t.Error("tool results not in call order")
	}
}

func TestPanickingToolDoesNotAffectSiblings(t *testing.T) {
	tl := schedTool{name: "s", conc: fixed(tool.Shared()), run: func(_ context.Context, id string) (contract.ToolResult, error) {
		if id == "bad" {
			panic("kaboom")
		}
		return tool.Text("ok " + id), nil
	}}
	events := scheduleRun(t, []contract.Tool{tl}, [2]string{"s", `{"id":"a"}`}, [2]string{"s", `{"id":"bad"}`}, [2]string{"s", `{"id":"c"}`})
	te := ofType[*contract.TurnEnd](events)[0]
	got := []string{te.ToolResults[0].Content.Text(), te.ToolResults[1].Content.Text(), te.ToolResults[2].Content.Text()}
	if got[0] != "ok a" || !strings.Contains(got[1], "kaboom") || got[2] != "ok c" || !te.ToolResults[1].IsError {
		t.Errorf("results %v", got)
	}
}

func TestBadConcurrencyDeclarationsAreExclusive(t *testing.T) {
	cases := map[string]func(json.RawMessage) contract.Concurrency{
		"empty mode":     fixed(contract.Concurrency{}),
		"unknown mode":   fixed(contract.Concurrency{Mode: "turbo"}),
		"keyed, no keys": fixed(contract.Concurrency{Mode: contract.ConcurrencyKeyed}),
		"panics":         func(json.RawMessage) contract.Concurrency { panic("no") },
	}
	for name, conc := range cases {
		t.Run(name, func(t *testing.T) {
			got := safeConcurrency(schedTool{conc: conc}, nil, nil)
			if got.Mode != contract.ConcurrencyExclusive {
				t.Errorf("got %+v", got)
			}
		})
	}
	if got := safeConcurrency(schedTool{conc: fixed(tool.Keyed("k"))}, nil, nil); got.Mode != contract.ConcurrencyKeyed {
		t.Errorf("valid keyed rewritten: %+v", got)
	}
}

func TestConflicts(t *testing.T) {
	s, x := tool.Shared(), tool.Exclusive()
	ka, kb, kab := tool.Keyed("a"), tool.Keyed("b"), tool.Keyed("a", "b")
	cases := []struct {
		a, b contract.Concurrency
		want bool
	}{
		{s, s, false},
		{s, x, true},
		{x, s, true},
		{x, x, true},
		{s, ka, false},
		{ka, s, false},
		{ka, kb, false},
		{ka, ka, true},
		{kab, kb, true},
		{ka, x, true},
	}
	for i, c := range cases {
		if got := conflicts(c.a, c.b); got != c.want {
			t.Errorf("case %d: conflicts(%v, %v) = %v", i, c.a, c.b, got)
		}
	}
}

func TestMixedBatchStress(t *testing.T) {
	// A larger mixed batch: every call must be answered once and in call order.
	var ran sync.Map
	run := func(_ context.Context, id string) (contract.ToolResult, error) {
		if _, dup := ran.LoadOrStore(id, true); dup {
			return tool.Fail("ran twice"), nil
		}
		return tool.Text(id), nil
	}
	tools := []contract.Tool{
		schedTool{name: "s", conc: fixed(tool.Shared()), run: run},
		schedTool{name: "k", conc: keyedByArg, run: run},
		schedTool{name: "x", conc: fixed(tool.Exclusive()), run: run},
	}
	var calls [][2]string
	for i := range 30 {
		name := []string{"s", "k", "x"}[i%3]
		calls = append(calls, [2]string{name, fmt.Sprintf(`{"id":"%d","key":"f%d"}`, i, i%4)})
	}
	events := scheduleRun(t, tools, calls...)
	te := ofType[*contract.TurnEnd](events)[0]
	for i, r := range te.ToolResults {
		if r.Content.Text() != fmt.Sprint(i) {
			t.Fatalf("result %d = %q", i, r.Content.Text())
		}
	}
}
