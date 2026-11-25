package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// asker is an extension that asks about every call of the given tools.
func asker(name string, tools []string, build func(contract.ToolCallInfo) *contract.ApprovalRequest) contract.Extension {
	return testExt{name, func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(_ context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
			for _, t := range tools {
				if t == call.ToolName {
					return contract.BeforeDecision{Ask: build(call)}, nil
				}
			}
			return contract.BeforeDecision{}, nil
		})
		return nil
	}}
}

func simpleAsk(call contract.ToolCallInfo) *contract.ApprovalRequest {
	return &contract.ApprovalRequest{Title: "Run " + call.ToolName + "?", Message: "because", Tier: "high", Rule: "echo(*)"}
}

// answers returns an Approver that gives one response and records what it was asked.
type recordingApprover struct {
	mu   sync.Mutex
	reqs []contract.ApprovalRequest
	resp contract.ApprovalResponse
	err  error
}

func (r *recordingApprover) Approve(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
	return r.resp, r.err
}

func (r *recordingApprover) requests() []contract.ApprovalRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]contract.ApprovalRequest(nil), r.reqs...)
}

func echoRun(t *testing.T, tune func(*Options), exts ...contract.Extension) (*Agent, []contract.Event, RunResult) {
	t.Helper()
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"hi"}`).Build(), larptest.Turn().Text("done").Build())
	a := hookAgent(t, m, tune, nil, exts...)
	events, res := run(t, a, "go")
	return a, events, res
}

func resultText(events []contract.Event, id string) string {
	for _, e := range ofType[*contract.ToolExecutionEnd](events) {
		if e.ToolCallID == id {
			return e.Result.Content.Text()
		}
	}
	return ""
}

func TestAskAllowOnceRunsTheCall(t *testing.T) {
	larptest.CheckNoLeaks(t)
	ap := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.AllowOnce}}
	var gotResp contract.ApprovalResponse
	var gotBy contract.ApprovalBy
	ext := asker("gate", []string{"echo"}, func(call contract.ToolCallInfo) *contract.ApprovalRequest {
		r := simpleAsk(call)
		r.Resolved = func(resp contract.ApprovalResponse, by contract.ApprovalBy) { gotResp, gotBy = resp, by }
		return r
	})
	_, events, res := echoRun(t, func(o *Options) { o.Approver = ap; o.ApprovalTimeout = time.Minute }, ext)
	if res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s", res.Reason)
	}

	reqs := ap.requests()
	if len(reqs) != 1 {
		t.Fatalf("approver asked %d times", len(reqs))
	}
	r := reqs[0]
	if r.ToolCallID == "" || r.ToolName != "echo" || string(r.Args) != `{"text":"hi"}` || r.Title != "Run echo?" || r.Tier != "high" || r.TimeoutMs != 60000 {
		t.Errorf("request %+v", r)
	}
	if got := resultText(events, r.ToolCallID); got != "echo: hi" {
		t.Errorf("result %q, want the tool's", got)
	}
	// request, resolved, then start, in that order.
	want := "approval_request approval_resolved tool_execution_start tool_execution_update tool_execution_end"
	var got []string
	for _, e := range events {
		switch e.Type() {
		case contract.EventApprovalRequest, contract.EventApprovalResolved, contract.EventToolExecutionStart, contract.EventToolExecutionUpdate, contract.EventToolExecutionEnd:
			got = append(got, string(e.Type()))
		}
	}
	if strings.Join(got, " ") != want {
		t.Errorf("events %v", got)
	}
	req := ofType[*contract.ApprovalRequested](events)[0]
	if req.Title != "Run echo?" || req.Tier != "high" || req.Rule != "echo(*)" || len(req.Options) != 3 || req.TimeoutMs != 60000 {
		t.Errorf("approval_request %+v", req)
	}
	res1 := ofType[*contract.ApprovalResolved](events)[0]
	if res1.Choice != contract.AllowOnce || res1.By != contract.ByUser {
		t.Errorf("approval_resolved %+v", res1)
	}
	if gotResp.Choice != contract.AllowOnce || gotBy != contract.ByUser {
		t.Errorf("Resolved callback got %+v by %s", gotResp, gotBy)
	}
}

func TestAskAllowAlwaysCarriesTheRule(t *testing.T) {
	ap := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "echo(hi)"}}
	var gotResp contract.ApprovalResponse
	ext := asker("gate", []string{"echo"}, func(call contract.ToolCallInfo) *contract.ApprovalRequest {
		r := simpleAsk(call)
		r.Resolved = func(resp contract.ApprovalResponse, _ contract.ApprovalBy) { gotResp = resp }
		return r
	})
	_, events, _ := echoRun(t, func(o *Options) { o.Approver = ap }, ext)
	if gotResp.Choice != contract.AllowAlways || gotResp.Rule != "echo(hi)" {
		t.Errorf("hook got %+v", gotResp)
	}
	if r := ofType[*contract.ApprovalResolved](events)[0]; r.Rule != "echo(hi)" || r.Choice != contract.AllowAlways {
		t.Errorf("event %+v", r)
	}
	if got := ofType[*contract.ToolExecutionEnd](events)[0].Result.Content.Text(); got != "echo: hi" {
		t.Errorf("the call did not run: %q", got)
	}
}

func TestAskDenyBlocksTheCallAndTellsTheModel(t *testing.T) {
	ap := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.Deny, Message: "use the staging copy"}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"hi"}`).Build(), larptest.Turn().Text("done").Build())
	var ran atomic.Bool
	probe := funcTool{"echo", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
		ran.Store(true)
		return tool.Text("ran"), nil
	}}
	a := hookAgent(t, m, func(o *Options) { o.Approver = ap }, []contract.Tool{probe}, asker("gate", []string{"echo"}, simpleAsk))
	events, _ := run(t, a, "go")
	if ran.Load() {
		t.Error("the denied tool ran")
	}
	ends := ofType[*contract.ToolExecutionEnd](events)
	if len(ends) != 1 || !ends[0].Result.IsError {
		t.Fatalf("ends %+v", ends)
	}
	if got := ends[0].Result.Content.Text(); got != "The user denied this echo call. The user says: use the staging copy" {
		t.Errorf("model was told %q", got)
	}
	if len(ofType[*contract.ToolExecutionStart](events)) != 1 {
		t.Error("a denied call needs exactly one start and one end")
	}
	if r := ofType[*contract.ApprovalResolved](events)[0]; r.Choice != contract.Deny || r.Message != "use the staging copy" || r.By != contract.ByUser {
		t.Errorf("event %+v", r)
	}
	larptest.AssertConsistent(t, a.Messages())
}

// TestDeniedMessage: a deny without a note tells the model to stop and ask; a note is passed on
// instead.
func TestDeniedMessage(t *testing.T) {
	if got := deniedMessage("edit", ""); got != "The user denied this edit call. Do not retry it or do the same another way: stop and ask the user how to go on." {
		t.Errorf("no note: %q", got)
	}
	if got := deniedMessage("edit", "use the staging copy"); got != "The user denied this edit call. The user says: use the staging copy" {
		t.Errorf("note: %q", got)
	}
}

func TestAskWithoutApproverBlocks(t *testing.T) {
	larptest.CheckNoLeaks(t)
	var gotBy contract.ApprovalBy
	ext := asker("gate", []string{"echo"}, func(c contract.ToolCallInfo) *contract.ApprovalRequest {
		r := simpleAsk(c)
		r.Resolved = func(_ contract.ApprovalResponse, by contract.ApprovalBy) { gotBy = by }
		return r
	})
	_, events, res := echoRun(t, nil, ext)
	if res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s", res.Reason)
	}
	ends := ofType[*contract.ToolExecutionEnd](events)
	if got := ends[0].Result.Content.Text(); !ends[0].Result.IsError || !strings.Contains(got, "needs the user's approval") || !strings.Contains(got, "no approval UI") {
		t.Errorf("model was told %q", got)
	}
	if len(ofType[*contract.ApprovalRequested](events)) != 0 {
		t.Error("an approval_request was sent although no one can be asked")
	}
	r := ofType[*contract.ApprovalResolved](events)
	if len(r) != 1 || r[0].By != contract.ByNoUI || r[0].Choice != contract.Deny {
		t.Errorf("resolved %+v", r)
	}
	if gotBy != contract.ByNoUI {
		t.Errorf("hook callback by=%q", gotBy)
	}
}

func TestBlockBeatsAsk(t *testing.T) {
	ap := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.AllowOnce}}
	var resolved atomic.Bool
	ask := asker("gate", []string{"echo"}, func(c contract.ToolCallInfo) *contract.ApprovalRequest {
		r := simpleAsk(c)
		r.Resolved = func(contract.ApprovalResponse, contract.ApprovalBy) { resolved.Store(true) }
		return r
	})
	block := testExt{"policy", func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(context.Context, contract.ToolCallInfo) (contract.BeforeDecision, error) {
			return contract.BeforeDecision{Block: true, Reason: "never"}, nil
		})
		return nil
	}}
	_, events, _ := echoRun(t, func(o *Options) { o.Approver = ap }, ask, block)
	if n := len(ap.requests()); n != 0 {
		t.Errorf("the user was asked %d times about a blocked call", n)
	}
	if got := resultText(events, ofType[*contract.ToolExecutionEnd](events)[0].ToolCallID); got != "never" {
		t.Errorf("model was told %q", got)
	}
	if len(ofType[*contract.ApprovalRequested](events))+len(ofType[*contract.ApprovalResolved](events)) != 0 || resolved.Load() {
		t.Error("approval events or callbacks for a blocked call")
	}
}

func TestSeveralAsksBecomeOneRequest(t *testing.T) {
	ap := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.AllowOnce}}
	var calls []string
	mk := func(name, tier, msg string, opts []contract.ApprovalChoice, rule string) contract.Extension {
		return asker(name, []string{"echo"}, func(c contract.ToolCallInfo) *contract.ApprovalRequest {
			return &contract.ApprovalRequest{
				Title: name + " title", Message: msg, Tier: tier, Options: opts, Rule: rule,
				Resolved: func(contract.ApprovalResponse, contract.ApprovalBy) { calls = append(calls, name) },
			}
		})
	}
	_, events, _ := echoRun(t, func(o *Options) { o.Approver = ap },
		mk("first", "medium", "writes a file", nil, "echo(*)"),
		mk("second", "high", "deletes a file", []contract.ApprovalChoice{contract.AllowOnce, contract.Deny}, ""),
		mk("third", "low", "writes a file", nil, "other"))
	reqs := ap.requests()
	if len(reqs) != 1 {
		t.Fatalf("approver asked %d times, want one request for the call", len(reqs))
	}
	r := reqs[0]
	if r.Title != "first title" || r.Message != "writes a file\ndeletes a file" || r.Tier != "high" || r.Rule != "echo(*)" {
		t.Errorf("merged request %+v", r)
	}
	if got := r.Offers(); len(got) != 2 || got[0] != contract.AllowOnce || got[1] != contract.Deny {
		t.Errorf("offers %v: allow_always must go because the second ask did not offer it", got)
	}
	if strings.Join(calls, ",") != "first,second,third" {
		t.Errorf("Resolved calls %v", calls)
	}
	if len(ofType[*contract.ApprovalRequested](events)) != 1 {
		t.Error("one approval_request per call")
	}
}

func TestApproverFailuresAreDenials(t *testing.T) {
	cases := map[string]struct {
		approver contract.Approver
		want     string
	}{
		"error": {contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{}, errors.New("client went away")
		}), "Not approved: the approval request failed (client went away)."},
		"panic": {contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			panic("boom")
		}), "panic: boom"},
		"invalid choice": {contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{Choice: "maybe"}, nil
		}), `"maybe", which was not offered`},
		"choice not offered": {contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
			return contract.ApprovalResponse{Choice: contract.AllowAlways}, nil // the request has no rule
		}), `"allow_always", which was not offered`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			larptest.CheckNoLeaks(t)
			ext := asker("gate", []string{"echo"}, func(contract.ToolCallInfo) *contract.ApprovalRequest { return &contract.ApprovalRequest{Title: "t"} })
			_, events, res := echoRun(t, func(o *Options) { o.Approver = c.approver }, ext)
			if res.Reason != contract.EndCompleted {
				t.Fatalf("run ended %s", res.Reason)
			}
			end := ofType[*contract.ToolExecutionEnd](events)[0]
			if !end.Result.IsError || !strings.Contains(end.Result.Content.Text(), c.want) {
				t.Errorf("result %q, want it to contain %q", end.Result.Content.Text(), c.want)
			}
			if r := ofType[*contract.ApprovalResolved](events)[0]; r.Choice != contract.Deny || r.By != contract.ByError {
				t.Errorf("resolved %+v", r)
			}
		})
	}
}

func TestApprovalTimeoutDenies(t *testing.T) {
	larptest.CheckNoLeaks(t)
	release := make(chan struct{})
	// An Approver that ignores its context: the engine must not wait for it.
	stubborn := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		<-release
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	ext := asker("gate", []string{"echo"}, simpleAsk)
	var gotBy contract.ApprovalBy
	ext2 := asker("watch", []string{"echo"}, func(contract.ToolCallInfo) *contract.ApprovalRequest {
		return &contract.ApprovalRequest{Resolved: func(_ contract.ApprovalResponse, by contract.ApprovalBy) { gotBy = by }}
	})
	start := time.Now()
	_, events, res := echoRun(t, func(o *Options) { o.Approver = stubborn; o.ApprovalTimeout = 40 * time.Millisecond }, ext, ext2)
	if time.Since(start) > 5*time.Second || res.Reason != contract.EndCompleted {
		t.Fatalf("run took %v and ended %s", time.Since(start), res.Reason)
	}
	end := ofType[*contract.ToolExecutionEnd](events)[0]
	if !end.Result.IsError || !strings.Contains(end.Result.Content.Text(), "did not answer within 40ms") {
		t.Errorf("model was told %q", end.Result.Content.Text())
	}
	if r := ofType[*contract.ApprovalResolved](events)[0]; r.Choice != contract.Deny || r.By != contract.ByTimeout {
		t.Errorf("resolved %+v", r)
	}
	if gotBy != contract.ByTimeout {
		t.Errorf("hook callback by=%q", gotBy)
	}
	close(release)
}

func TestApprovalTimeoutLetsContextAwareApproversReturn(t *testing.T) {
	larptest.CheckNoLeaks(t)
	var ctxEnded atomic.Bool
	waits := contract.ApproverFunc(func(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		<-ctx.Done()
		ctxEnded.Store(true)
		return contract.ApprovalResponse{}, ctx.Err()
	})
	ext := asker("gate", []string{"echo"}, simpleAsk)
	_, events, _ := echoRun(t, func(o *Options) { o.Approver = waits; o.ApprovalTimeout = 30 * time.Millisecond }, ext)
	if r := ofType[*contract.ApprovalResolved](events)[0]; r.By != contract.ByTimeout {
		t.Errorf("resolved %+v", r)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !ctxEnded.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !ctxEnded.Load() {
		t.Error("the approver's context was not cancelled at the timeout")
	}
}

// TestAsksAreOneAtATimeInCallOrderWhileOtherCallsRun checks the scheduling rules for three
// parallel calls where the first and third ask.
func TestAsksAreOneAtATimeInCallOrderWhileOtherCallsRun(t *testing.T) {
	larptest.CheckNoLeaks(t)
	var tr trace
	bRan := make(chan struct{})
	look := schedTool{name: "look", conc: fixed(tool.Shared()), run: func(_ context.Context, id string) (contract.ToolResult, error) {
		tr.add("run-" + id)
		if id == "b" {
			close(bRan)
		}
		return tool.Text("looked " + id), nil
	}}
	var inFlight, maxInFlight atomic.Int32
	ap := contract.ApproverFunc(func(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		if n > maxInFlight.Load() {
			maxInFlight.Store(n)
		}
		id := string(req.Args)[strings.Index(string(req.Args), `"id":"`)+6:][:1]
		tr.add("ask-" + id)
		if id == "a" {
			// The first ask stays open until the call that did not ask has run.
			select {
			case <-bRan:
			case <-ctx.Done():
				return contract.ApprovalResponse{}, ctx.Err()
			}
		}
		time.Sleep(5 * time.Millisecond)
		tr.add("answer-" + id)
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	ext := testExt{"gate", func(api contract.ExtensionAPI) error {
		api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
			if strings.Contains(string(c.Args), `"id":"b"`) {
				return contract.BeforeDecision{}, nil
			}
			return contract.BeforeDecision{Ask: &contract.ApprovalRequest{Title: "t"}}, nil
		})
		return nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("look", `{"id":"a"}`).ToolCall("look", `{"id":"b"}`).ToolCall("look", `{"id":"c"}`).Build(), larptest.Turn().Text("done").Build())
	a := hookAgent(t, m, func(o *Options) { o.Approver = ap }, []contract.Tool{look}, ext)
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	events := collectWithTimeout(t, r, 10*time.Second)
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if maxInFlight.Load() != 1 {
		t.Errorf("%d asks were open at once", maxInFlight.Load())
	}
	log := tr.String()
	idx := func(s string) int { return strings.Index(log, s) }
	// b did not ask, so it runs without waiting for a's answer (it may even run before a's
	// request is shown); c is asked only after a was answered.
	ordered := idx("ask-a") >= 0 && idx("run-b") >= 0 && idx("run-b") < idx("answer-a") && idx("ask-a") < idx("answer-a") &&
		idx("answer-a") < idx("ask-c") && idx("ask-c") < idx("answer-c")
	if !ordered {
		t.Errorf("want b to run before a is answered, and c to be asked after; trace: %s", log)
	}
	var order []string
	for _, e := range ofType[*contract.ApprovalRequested](events) {
		order = append(order, e.ToolCallID)
	}
	calls := ofType[*contract.ToolExecutionEnd](events)
	if len(order) != 2 || len(calls) != 3 {
		t.Fatalf("requests %v, %d ends", order, len(calls))
	}
	for _, e := range calls {
		if e.Result.IsError {
			t.Errorf("%s: %s", e.ToolCallID, e.Result.Content.Text())
		}
	}
}

// TestLaterConflictingCallWaitsForAnAsk checks that an exclusive call after a waiting ask
// does not run before the ask is answered.
func TestLaterConflictingCallWaitsForAnAsk(t *testing.T) {
	larptest.CheckNoLeaks(t)
	var tr trace
	mk := func(name string) contract.Tool {
		return schedTool{name: name, conc: fixed(tool.Exclusive()), run: func(context.Context, string) (contract.ToolResult, error) {
			tr.add("run-" + name)
			return tool.Text(name), nil
		}}
	}
	ap := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		time.Sleep(30 * time.Millisecond)
		tr.add("answered")
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("first", `{"id":"1"}`).ToolCall("second", `{"id":"2"}`).Build(), larptest.Turn().Text("done").Build())
	a := hookAgent(t, m, func(o *Options) { o.Approver = ap }, []contract.Tool{mk("first"), mk("second")},
		asker("gate", []string{"first"}, func(contract.ToolCallInfo) *contract.ApprovalRequest { return &contract.ApprovalRequest{Title: "t"} }))
	run(t, a, "go")
	if got := tr.String(); got != "answered run-first run-second" {
		t.Errorf("trace %q", got)
	}
}

func TestAbortWhileWaitingForApproval(t *testing.T) {
	larptest.CheckNoLeaks(t)
	asked := make(chan struct{})
	waits := contract.ApproverFunc(func(ctx context.Context, _ contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		close(asked)
		<-ctx.Done()
		return contract.ApprovalResponse{}, ctx.Err()
	})
	var gotBy contract.ApprovalBy
	ext := asker("gate", []string{"echo"}, func(contract.ToolCallInfo) *contract.ApprovalRequest {
		return &contract.ApprovalRequest{Title: "t", Resolved: func(_ contract.ApprovalResponse, by contract.ApprovalBy) { gotBy = by }}
	})
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"hi"}`).Build())
	a := hookAgent(t, m, func(o *Options) { o.Approver = waits }, nil, ext)
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	go func() { <-asked; a.Abort() }()
	events := collectWithTimeout(t, r, 10*time.Second)
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndAborted {
		t.Fatalf("run ended %s", res.Reason)
	}
	end := ofType[*contract.ToolExecutionEnd](events)[0]
	if !end.Result.IsError || end.Result.Content.Text() != "Aborted by user before this tool call ran." {
		t.Errorf("result %q", end.Result.Content.Text())
	}
	if r := ofType[*contract.ApprovalResolved](events); len(r) != 1 || r[0].By != contract.ByAbort || r[0].Choice != contract.Deny {
		t.Errorf("resolved %+v", r)
	}
	if gotBy != contract.ByAbort {
		t.Errorf("callback by=%q", gotBy)
	}
	larptest.AssertConsistent(t, a.Messages())
}

func TestSetApprover(t *testing.T) {
	ext := asker("gate", []string{"echo"}, simpleAsk)
	m := larptest.NewMockProviderFunc(func(req *contract.Request, call int) larptest.TurnScript {
		if call%2 == 0 {
			return larptest.Turn().ToolCall("echo", `{"text":"hi"}`).Build()
		}
		return larptest.Turn().Text("done").Build()
	})
	a := hookAgent(t, m, nil, nil, ext)

	by := func() contract.ApprovalBy {
		events, _ := run(t, a, "go")
		return ofType[*contract.ApprovalResolved](events)[0].By
	}
	if got := by(); got != contract.ByNoUI {
		t.Errorf("no approver: by %s", got)
	}
	first := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.AllowOnce}}
	a.SetApprover(first)
	if got := by(); got != contract.ByUser || len(first.requests()) != 1 {
		t.Errorf("set approver: by %s, %d requests", got, len(first.requests()))
	}
	second := &recordingApprover{resp: contract.ApprovalResponse{Choice: contract.Deny}}
	a.SetApprover(second)
	by()
	if len(first.requests()) != 1 || len(second.requests()) != 1 {
		t.Errorf("replacing the approver: %d and %d requests", len(first.requests()), len(second.requests()))
	}
	a.SetApprover(nil)
	if got := by(); got != contract.ByNoUI {
		t.Errorf("removed approver: by %s", got)
	}
}

func TestOffers(t *testing.T) {
	cases := []struct {
		req  contract.ApprovalRequest
		want []contract.ApprovalChoice
	}{
		{contract.ApprovalRequest{}, []contract.ApprovalChoice{contract.AllowOnce, contract.Deny}},
		{contract.ApprovalRequest{Rule: "r"}, []contract.ApprovalChoice{contract.AllowOnce, contract.AllowAlways, contract.Deny}},
		{contract.ApprovalRequest{Rule: "r", Options: []contract.ApprovalChoice{contract.AllowAlways}}, []contract.ApprovalChoice{contract.AllowAlways, contract.Deny}},
		{contract.ApprovalRequest{Options: []contract.ApprovalChoice{contract.AllowAlways, contract.AllowOnce}}, []contract.ApprovalChoice{contract.AllowOnce, contract.Deny}},
	}
	for _, c := range cases {
		got := c.req.Offers()
		if len(got) != len(c.want) {
			t.Errorf("%+v offers %v, want %v", c.req, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%+v offers %v, want %v", c.req, got, c.want)
			}
		}
	}
}

// A tool can hand the agent's Approver to the agents it starts (subagents): ToolContext.Approver is
// the Approver at the time of the call, and nil when there is none.
func TestToolContextCarriesTheApprover(t *testing.T) {
	var seen []contract.Approver
	spy := tool.New(contract.ToolSpec{Name: "spy", Description: "records its context", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, _ struct{}, tc *contract.ToolContext) (contract.ToolResult, error) {
			seen = append(seen, tc.Approver)
			return tool.Text("ok"), nil
		})
	reg, err := tool.NewRegistry(spy)
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("spy", `{}`).Build(), larptest.Turn().Text("one").Build(),
		larptest.Turn().ToolCall("spy", `{}`).Build(), larptest.Turn().Text("two").Build(),
	)
	ap := &recordingApprover{}
	a, err := New(Options{Provider: p, Tools: reg, CWD: t.TempDir(), Approver: ap})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for i, want := range []contract.Approver{ap, nil} {
		if i == 1 {
			a.SetApprover(nil)
		}
		r, err := a.PromptText(context.Background(), "go")
		if err != nil {
			t.Fatal(err)
		}
		r.Wait()
		if len(seen) != i+1 || seen[i] != want {
			t.Fatalf("run %d: tool saw %v, want %v", i+1, seen, want)
		}
	}
}
