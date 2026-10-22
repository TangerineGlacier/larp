package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

func TestAbortCauses(t *testing.T) {
	cases := map[string]struct {
		stop func(a *Agent, cancel context.CancelCauseFunc)
		want error
	}{
		"Abort":        {func(a *Agent, _ context.CancelCauseFunc) { a.Abort() }, ErrAborted},
		"caller cause": {func(_ *Agent, cancel context.CancelCauseFunc) { cancel(errBudget) }, errBudget},
		"Close":        {func(a *Agent, _ context.CancelCauseFunc) { go a.Close() }, ErrClosed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build())
			p := m.PauseAt(contract.StreamTypeTextDelta, 2)
			a := newAgent(t, m)
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			r, err := a.PromptText(ctx, "go")
			if err != nil {
				t.Fatal(err)
			}
			<-p.Reached()
			tc.stop(a, cancel)
			res := r.Wait()
			if res.Reason != contract.EndAborted || !errors.Is(res.Err, tc.want) {
				t.Errorf("reason %s err %v, want %v", res.Reason, res.Err, tc.want)
			}
		})
	}
}

var errBudget = errors.New("benchmark budget exhausted")

func TestAbortDuringToolsAnswersEveryCall(t *testing.T) {
	larptest.CheckNoLeaks(t)
	running := make(chan struct{})
	slow := schedTool{name: "slow", conc: fixed(tool.Shared()), run: func(ctx context.Context, _ string) (contract.ToolResult, error) {
		close(running)
		<-ctx.Done() // a well-behaved tool stops when the run is cancelled
		return contract.ToolResult{}, ctx.Err()
	}}
	after := schedTool{name: "after", conc: fixed(tool.Exclusive()), run: func(context.Context, string) (contract.ToolResult, error) {
		t.Error("a tool scheduled after the abort ran")
		return tool.Text("ran"), nil
	}}
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("slow", `{"id":"1"}`).ToolCall("after", `{"id":"2"}`).ToolCall("nope", `{}`).Build(),
		larptest.Turn().Text("never").Build(),
	)
	a := newAgent(t, m, slow, after)
	r, _ := a.PromptText(context.Background(), "go")
	<-running
	a.Abort()
	events := collectWithTimeout(t, r, 10*time.Second)
	res := r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if res.Reason != contract.EndAborted || m.Calls() != 1 {
		t.Errorf("reason %s, provider calls %d", res.Reason, m.Calls())
	}
	larptest.AssertConsistent(t, a.Messages())
	te := ofType[*contract.TurnEnd](events)[0]
	texts := []string{te.ToolResults[0].Content.Text(), te.ToolResults[1].Content.Text(), te.ToolResults[2].Content.Text()}
	if !strings.Contains(texts[0], "context canceled") || !strings.Contains(texts[1], "Aborted") || !strings.Contains(texts[2], "Unknown tool") {
		t.Errorf("results in call order: %q", texts)
	}
	if n := len(ofType[*contract.AgentEnd](events)); n != 1 {
		t.Errorf("%d agent_end events", n)
	}
}

func TestAbortBetweenTurnsStartsNoNewTurn(t *testing.T) {
	var a *Agent
	stopper := funcTool{"stop", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
		a.Abort() // the call itself completes normally
		return tool.Text("stopping"), nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("stop", `{}`).Build(), larptest.Turn().Text("never").Build())
	a = newAgent(t, m, stopper)
	events, res := run(t, a, "go")
	if res.Reason != contract.EndAborted || res.Turns != 1 || m.Calls() != 1 {
		t.Errorf("reason %s turns %d calls %d", res.Reason, res.Turns, m.Calls())
	}
	if n := len(ofType[*contract.TurnStart](events)); n != 1 {
		t.Errorf("%d turns started", n)
	}
	if got := ofType[*contract.ToolExecutionEnd](events)[0].Result; got.IsError || got.Content.Text() != "stopping" {
		t.Errorf("completed call result = %+v", got)
	}
	larptest.AssertConsistent(t, a.Messages())
}

func TestPromptAfterAbortSendsConsistentContext(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"a"}`).ToolCall("echo", `{"text":"b"}`).Text("more").Build(),
		larptest.Turn().Text("fresh start").Build(),
	)
	p := m.PauseAt(contract.StreamTypeTextDelta, 1) // both calls finished streaming, text pending
	a := newAgent(t, m, echoTool())
	r, _ := a.PromptText(context.Background(), "first")
	<-p.Reached()
	a.Abort()
	r.Wait()
	larptest.AssertConsistent(t, a.Messages())

	_, res := run(t, a, "second")
	if res.Reason != contract.EndCompleted || res.FinalMessage.Content.Text() != "fresh start" {
		t.Fatalf("second run %+v", res)
	}
	req := m.Requests()[1]
	larptest.AssertConsistent(t, req.Messages)
	if n := len(req.Messages); n != 5 { // user, aborted assistant, 2 synthetic results, user
		t.Errorf("second request has %d messages", n)
	}
	aborted := req.Messages[1].(*contract.AssistantMessage)
	if aborted.StopReason != contract.StopAborted || len(aborted.ToolCalls()) != 2 {
		t.Errorf("aborted assistant message = %+v", aborted)
	}
}

func TestEveryRunHasExactlyOneAgentEnd(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Error(contract.ErrAuth, "bad key").Build(),
		larptest.Turn().Chunk(1).Text("xyz").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 3)
	a := newAgent(t, m)
	var all []contract.Event
	a.Subscribe(func(e contract.Event) { all = append(all, e) })
	run(t, a, "ok")
	run(t, a, "fails")
	r, _ := a.PromptText(context.Background(), "aborted")
	<-p.Reached()
	a.Abort()
	r.Wait()
	if err := larptest.CheckEventOrder(all); err != nil {
		t.Fatal(err)
	}
	ends := ofType[*contract.AgentEnd](all)
	reasons := []contract.EndReason{ends[0].Reason, ends[1].Reason, ends[2].Reason}
	if len(ends) != 3 || !slices.Equal(reasons, []contract.EndReason{contract.EndCompleted, contract.EndError, contract.EndAborted}) {
		t.Errorf("agent_end reasons %v", reasons)
	}
}
