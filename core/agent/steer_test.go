package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

func text(s string) contract.Blocks { return contract.Blocks{&contract.TextBlock{Text: s}} }

func TestSteerInjectedAfterToolBatch(t *testing.T) {
	var a *Agent
	steerer := funcTool{"work", func(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
		if _, started, err := a.Steer(context.Background(), text("use tabs")); err != nil || started {
			t.Errorf("steer: started=%v err=%v", started, err)
		}
		return tool.Text("worked"), nil
	}}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("work", `{}`).Build(), larptest.Turn().Text("ok, tabs").Build())
	a = newAgent(t, m, steerer)
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted || res.Turns != 2 {
		t.Fatalf("result %+v", res)
	}
	req := m.Requests()[1]
	last := req.Messages[len(req.Messages)-1].(*contract.UserMessage)
	if last.Origin != contract.OriginSteer || last.Content.Text() != "use tabs" {
		t.Errorf("steer not injected before the next request: %+v", last)
	}
	if _, ok := req.Messages[len(req.Messages)-2].(*contract.ToolResultMessage); !ok {
		t.Error("steer must come after the tool results")
	}
	if len(ofType[*contract.QueueUpdate](events)) < 2 {
		t.Error("want QueueUpdate on enqueue and on drain")
	}
	larptest.AssertConsistent(t, a.Messages())
}

func TestSteerWhileIdleStartsRun(t *testing.T) {
	a := newAgent(t, larptest.NewMockProvider(larptest.Turn().Text("hi").Build()))
	r, started, err := a.Steer(context.Background(), text("hello"))
	if err != nil || !started {
		t.Fatalf("started=%v err=%v", started, err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Errorf("%+v", res)
	}
	if u := a.Messages()[0].(*contract.UserMessage); u.Origin != contract.OriginSteer {
		t.Errorf("origin %s", u.Origin)
	}
	if _, _, err := a.Steer(context.Background(), nil); err == nil {
		t.Error("empty steer accepted")
	}
}

func TestFollowUpRunsAfterAgentWouldStop(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("first answer").Build(), larptest.Turn().Text("follow-up answer").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	if _, started, err := a.FollowUp(context.Background(), text("and then?")); err != nil || started {
		t.Fatalf("started=%v err=%v", started, err)
	}
	if st := a.State(); st.QueuedFollowUp != 1 {
		t.Errorf("state %+v", st)
	}
	p.Resume()
	res := r.Wait()
	if res.Turns != 2 || res.FinalMessage.Content.Text() != "follow-up answer" {
		t.Errorf("result %+v", res)
	}
}

func TestAbortKeepsQueuesAndClearQueues(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build(), larptest.Turn().Text("next").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	a.Steer(context.Background(), text("one"))    //nolint:errcheck
	a.FollowUp(context.Background(), text("two")) //nolint:errcheck
	a.Abort()
	r.Wait()
	if st := a.State(); st.QueuedSteering != 1 || st.QueuedFollowUp != 1 {
		t.Fatalf("queues lost on abort: %+v", st)
	}
	if s, f := a.ClearQueues(); s != 1 || f != 1 {
		t.Errorf("ClearQueues = %d, %d", s, f)
	}
	if st := a.State(); st.QueuedSteering+st.QueuedFollowUp != 0 {
		t.Error("queues not cleared")
	}
}

func TestLeftoverQueueDeliveredOnNextRun(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("abcdef").Build(), larptest.Turn().Text("both seen").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	a.Steer(context.Background(), text("queued")) //nolint:errcheck
	a.Abort()
	r.Wait()
	_, res := run(t, a, "new prompt")
	if res.Reason != contract.EndCompleted {
		t.Fatal(res)
	}
	msgs := m.Requests()[1].Messages
	n := len(msgs)
	if msgs[n-2].(*contract.UserMessage).Content.Text() != "queued" || msgs[n-1].(*contract.UserMessage).Content.Text() != "new prompt" {
		t.Error("leftover steer not delivered before the new prompt")
	}
}
