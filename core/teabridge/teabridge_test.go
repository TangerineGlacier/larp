package teabridge

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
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
