package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// queued runs a prompt, queues the given messages while it streams and returns the user messages
// the model saw in its last request and the run's turn count.
func queued(t *testing.T, opts func(*Options), enqueue func(*Agent)) (seen []string, turns int) {
	t.Helper()
	m := larptest.NewMockProvider(
		larptest.Turn().Chunk(1).Text("slow answer").Build(),
		larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build(), larptest.Turn().Text("c").Build(),
	)
	pause := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	if opts != nil {
		a.opts = func() Options { o := a.opts; opts(&o); return o }()
		a.steeringMode, a.followUpMode = a.opts.SteeringMode, a.opts.FollowUpMode
	}
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	<-pause.Reached()
	enqueue(a)
	pause.Resume()
	res := r.Wait()
	reqs := m.Requests()
	for _, msg := range reqs[len(reqs)-1].Messages {
		if u, ok := msg.(*contract.UserMessage); ok {
			seen = append(seen, u.Content.Text())
		}
	}
	return seen, res.Turns
}

func steerTwice(a *Agent) {
	for _, s := range []string{"s1", "s2"} {
		_, _, _ = a.Steer(context.Background(), text(s))
	}
}

func TestSteeringModes(t *testing.T) {
	// The default is pi's one-at-a-time: one steering message per turn boundary.
	seen, turns := queued(t, nil, steerTwice)
	if turns != 3 || strings.Join(seen, ",") != "go,s1,s2" {
		t.Errorf("default: %d turns, saw %v", turns, seen)
	}
	seen, turns = queued(t, func(o *Options) { o.SteeringMode = contract.QueueAll }, steerTwice)
	if turns != 2 || strings.Join(seen, ",") != "go,s1,s2" {
		t.Errorf("all: %d turns, saw %v", turns, seen)
	}
	// The mode can change while messages are queued; it applies at the next delivery.
	seen, turns = queued(t, nil, func(a *Agent) { steerTwice(a); a.SetSteeringMode(contract.QueueAll) })
	if turns != 2 {
		t.Errorf("switched to all: %d turns, saw %v", turns, seen)
	}
	a := newAgent(t, larptest.NewMockProvider())
	a.SetSteeringMode("bogus")
	a.SetFollowUpMode("")
	if st := a.State(); st.SteeringMode != contract.QueueOneAtATime || st.FollowUpMode != contract.QueueOneAtATime {
		t.Errorf("invalid modes were accepted: %+v", st)
	}
}

func TestFollowUpModes(t *testing.T) {
	two := func(a *Agent) {
		for _, s := range []string{"f1", "f2"} {
			_, _, _ = a.FollowUp(context.Background(), text(s))
		}
	}
	seen, turns := queued(t, nil, two)
	if turns != 3 || strings.Join(seen, ",") != "go,f1,f2" {
		t.Errorf("one-at-a-time: %d turns, saw %v", turns, seen)
	}
	seen, turns = queued(t, func(o *Options) { o.FollowUpMode = contract.QueueAll }, two)
	if turns != 2 || strings.Join(seen, ",") != "go,f1,f2" {
		t.Errorf("all: %d turns, saw %v", turns, seen)
	}
}

// An abort leaves what is still queued in place, whatever the mode.
func TestAbortKeepsQueueAndClearQueueReturnsTexts(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := newAgent(t, m)
	r, _ := a.PromptText(context.Background(), "go")
	<-pause.Reached()
	steerTwice(a)
	_, _, _ = a.FollowUp(context.Background(), text("f1"))
	a.Abort()
	pause.Resume()
	if res := r.Wait(); res.Reason != contract.EndAborted {
		t.Fatalf("%+v", res)
	}
	if st := a.State(); st.QueuedSteering != 2 || st.QueuedFollowUp != 1 {
		t.Errorf("queues after abort: %+v", st)
	}
	steering, followUp := a.ClearQueue()
	if strings.Join(steering, ",") != "s1,s2" || strings.Join(followUp, ",") != "f1" {
		t.Errorf("ClearQueue = %v, %v", steering, followUp)
	}
	if s, f := a.ClearQueue(); len(s)+len(f) != 0 || s == nil || f == nil {
		t.Errorf("empty clear = %v, %v", s, f)
	}
}

func TestAutoCompactionToggle(t *testing.T) {
	off := newAgent(t, larptest.NewMockProvider())
	if !off.AutoCompaction() || !off.State().AutoCompaction {
		t.Error("default should be enabled")
	}
	off.SetAutoCompaction(false)
	if off.AutoCompaction() || off.State().AutoCompaction {
		t.Error("not turned off")
	}
	off.SetAutoCompaction(true)
	if !off.AutoCompaction() {
		t.Error("not turned on")
	}
	// The toggle wins over Options.Compaction, both ways.
	a := newAgent(t, larptest.NewMockProvider())
	a.opts.Compaction = &compaction.Settings{Enabled: false}
	if a.AutoCompaction() {
		t.Fatal("options say off")
	}
	a.SetAutoCompaction(true)
	if !a.AutoCompaction() {
		t.Error("the toggle should override the option")
	}
}

func TestRetryControlReachesProvider(t *testing.T) {
	first := larptest.NewMockProvider()
	a := newAgent(t, first)
	if on, set := first.AutoRetry(); set || on {
		t.Fatal("setting changed unasked")
	}
	if !a.SetAutoRetry(false) {
		t.Error("the mock provider supports retry control")
	}
	if on, set := first.AutoRetry(); !set || on {
		t.Errorf("first provider: %v %v", on, set)
	}
	if !a.AbortRetry() || first.RetryAborts() != 1 {
		t.Errorf("abort: %d", first.RetryAborts())
	}
	// A provider set later gets the same setting.
	second := larptest.NewMockProvider()
	if err := a.SetProvider(second); err != nil {
		t.Fatal(err)
	}
	if on, set := second.AutoRetry(); !set || on {
		t.Errorf("second provider: %v %v", on, set)
	}
	// A provider that cannot retry on its own is not an error.
	plain := &noRetryProvider{larptest.NewMockProvider()}
	if err := a.SetProvider(plain); err != nil {
		t.Fatal(err)
	}
	if a.SetAutoRetry(true) || a.AbortRetry() {
		t.Error("a provider without retry control reported support")
	}
}

// noRetryProvider hides the mock's retry control.
type noRetryProvider struct{ m *larptest.MockProvider }

func (p *noRetryProvider) Info() contract.ModelInfo { return p.m.Info() }
func (p *noRetryProvider) Stream(ctx context.Context, r *contract.Request) <-chan contract.ProviderEvent {
	return p.m.Stream(ctx, r)
}

func TestAddBash(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := sessionAgent(t, m, s)

	// Idle: recorded at once, with an ID and a timestamp.
	idle := &contract.BashExecutionMessage{Command: "ls", Output: "a\n"}
	if err := a.AddBash(idle); err != nil || idle.ID == "" || idle.Timestamp == 0 {
		t.Fatalf("idle: %v %+v", err, idle)
	}
	if got := a.Messages(); len(got) != 1 || got[0].Role() != contract.RoleBashExecution {
		t.Fatalf("messages %v", got)
	}
	// During a run: held back until it ends, then written to the session after the run's messages.
	r, _ := a.PromptText(context.Background(), "go")
	<-pause.Reached()
	if err := a.AddBash(&contract.BashExecutionMessage{Command: "pwd", Output: "/r\n"}); err != nil {
		t.Fatal(err)
	}
	if n := len(a.Messages()); n != 2 { // the earlier command and the prompt
		t.Errorf("%d messages during the run", n)
	}
	pause.Resume()
	r.Wait()
	roles := []contract.Role{}
	for _, msg := range a.Messages() {
		roles = append(roles, msg.Role())
	}
	want := []contract.Role{contract.RoleBashExecution, contract.RoleUser, contract.RoleAssistant, contract.RoleBashExecution}
	if len(roles) != len(want) {
		t.Fatalf("roles %v", roles)
	}
	for i := range want {
		if roles[i] != want[i] {
			t.Fatalf("roles %v, want %v", roles, want)
		}
	}
	bash := 0
	for _, e := range s.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() == contract.RoleBashExecution {
			bash++
		}
	}
	if bash != 2 {
		t.Errorf("%d bash entries in the session, want 2", bash)
	}
	larptest.AssertConsistent(t, a.Messages())
	a.Close()
	if err := a.AddBash(&contract.BashExecutionMessage{Command: "x"}); !errors.Is(err, ErrClosed) {
		t.Errorf("after close: %v", err)
	}
}
