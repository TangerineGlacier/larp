package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// smallModel has a 4000-token window: with a 1000-token reserve, compaction is due at
// 3000 tokens.
var smallModel = contract.ModelInfo{ID: "small", Provider: "mock", ContextWindow: 4000, MaxOutputTokens: 500}

func compactAgent(t *testing.T, p contract.Provider, s contract.Session, mutate func(*Options)) *Agent {
	t.Helper()
	reg, _ := tool.NewRegistry(echoTool())
	clock := time.UnixMilli(1792000000000)
	var cmu sync.Mutex
	opts := Options{Provider: p, Tools: reg, Session: s, NewID: counterIDs(), Clock: func() time.Time {
		cmu.Lock()
		defer cmu.Unlock()
		clock = clock.Add(time.Millisecond)
		return clock
	}, Compaction: &compaction.Settings{Enabled: true, ReserveTokens: 1000, KeepRecentTokens: 600}}
	if mutate != nil {
		mutate(&opts)
	}
	a, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// big is a prompt of about n tokens.
func big(n int) string { return strings.Repeat("word ", n*4/5) }

func wait(t *testing.T, r *Run) ([]contract.Event, RunResult) {
	t.Helper()
	events := slices.Collect(r.Events())
	res := r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatalf("event order:\n%v", err)
	}
	return events, res
}

// firstText is the text of a user message or a compaction summary.
func firstText(m contract.Message) string {
	switch m := m.(type) {
	case *contract.UserMessage:
		return m.Content.Text()
	case *contract.CompactionSummaryMessage:
		return m.Summary
	}
	return ""
}

func TestThresholdCompaction(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript {
		return larptest.Turn().Text("ok").Build()
	}).WithInfo(smallModel)
	a := compactAgent(t, m, s, nil)
	var compactions int
	const runs = 10
	for i := range runs {
		events, res := run(t, a, big(700))
		if res.Reason != contract.EndCompleted {
			t.Fatalf("run %d: %s %v", i, res.Reason, res.Err)
		}
		if res.Compacted {
			compactions++
			starts := ofType[*contract.CompactionStart](events)
			ends := ofType[*contract.CompactionEnd](events)
			if len(starts) != 1 || starts[0].Reason != "threshold" || starts[0].TokensBefore < 3000 {
				t.Fatalf("run %d: starts %+v", i, starts)
			}
			if ends[0].Aborted || ends[0].TokensAfter >= starts[0].TokensBefore || ends[0].SummaryMessageID == "" {
				t.Fatalf("run %d: end %+v", i, ends[0])
			}
		}
		// Every request stays under the window.
		reqs := m.Requests()
		if est := compaction.Estimate(reqs[len(reqs)-1]); est > smallModel.ContextWindow {
			t.Fatalf("run %d: request of %d tokens", i, est)
		}
	}
	if compactions < 2 {
		t.Fatalf("%d compactions in %d runs", compactions, runs)
	}
	msgs := a.Messages()
	if _, ok := msgs[0].(*contract.CompactionSummaryMessage); !ok {
		t.Fatalf("first message %#v", msgs[0])
	}
	// The second compaction merges the first into one digest: one header, nothing nested.
	if sum := firstText(msgs[0]); strings.Count(sum, "[Earlier conversation compacted") != 1 || strings.Contains(sum, "Summary of the conversation before that") {
		t.Errorf("second compaction did not merge the first:\n%s", sum)
	}
	larptest.AssertConsistent(t, msgs)
	// The session rebuilds the same in-context view and keeps the full history.
	// The in-context view includes the system messages: compaction replays them into one
	// at the cut, and the session rebuilds the same one (from the entry's snapshot).
	built, _, _ := s.BuildContext()
	a.mu.Lock()
	transcript := append(contract.Messages(nil), a.messages...)
	a.mu.Unlock()
	if jsonOf(t, built) != jsonOf(t, transcript) {
		t.Errorf("session context differs from the agent's:\n%s\n%s", jsonOf(t, built), jsonOf(t, transcript))
	}
	if sm := contract.InitialSystemMessage(transcript); sm == nil || len(sm.ToolsAdded) == 0 {
		t.Errorf("the compacted context lost the system message: %#v", transcript[0])
	}
	n := 0
	for _, e := range s.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() != contract.RoleSystem {
			n++
		}
	}
	if n != 2*runs {
		t.Errorf("session holds %d conversation messages, want all %d", n, 2*runs)
	}
}

func TestThresholdCompactionDisabled(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build()).WithInfo(smallModel)
	a := compactAgent(t, m, nil, func(o *Options) { o.Compaction = &compaction.Settings{} })
	events, _ := run(t, a, big(5000))
	if len(ofType[*contract.CompactionStart](events)) != 0 {
		t.Error("compacted although disabled")
	}
}

func TestThresholdNothingToCompactIsNotRetried(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(),
		larptest.Turn().Text("ok").Build(),
	).WithInfo(smallModel)
	a := compactAgent(t, m, nil, nil)
	events, res := run(t, a, big(5000)) // one huge message: nothing older to compact
	if res.Reason != contract.EndCompleted || res.Compacted {
		t.Fatalf("%s compacted=%v", res.Reason, res.Compacted)
	}
	if n := len(ofType[*contract.CompactionStart](events)); n != 1 {
		t.Errorf("%d compaction attempts in a two-turn run, want 1", n)
	}
	if errs := ofType[*contract.ErrorEvent](events); len(errs) != 1 || errs[0].Code != "compaction_skipped" || errs[0].Fatal {
		t.Errorf("errors %+v", errs)
	}
}

func TestOverflowCompactsAndRetries(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(
		larptest.Turn().Text("first").Build(),
		larptest.Turn().Error(contract.ErrContextOverflow, "prompt is too long").Build(),
		larptest.Turn().Text("recovered").Build(),
	)
	a := compactAgent(t, m, s, func(o *Options) { o.Compaction = &compaction.Settings{KeepRecentTokens: 10} })
	run(t, a, big(400))
	events, res := run(t, a, "next")
	if res.Reason != contract.EndCompleted || res.Turns != 2 || !res.Compacted || res.FinalMessage.Content.Text() != "recovered" {
		t.Fatalf("result %+v", res)
	}
	errs := ofType[*contract.ErrorEvent](events)
	if len(errs) != 1 || errs[0].Fatal || errs[0].Code != "context_overflow" {
		t.Fatalf("errors %+v", errs)
	}
	if st := ofType[*contract.CompactionStart](events); len(st) != 1 || st[0].Reason != "overflow" {
		t.Fatalf("compaction %+v", st)
	}
	// The retry request starts with the summary and does not resend the failed message.
	req := m.Requests()[2]
	if u, ok := conv(req)[0].(*contract.UserMessage); !ok || !strings.HasPrefix(u.Content.Text(), contract.CompactionSummaryPrefix) {
		t.Fatalf("retry request's conversation starts with %#v", conv(req)[0])
	}
	if sm := leading(req); sm == nil || len(sm.ToolsAdded) == 0 {
		t.Errorf("the retry request lost the system message: %#v", req.Messages[0])
	}
	for _, msg := range req.Messages {
		if am, ok := msg.(*contract.AssistantMessage); ok && am.StopReason == contract.StopError {
			t.Fatal("failed assistant message was resent")
		}
	}
	// The failed message stays in the history.
	var failed int
	for _, msg := range a.Messages() {
		if am, ok := msg.(*contract.AssistantMessage); ok && am.StopReason == contract.StopError {
			failed++
		}
	}
	if failed != 1 {
		t.Errorf("%d failed messages in history", failed)
	}
}

func TestSecondOverflowIsFatal(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().Text("first").Build(),
		larptest.Turn().Error(contract.ErrContextOverflow, "too long").Build(),
		larptest.Turn().Error(contract.ErrContextOverflow, "still too long").Build(),
	)
	a := compactAgent(t, m, nil, func(o *Options) { o.Compaction = &compaction.Settings{KeepRecentTokens: 10} })
	run(t, a, big(400))
	events, res := run(t, a, "next")
	if res.Reason != contract.EndError || res.Turns != 2 {
		t.Fatalf("result %s turns %d", res.Reason, res.Turns)
	}
	var pe *contract.ProviderError
	if !errors.As(res.Err, &pe) || pe.Code != contract.ErrContextOverflow {
		t.Fatalf("err %v", res.Err)
	}
	if errs := ofType[*contract.ErrorEvent](events); len(errs) != 2 || errs[0].Fatal || !errs[1].Fatal {
		t.Fatalf("errors %+v", errs)
	}
}

func TestOverflowWithNothingToCompactIsFatal(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Error(contract.ErrContextOverflow, "too long").Build())
	a := compactAgent(t, m, nil, nil)
	events, res := run(t, a, "hi")
	if res.Reason != contract.EndError || res.Compacted || m.Calls() != 1 {
		t.Fatalf("result %s compacted=%v calls=%d", res.Reason, res.Compacted, m.Calls())
	}
	if n := len(ofType[*contract.CompactionEnd](events)); n != 1 {
		t.Errorf("%d compaction_end events", n)
	}
}

func TestManualCompact(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(), larptest.Turn().Text("three").Build())
	a := compactAgent(t, m, s, func(o *Options) { o.Compaction = &compaction.Settings{KeepRecentTokens: 50} })
	run(t, a, big(300))
	run(t, a, big(300))
	r, err := a.Compact(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r2, err := a.Compact(context.Background())
	if !errors.Is(err, ErrBusy) && err != nil {
		t.Fatalf("second Compact: %v", err)
	}
	events, res := wait(t, r)
	if r2 != nil {
		// The first run had already finished, so a second compaction ran too: wait for it, and
		// check the first one's entry below, not the second's.
		wait(t, r2)
	}
	if res.Reason != contract.EndCompleted || res.Turns != 0 || !res.Compacted || m.Calls() != 2 {
		t.Fatalf("result %+v calls %d", res, m.Calls())
	}
	if got := types(events); got != "agent_start compaction_start compaction_end agent_end" {
		t.Fatalf("events: %s", got)
	}
	if st := ofType[*contract.CompactionStart](events)[0]; st.Reason != "manual" {
		t.Errorf("reason %s", st.Reason)
	}
	var entry *contract.CompactionEntry
	for _, e := range s.Entries() {
		if c, ok := e.(*contract.CompactionEntry); ok && entry == nil {
			entry = c
		}
	}
	if entry == nil || entry.Compactor != "digest" || entry.TokensAfter >= entry.TokensBefore || string(entry.Details) == "" {
		t.Fatalf("entry %+v", entry)
	}
	// A resumed agent sees the same compacted view.
	b, err := FromSession(context.Background(), s, Options{Provider: m})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if jsonOf(t, b.Messages()) != jsonOf(t, a.Messages()) {
		t.Error("resumed context differs")
	}
	// The next run sends the summary.
	run(t, a, "go on")
	if req := m.Requests()[2]; !strings.HasPrefix(conv(req)[0].(*contract.UserMessage).Content.Text(), contract.CompactionSummaryPrefix) {
		t.Error("next request lacks the summary")
	}
	a.Close()
	if _, err := a.Compact(context.Background()); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
}

func TestCompactLeavesQueuedInputQueued(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build())
	a := compactAgent(t, m, nil, nil)
	run(t, a, "hi")
	a.mu.Lock()
	a.followUp = append(a.followUp, a.userMessage(contract.Blocks{&contract.TextBlock{Text: "later"}}, contract.OriginFollowUp))
	a.mu.Unlock()
	r, _ := a.Compact(context.Background())
	wait(t, r)
	if st := a.State(); st.QueuedFollowUp != 1 {
		t.Errorf("queue %+v", st)
	}
}

type fakeCompactor struct {
	fn func(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error)
}

func (fakeCompactor) Name() string { return "fake" }
func (f fakeCompactor) Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	return f.fn(ctx, in)
}

func summary(text string) *contract.CompactionSummaryMessage {
	return &contract.CompactionSummaryMessage{Summary: text}
}

// prefix is a plan that summarizes the first cut of n messages and keeps the rest.
func prefix(n, cut int) []contract.Disposition {
	plan := make([]contract.Disposition, n)
	for i := range plan {
		plan[i] = contract.Keep
		if i < cut {
			plan[i] = contract.Summarize
		}
	}
	return plan
}

func TestCompactorFailuresLeaveContextUnchanged(t *testing.T) {
	cases := map[string]struct {
		fn   func(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error)
		code string
	}{
		"error": {func(context.Context, contract.CompactionInput) (*contract.CompactionResult, error) {
			return nil, errors.New("boom")
		}, "compaction_failed"},
		"panic": {func(context.Context, contract.CompactionInput) (*contract.CompactionResult, error) {
			panic("kaboom")
		}, "compaction_failed"},
		"wrong plan length": {func(context.Context, contract.CompactionInput) (*contract.CompactionResult, error) {
			return &contract.CompactionResult{Plan: []contract.Disposition{contract.Summarize}, Summaries: []*contract.CompactionSummaryMessage{summary("s")}}, nil
		}, "compaction_invalid"},
		"no summary": {func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			return &contract.CompactionResult{Plan: prefix(len(in.Messages), 1)}, nil
		}, "compaction_invalid"},
		"empty summary": {func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			return &contract.CompactionResult{Plan: prefix(len(in.Messages), 1), Summaries: []*contract.CompactionSummaryMessage{{}}}, nil
		}, "compaction_invalid"},
		"unknown disposition": {func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			plan := prefix(len(in.Messages), 1)
			plan[0] = "obliterate"
			return &contract.CompactionResult{Plan: plan, Summaries: []*contract.CompactionSummaryMessage{summary("s")}}, nil
		}, "compaction_invalid"},
		"changes nothing": {func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			return &contract.CompactionResult{Plan: prefix(len(in.Messages), 0)}, nil
		}, "compaction_invalid"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := larptest.NewMockProvider(larptest.Turn().Text("one").Build())
			a := compactAgent(t, m, newSession(t), func(o *Options) { o.Compactor = fakeCompactor{c.fn} })
			run(t, a, "hi")
			before := jsonOf(t, a.Messages())
			r, _ := a.Compact(context.Background())
			events, res := wait(t, r)
			if res.Compacted || res.Reason != contract.EndCompleted {
				t.Fatalf("%+v", res)
			}
			errs := ofType[*contract.ErrorEvent](events)
			if len(errs) != 1 || errs[0].Code != c.code || errs[0].Fatal {
				t.Fatalf("errors %+v", errs)
			}
			if jsonOf(t, a.Messages()) != before {
				t.Error("context changed")
			}
		})
	}
}

func TestCustomCompactorResult(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build())
	var got contract.CompactionInput
	a := compactAgent(t, m, s, func(o *Options) {
		o.Compactor = fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			got = in
			// Index 2 is a tool result: the engine keeps its call, the result's disposition.
			res := contract.PrefixPlan(len(in.Messages), 2, summary("summed"))
			res.Usage = &contract.Usage{InputTokens: 7, OutputTokens: 3}
			return res, nil
		}}
	})
	run(t, a, "hi")
	r, _ := a.Compact(context.Background())
	events, res := wait(t, r)
	if !res.Compacted || res.Usage.InputTokens != 7 {
		t.Fatalf("%+v", res)
	}
	if got.Reason != contract.CompactManual || got.Provider != m || got.Model.ID != m.Info().ID || len(got.Messages) != 4 || got.TargetTokens == 0 {
		t.Errorf("input %+v", got)
	}
	if u := ofType[*contract.UsageReport](events); len(u) != 1 || u[0].Purpose != "compaction" {
		t.Errorf("usage %+v", u)
	}
	msgs := a.Messages()
	if len(msgs) != 4 || firstText(msgs[0]) != "summed" || msgs[0].MessageID() == "" {
		t.Fatalf("messages %s", jsonOf(t, msgs))
	}
	if _, ok := msgs[1].(*contract.AssistantMessage); !ok {
		t.Errorf("kept part starts with %T", msgs[1])
	}
	larptest.AssertConsistent(t, msgs)
	if st := a.State(); st.Usage.InputTokens != 7 {
		t.Errorf("agent usage %+v", st.Usage)
	}
}

func TestCompactWithUnpersistedMessagesIsSkipped(t *testing.T) {
	m := larptest.NewMockProvider()
	seed := contract.Messages{
		&contract.UserMessage{ID: "u1", Content: contract.Blocks{&contract.TextBlock{Text: big(300)}}},
		&contract.AssistantMessage{ID: "a1", StopReason: contract.StopEndTurn, Content: contract.Blocks{&contract.TextBlock{Text: "x"}}},
		&contract.UserMessage{ID: "u2", Content: contract.Blocks{&contract.TextBlock{Text: big(300)}}},
	}
	a := compactAgent(t, m, newSession(t), func(o *Options) {
		o.Messages = seed
		o.Compaction = &compaction.Settings{KeepRecentTokens: 10}
	})
	r, _ := a.Compact(context.Background())
	events, res := wait(t, r)
	if res.Compacted || len(ofType[*contract.ErrorEvent](events)) != 1 || len(a.Messages()) != 3 {
		t.Fatalf("%+v %s", res, types(events))
	}
}

func TestAbortDuringCompaction(t *testing.T) {
	started := make(chan struct{})
	m := larptest.NewMockProvider(larptest.Turn().Text("one").Build())
	a := compactAgent(t, m, nil, func(o *Options) {
		o.Compactor = fakeCompactor{func(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
			close(started)
			<-ctx.Done()
			return contract.PrefixPlan(len(in.Messages), 1, summary("late")), nil
		}}
	})
	run(t, a, "hi")
	r, _ := a.Compact(context.Background())
	<-started
	a.Abort()
	events, res := wait(t, r)
	if res.Reason != contract.EndAborted || res.Compacted || !errors.Is(res.Err, ErrAborted) {
		t.Fatalf("%+v", res)
	}
	if end := ofType[*contract.CompactionEnd](events); len(end) != 1 || !end[0].Aborted {
		t.Fatalf("end %+v", end)
	}
	if len(a.Messages()) != 2 {
		t.Error("aborted compaction changed the context")
	}
}

func TestAbortDuringThresholdCompactionEndsRun(t *testing.T) {
	started := make(chan struct{})
	m := larptest.NewMockProvider(larptest.Turn().Text("one").Build()).WithInfo(smallModel)
	a := compactAgent(t, m, nil, func(o *Options) {
		o.Messages = contract.Messages{
			&contract.UserMessage{ID: "u0", Content: contract.Blocks{&contract.TextBlock{Text: big(2000)}}},
			&contract.AssistantMessage{ID: "a0", StopReason: contract.StopEndTurn, Content: contract.Blocks{&contract.TextBlock{Text: "x"}}},
		}
		o.Compactor = fakeCompactor{func(ctx context.Context, _ contract.CompactionInput) (*contract.CompactionResult, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}}
	})
	r, _ := a.PromptText(context.Background(), big(1500))
	<-started
	a.Abort()
	events, res := wait(t, r)
	if res.Reason != contract.EndAborted || m.Calls() != 0 || res.Turns != 1 {
		t.Fatalf("%+v calls %d: %s", res, m.Calls(), types(events))
	}
}

func TestProviderViewSkipsFailedMessages(t *testing.T) {
	in := contract.Messages{
		&contract.UserMessage{ID: "u"},
		&contract.AssistantMessage{ID: "e", StopReason: contract.StopError},
		&contract.AssistantMessage{ID: "x", StopReason: contract.StopAborted},
		&contract.AssistantMessage{ID: "y", StopReason: contract.StopAborted, Content: contract.Blocks{&contract.TextBlock{Text: "part"}}},
		&contract.AssistantMessage{ID: "z", StopReason: contract.StopEndTurn},
	}
	var ids []string
	for _, m := range providerView(in) {
		ids = append(ids, m.MessageID())
	}
	if strings.Join(ids, ",") != "u,y,z" {
		t.Errorf("view %v", ids)
	}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSummaryCompactorInTheLoop(t *testing.T) {
	for _, fail := range []bool{false, true} {
		m := larptest.NewMockProviderFunc(func(req *contract.Request, call int) larptest.TurnScript {
			if sm := contract.InitialSystemMessage(req.Messages); sm != nil && len(sm.Sections) > 0 && sm.Sections[0].Name == "compaction" {
				if fail {
					return larptest.Turn().Error(contract.ErrOverloaded, "busy").Build()
				}
				return larptest.Turn().Text("## Goal\nkeep going").Usage(500, 20).Build()
			}
			return larptest.Turn().Text("ok").Usage(100, 5).Build()
		})
		a := compactAgent(t, m, newSession(t), func(o *Options) {
			o.Compactor = &compaction.Summary{KeepRecentTokens: 10}
		})
		for _, p := range []string{big(300), "more"} {
			if _, res := run(t, a, p); res.Reason != contract.EndCompleted {
				t.Fatalf("run: %s %v", res.Reason, res.Err)
			}
		}
		r, _ := a.Compact(context.Background())
		events, res := wait(t, r)
		if !res.Compacted {
			t.Fatalf("fail=%v: not compacted", fail)
		}
		usage := ofType[*contract.UsageReport](events)
		errs := ofType[*contract.ErrorEvent](events)
		text := firstText(a.Messages()[0])
		if fail {
			if len(usage) != 0 || len(errs) != 1 || errs[0].Code != "compaction_fallback" || errs[0].Fatal || !strings.Contains(text, "User requests:") {
				t.Errorf("fallback: usage %+v errors %+v summary %q", usage, errs, text)
			}
		} else {
			if len(usage) != 1 || usage[0].Purpose != "compaction" || usage[0].Usage.InputTokens != 500 || len(errs) != 0 || !strings.HasSuffix(text, "## Goal\nkeep going") {
				t.Errorf("summary: usage %+v errors %+v summary %q", usage, errs, text)
			}
			if a.State().Usage.InputTokens != 700 {
				t.Errorf("agent usage %+v", a.State().Usage)
			}
		}
	}
}

func TestThresholdRetriedOnceContextGrows(t *testing.T) {
	long := strings.Repeat("y", 800) // ~200 tokens per echo call and result
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"`+long+`"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"`+long+`"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"`+long+`"}`).Build(),
		larptest.Turn().Text("done").Build(),
	).WithInfo(smallModel)
	a := compactAgent(t, m, nil, nil)
	events, res := run(t, a, big(3200)) // one huge prompt: nothing older to compact at first
	if res.Reason != contract.EndCompleted || !res.Compacted {
		t.Fatalf("%s compacted=%v: %s", res.Reason, res.Compacted, types(events))
	}
	skipped := 0
	for _, e := range ofType[*contract.ErrorEvent](events) {
		if e.Code == "compaction_skipped" {
			skipped++
		}
	}
	if skipped == 0 || skipped >= res.Turns {
		t.Errorf("%d skipped attempts in %d turns", skipped, res.Turns)
	}
	if _, ok := a.Messages()[0].(*contract.CompactionSummaryMessage); !ok {
		t.Error("the huge prompt was not compacted once the context grew")
	}
}
