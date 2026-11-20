package teabridge

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

// chanSource replays a fixed list of events, then closes.
type chanSource struct{ events []contract.Event }

func (c chanSource) Chan(ctx context.Context) <-chan contract.Event {
	ch := make(chan contract.Event)
	go func() {
		defer close(ch)
		for _, e := range c.events {
			select {
			case ch <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func text(seq int64, msg string, idx int, d string) contract.Event {
	return &contract.TextDelta{EventMeta: contract.EventMeta{Seq: seq}, MessageID: msg, Index: idx, Delta: d}
}

func drain(t *testing.T, s *Sub) []contract.Event {
	t.Helper()
	var out []contract.Event
	for range 1000 {
		switch msg := s.Next()().(type) {
		case EventMsg:
			out = append(out, msg.Event)
		case ClosedMsg:
			return out
		default:
			t.Fatalf("unexpected msg %T", msg)
		}
	}
	t.Fatal("stream never closed")
	return nil
}

func TestNextDeliversInOrderThenClosed(t *testing.T) {
	src := chanSource{events: []contract.Event{&contract.TurnStart{Turn: 1}, text(2, "m", 0, "a"), text(3, "m", 0, "b")}}
	got := drain(t, Subscribe(src))
	if len(got) != 3 || got[0].Type() != contract.EventTurnStart || got[2].(*contract.TextDelta).Delta != "b" {
		t.Errorf("got %v", got)
	}
}

func TestCoalesceMergesDeltas(t *testing.T) {
	src := chanSource{events: []contract.Event{
		text(1, "m", 0, "Hel"), text(2, "m", 0, "lo"), text(3, "m", 0, "!"),
		text(4, "m", 1, "other block"),
		&contract.ThinkingDelta{EventMeta: contract.EventMeta{Seq: 5}, MessageID: "m", Index: 2, Delta: "th"},
		&contract.ThinkingDelta{EventMeta: contract.EventMeta{Seq: 6}, MessageID: "m", Index: 2, Delta: "ink"},
		&contract.TurnEnd{Turn: 1},
		text(8, "m", 0, "tail"),
	}}
	got := drain(t, Subscribe(src, Coalesce(time.Second)))
	var desc []string
	for _, e := range got {
		switch e := e.(type) {
		case *contract.TextDelta:
			desc = append(desc, "text:"+e.Delta)
		case *contract.ThinkingDelta:
			desc = append(desc, "think:"+e.Delta)
		default:
			desc = append(desc, string(e.Type()))
		}
	}
	want := "text:Hello! text:other block think:think turn_end text:tail"
	if strings.Join(desc, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(desc, " "), want)
	}
	if got[0].Meta().Seq != 3 {
		t.Errorf("merged delta carries seq %d, want the last merged (3)", got[0].Meta().Seq)
	}
}

func TestCoalesceWindowExpires(t *testing.T) {
	ch := make(chan contract.Event)
	s := &Sub{ch: ch, cancel: func() {}, window: 10 * time.Millisecond}
	go func() { ch <- text(1, "m", 0, "a") }()
	msg := s.Next()().(EventMsg)
	if msg.Event.(*contract.TextDelta).Delta != "a" {
		t.Errorf("got %+v", msg.Event)
	}
	close(ch)
	if _, ok := s.Next()().(ClosedMsg); !ok {
		t.Error("want ClosedMsg")
	}
}

func TestCloseEndsSubscription(t *testing.T) {
	a, _ := agent.New(agent.Options{Provider: larptest.NewMockProvider()})
	defer a.Close()
	s := Subscribe(a)
	done := make(chan tea.Msg)
	go func() { done <- s.Next()() }()
	s.Close()
	select {
	case msg := <-done:
		if _, ok := msg.(ClosedMsg); !ok {
			t.Errorf("got %T", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Next did not return after Close")
	}
}

// model is the smallest Bubble Tea model that renders an agent's text.
type model struct {
	sub    *Sub
	text   strings.Builder
	ended  contract.EndReason
	closed bool
}

func (m *model) Init() tea.Cmd { return m.sub.Next() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case EventMsg:
		switch e := msg.Event.(type) {
		case *contract.TextDelta:
			m.text.WriteString(e.Delta)
		case *contract.AgentEnd:
			m.ended = e.Reason
			m.sub.Close()
		}
		return m, m.sub.Next()
	case ClosedMsg:
		m.closed = true
	}
	return m, nil
}

func (m *model) View() tea.View { return tea.NewView(m.text.String()) }

func TestModelDrivenByAgent(t *testing.T) {
	larptest.CheckNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Chunk(2).Text("streamed through tea").Build())
	a, _ := agent.New(agent.Options{Provider: p})
	defer a.Close()
	m := &model{sub: Subscribe(a, Coalesce(5*time.Millisecond))}
	if _, err := a.PromptText(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	// Run the Elm loop by hand: execute each command, feed its message to Update.
	var cur tea.Model = m
	cmd := m.Init()
	for cmd != nil {
		cur, cmd = cur.Update(cmd())
	}
	if !m.closed || m.ended != contract.EndCompleted || m.View().Content != "streamed through tea" {
		t.Errorf("closed=%v ended=%s view=%q", m.closed, m.ended, m.View().Content)
	}
}

// collector is a Sender that records messages.
type collector struct{ msgs chan tea.Msg }

func newCollector() *collector { return &collector{msgs: make(chan tea.Msg, 10)} }

func (c *collector) Send(m tea.Msg) { c.msgs <- m }

func (c *collector) next(t *testing.T) tea.Msg {
	t.Helper()
	select {
	case m := <-c.msgs:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
		return nil
	}
}

type approveResult struct {
	resp contract.ApprovalResponse
	err  error
}

func startApprove(ap *Approver, ctx context.Context, req contract.ApprovalRequest) <-chan approveResult {
	ch := make(chan approveResult, 1)
	go func() {
		r, err := ap.Approve(ctx, req)
		ch <- approveResult{r, err}
	}()
	return ch
}

func TestApproverDeliversRequestAndReturnsReply(t *testing.T) {
	c := newCollector()
	ap := NewApprover(c)
	req := contract.ApprovalRequest{ToolCallID: "call_1", ToolName: "bash", Title: "Run?", Rule: "Bash(ls)"}
	res := startApprove(ap, context.Background(), req)

	msg, ok := c.next(t).(ApprovalRequestMsg)
	if !ok || msg.Request.ToolCallID != "call_1" || msg.Request.Rule != "Bash(ls)" {
		t.Fatalf("message %+v", msg)
	}
	msg.Reply(contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(ls)"})
	msg.Reply(contract.ApprovalResponse{Choice: contract.Deny}) // a second reply changes nothing
	got := <-res
	if got.err != nil || got.resp.Choice != contract.AllowAlways || got.resp.Rule != "Bash(ls)" {
		t.Errorf("result %+v", got)
	}
}

func TestApproverTellsTheProgramWhenTheEngineStopsWaiting(t *testing.T) {
	for name, c := range map[string]struct {
		ctx      func() (context.Context, context.CancelFunc)
		timedOut bool
	}{
		"abort": {func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }, false},
		"timeout": {func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 20*time.Millisecond)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			col := newCollector()
			ctx, cancel := c.ctx()
			defer cancel()
			res := startApprove(NewApprover(col), ctx, contract.ApprovalRequest{ToolCallID: "call_7"})
			msg := col.next(t).(ApprovalRequestMsg)
			if name == "abort" {
				cancel()
			}
			ended, ok := col.next(t).(ApprovalEndedMsg)
			if !ok || ended.ToolCallID != "call_7" || ended.TimedOut != c.timedOut {
				t.Errorf("ended %+v", ended)
			}
			got := <-res
			if got.err == nil {
				t.Error("no error although the engine stopped waiting")
			}
			msg.Reply(contract.ApprovalResponse{Choice: contract.AllowOnce}) // too late: must not block or panic
		})
	}
}

// TestDecisionEventsArriveAsEventMsg: the decision layer's events need no special message; a
// program switches on them like any other event (CORE-096).
func TestDecisionEventsArriveAsEventMsg(t *testing.T) {
	d := &contract.DecisionMade{Hook: "route", Action: "route:frontier", Acted: true, Reason: "test failure ignored", Probability: 0.82}
	got := drain(t, Subscribe(chanSource{events: []contract.Event{&contract.TurnStart{Turn: 1}, d}}))
	if len(got) != 2 {
		t.Fatalf("%d events", len(got))
	}
	if e, ok := got[1].(*contract.DecisionMade); !ok || e != d {
		t.Errorf("event %#v", got[1])
	}
}
