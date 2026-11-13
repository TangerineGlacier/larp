package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

func newSession(t *testing.T) contract.Session {
	t.Helper()
	s, err := session.NewMemory(session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sessionAgent(t *testing.T, p contract.Provider, s contract.Session, tools ...contract.Tool) *Agent {
	t.Helper()
	reg, _ := tool.NewRegistry(tools...)
	a, err := New(Options{Provider: p, Tools: reg, Session: s, NewID: counterIDs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func TestSessionRecordsEverything(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	a := sessionAgent(t, m, s, echoTool())

	// Persist-then-emit: when message_end is seen, the session already has the message.
	var missing atomic.Int32
	a.Subscribe(func(e contract.Event) {
		if me, ok := e.(*contract.MessageEnd); ok {
			found := false
			for _, entry := range s.Entries() {
				if m, ok := entry.(*contract.MessageEntry); ok && m.Message.MessageID() == me.Message.MessageID() {
					found = true
				}
			}
			if !found {
				missing.Add(1)
			}
		}
	})
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted || missing.Load() != 0 {
		t.Fatalf("reason %s, %d messages announced before being persisted", res.Reason, missing.Load())
	}
	if start := events[0].(*contract.AgentStart); start.SessionID != s.Header().ID {
		t.Errorf("agent_start.sessionId = %q", start.SessionID)
	}
	entries := s.Entries()
	if mc, ok := entries[0].(*contract.ModelChangeEntry); !ok || mc.Model != "mock-1" || mc.Provider != "mock" {
		t.Errorf("first entry %T %+v", entries[0], entries[0])
	}
	built, ref, _ := s.BuildContext()
	// The system message that declares the tools is persisted too, ahead of the conversation.
	if len(built) == 0 || built[0].Role() != contract.RoleSystem {
		t.Errorf("session context starts with %#v", built)
	}
	msgs := contract.ConversationMessages(built)
	if len(msgs) != len(a.Messages()) || len(msgs) != 4 || len(built) != 5 || ref == nil || ref.Model != "mock-1" {
		t.Errorf("session has %d messages, agent %d, model %+v", len(msgs), len(a.Messages()), ref)
	}
	for i, m := range a.Messages() {
		if msgs[i].MessageID() != m.MessageID() {
			t.Errorf("message %d differs", i)
		}
	}
}

func TestAbortedRunIsPersistedConsistently(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).ToolCall("echo", `{"text":"b"}`).Text("more").Build())
	p := m.PauseAt(contract.StreamTypeTextDelta, 1)
	a := sessionAgent(t, m, s, echoTool())
	r, _ := a.PromptText(context.Background(), "go")
	<-p.Reached()
	a.Abort()
	r.Wait()
	built, _, _ := s.BuildContext()
	msgs := contract.ConversationMessages(built)
	larptest.AssertConsistent(t, msgs)
	if len(msgs) != 4 { // user, aborted assistant, two synthetic results
		t.Errorf("%d messages persisted", len(msgs))
	}
}

func TestResumeFromSession(t *testing.T) {
	store := session.NewMemory(session.Options{})
	s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	first := larptest.NewMockProvider(larptest.Turn().Text("first answer").Build())
	a := sessionAgent(t, first, s)
	run(t, a, "first question")
	a.Close()

	reopened, err := store.Open(context.Background(), s.Header().ID)
	if err != nil {
		t.Fatal(err)
	}
	second := larptest.NewMockProvider(larptest.Turn().Text("second answer").Build())
	b, err := FromSession(context.Background(), reopened, Options{Provider: second})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if len(b.Messages()) != 2 {
		t.Fatalf("resumed with %d messages", len(b.Messages()))
	}
	run(t, b, "follow-up")
	req := second.Requests()[0]
	if len(req.Messages) != 3 || req.Messages[0].(*contract.UserMessage).Content.Text() != "first question" {
		t.Errorf("resumed context: %d messages", len(req.Messages))
	}
	if msgs, _, _ := reopened.BuildContext(); len(msgs) != 4 {
		t.Errorf("session after resume has %d messages", len(msgs))
	}
}

var (
	registryOnce sync.Once
	lastOpened   atomic.Value
)

func TestResumeOpensProviderFromRegistry(t *testing.T) {
	const name = "agent-test-registry"
	registryOnce.Do(func() { // the registry is process-wide; -count>1 reruns the test
		contract.RegisterProvider(name, func(model string) (contract.Provider, error) {
			lastOpened.Store(model)
			return larptest.NewMockProvider(larptest.Turn().Text("from registry").Build()).WithInfo(contract.ModelInfo{ID: model, Provider: name}), nil
		})
	})
	s := newSession(t)
	if _, err := s.Append(context.Background(), &contract.ModelChangeEntry{Provider: name, Model: "big-model"}); err != nil {
		t.Fatal(err)
	}
	a, err := FromSession(context.Background(), s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if got, _ := lastOpened.Load().(string); got != "big-model" || a.State().Model.ID != "big-model" {
		t.Errorf("opened %q, model %q", got, a.State().Model.ID)
	}
	// No model recorded and no provider given: a clear error.
	if _, err := FromSession(context.Background(), newSession(t), Options{}); err == nil || !strings.Contains(err.Error(), "records no model") {
		t.Errorf("err = %v", err)
	}
	unknown := newSession(t)
	_, _ = unknown.Append(context.Background(), &contract.ModelChangeEntry{Provider: "nobody", Model: "x"})
	if _, err := FromSession(context.Background(), unknown, Options{}); err == nil {
		t.Error("unknown provider accepted")
	}
	if _, err := FromSession(context.Background(), nil, Options{}); err == nil {
		t.Error("nil session accepted")
	}
}

func TestSetProviderRecordsModelChange(t *testing.T) {
	s := newSession(t)
	a := sessionAgent(t, larptest.NewMockProvider(), s)
	other := larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "other", Provider: "mock"})
	if err := a.SetProvider(other); err != nil {
		t.Fatal(err)
	}
	if _, ref, _ := s.BuildContext(); ref.Model != "other" {
		t.Errorf("model %+v", ref)
	}
	n := len(s.Entries())
	if err := a.SetProvider(other); err != nil || len(s.Entries()) != n {
		t.Error("setting the same model again should not add an entry")
	}
}

// failingSession fails Append after a number of successful calls.
type failingSession struct {
	contract.Session
	ok atomic.Int32
}

func (f *failingSession) Append(ctx context.Context, e contract.SessionEntry) (contract.SessionEntry, error) {
	if f.ok.Add(-1) < 0 {
		return nil, errors.New("disk full")
	}
	return f.Session.Append(ctx, e)
}

func TestSessionWriteFailureStopsRun(t *testing.T) {
	fs := &failingSession{Session: newSession(t)}
	fs.ok.Store(3) // model change, user message, assistant message; the first tool result fails
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("never").Build())
	a := sessionAgent(t, m, fs, echoTool())
	events, res := run(t, a, "go")
	if res.Reason != contract.EndError || res.Err == nil || !strings.Contains(res.Err.Error(), "disk full") || m.Calls() != 1 {
		t.Fatalf("reason %s err %v calls %d", res.Reason, res.Err, m.Calls())
	}
	var sessErr *contract.ErrorEvent
	for _, e := range ofType[*contract.ErrorEvent](events) {
		if e.Source == contract.SourceSession {
			sessErr = e
		}
	}
	if sessErr == nil || !sessErr.Fatal || !strings.Contains(sessErr.Message, "missing this message") {
		t.Errorf("session error event %+v", sessErr)
	}
	larptest.AssertConsistent(t, a.Messages()) // memory stays consistent

	fs2 := &failingSession{Session: newSession(t)}
	fs2.ok.Store(0)
	if _, err := New(Options{Provider: larptest.NewMockProvider(), Session: fs2}); err == nil {
		t.Error("New must fail when the model cannot be recorded")
	}
	fs3 := &failingSession{Session: newSession(t)}
	fs3.ok.Store(1)
	a3, err := New(Options{Provider: larptest.NewMockProvider(), Session: fs3})
	if err != nil {
		t.Fatal(err)
	}
	defer a3.Close()
	if err := a3.SetProvider(larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "x", Provider: "y"})); err == nil || a3.State().Model.ID != "mock-1" {
		t.Errorf("SetProvider with a failing session: err %v model %s", err, a3.State().Model.ID)
	}
}

func TestThinkingLevelIsRecordedAndRestored(t *testing.T) {
	store := session.NewMemory(session.Options{})
	s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	reg, _ := tool.NewRegistry()
	a, err := New(Options{Provider: larptest.NewMockProvider(larptest.Turn().Text("a").Build()), Tools: reg, Session: s, Thinking: contract.ThinkingHigh})
	if err != nil {
		t.Fatal(err)
	}
	run(t, a, "first")
	a.Close()
	var changes []string
	for _, e := range s.Entries() {
		if c, ok := e.(*contract.ThinkingLevelChangeEntry); ok {
			changes = append(changes, c.ThinkingLevel)
		}
	}
	if len(changes) != 1 || changes[0] != "high" {
		t.Fatalf("recorded %v", changes)
	}
	// Resumed without a level: the session's comes back, and nothing new is recorded.
	m2 := larptest.NewMockProvider(larptest.Turn().Text("b").Build())
	b, err := FromSession(context.Background(), s, Options{Provider: m2, Tools: reg})
	if err != nil {
		t.Fatal(err)
	}
	run(t, b, "second")
	b.Close()
	if got := m2.Requests()[0].Thinking; got != contract.ThinkingHigh {
		t.Errorf("resumed thinking level %q", got)
	}
	// A caller's level wins and is recorded.
	m3 := larptest.NewMockProvider(larptest.Turn().Text("c").Build())
	c, _ := FromSession(context.Background(), s, Options{Provider: m3, Tools: reg, Thinking: contract.ThinkingLow})
	run(t, c, "third")
	c.Close()
	if got := m3.Requests()[0].Thinking; got != contract.ThinkingLow {
		t.Errorf("explicit thinking level %q", got)
	}
	if sc, _ := s.Context(); sc.ThinkingLevel != "low" {
		t.Errorf("session level %q", sc.ThinkingLevel)
	}
	// A session that never set a level resumes without one.
	s2, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	m4 := larptest.NewMockProvider(larptest.Turn().Text("d").Build())
	d, _ := FromSession(context.Background(), s2, Options{Provider: m4, Tools: reg})
	run(t, d, "fourth")
	d.Close()
	if got := m4.Requests()[0].Thinking; got != "" {
		t.Errorf("thinking level %q for a session with none", got)
	}
}

func TestSetThinkingRecordsAndClamps(t *testing.T) {
	s := newSession(t)
	think := larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "t", Provider: "mock", SupportsThinking: true})
	a := sessionAgent(t, think, s)
	if a.Thinking() != contract.ThinkingOff {
		t.Fatalf("default level %s", a.Thinking())
	}
	count := func() (n int) {
		for _, e := range s.Entries() {
			if _, ok := e.(*contract.ThinkingLevelChangeEntry); ok {
				n++
			}
		}
		return n
	}
	if got, err := a.SetThinking(contract.ThinkingOff); err != nil || got != contract.ThinkingOff || count() != 0 {
		t.Errorf("no change: %s %v, %d entries", got, err, count())
	}
	if got, err := a.SetThinking(contract.ThinkingMax); err != nil || got != contract.ThinkingHigh || a.Thinking() != contract.ThinkingHigh {
		t.Errorf("clamped: %s %v", got, err)
	}
	if sc, _ := s.Context(); sc.ThinkingLevel != "high" || count() != 1 {
		t.Errorf("session level %q, %d entries", sc.ThinkingLevel, count())
	}
	if _, err := a.SetThinking("turbo"); err == nil || !strings.Contains(err.Error(), "unknown thinking level") {
		t.Errorf("bad level: %v", err)
	}
	// Switching to a model that does not reason clamps to off and records it.
	if err := a.SetProvider(larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "p", Provider: "mock"})); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.SetThinking(a.Thinking()); got != contract.ThinkingOff || a.State().ThinkingLevel != contract.ThinkingOff {
		t.Errorf("after the model switch: %s", got)
	}
}

func TestSetThinkingDuringRunAndAfterClose(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow").Build())
	pause := m.PauseAt(contract.StreamTypeTextDelta, 2)
	a := sessionAgent(t, m, newSession(t))
	if _, err := a.PromptText(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	<-pause.Reached()
	if _, err := a.SetThinking(contract.ThinkingLow); !errors.Is(err, ErrBusy) {
		t.Errorf("during a run: %v", err)
	}
	pause.Resume()
	a.Close()
	if _, err := a.SetThinking(contract.ThinkingLow); !errors.Is(err, ErrClosed) {
		t.Errorf("after close: %v", err)
	}
}

func TestContextUsage(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Usage(500, 20).Build())
	a := sessionAgent(t, m, newSession(t))
	empty := a.ContextUsage()
	if empty.ContextWindow != 200000 || empty.Percent < 0 {
		t.Errorf("empty %+v", empty)
	}
	r, err := a.PromptText(context.Background(), strings.Repeat("word ", 400))
	if err != nil {
		t.Fatal(err)
	}
	<-r.Done()
	if u := a.ContextUsage(); u.Tokens <= empty.Tokens || u.Percent <= empty.Percent {
		t.Errorf("usage did not grow: %+v then %+v", empty, u)
	}
}
