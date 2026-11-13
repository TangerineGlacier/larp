package agent

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

// planCompactor returns a fixed plan (one summary text per run, "S1", "S2", ... in order).
func planCompactor(plan ...contract.Disposition) fakeCompactor {
	return fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
		res := &contract.CompactionResult{Plan: append([]contract.Disposition(nil), plan...)}
		for i, d := range plan {
			if d == contract.Summarize && (i == 0 || plan[i-1] != contract.Summarize) {
				res.Summaries = append(res.Summaries, summary("S"+string(rune('1'+len(res.Summaries)))))
			}
		}
		return res, nil
	}}
}

// viewOf lists a context as "role:text", with summaries as "SUM:text".
func viewOf(msgs contract.Messages) []string {
	var out []string
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.SystemMessage:
			out = append(out, "sys")
		case *contract.CompactionSummaryMessage:
			out = append(out, "SUM:"+m.Summary)
		case *contract.UserMessage:
			out = append(out, "U:"+m.Content.Text())
		case *contract.AssistantMessage:
			out = append(out, "A:"+m.Content.Text())
		case *contract.ToolResultMessage:
			out = append(out, "R:"+m.Content.Text())
		default:
			out = append(out, string(m.Role()))
		}
	}
	return out
}

func stores(t *testing.T) map[string]contract.SessionStore {
	return map[string]contract.SessionStore{
		"memory": session.NewMemory(session.Options{}),
		"jsonl":  session.NewJSONL(t.TempDir(), session.Options{}),
	}
}

// converse runs three prompts, leaving the conversation u1 a1 u2 a2 u3 a3.
func converse3(t *testing.T, store contract.SessionStore, plan []contract.Disposition) (*Agent, contract.Session, *larptest.MockProvider) {
	t.Helper()
	s, err := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	if err != nil {
		t.Fatal(err)
	}
	m := larptest.NewMockProvider(
		larptest.Turn().Text("a1").Build(), larptest.Turn().Text("a2").Build(), larptest.Turn().Text("a3").Build(),
		larptest.Turn().Text("a4").Build(),
	)
	a := compactAgent(t, m, s, func(o *Options) { o.Compactor = planCompactor(plan...) })
	for _, p := range []string{"u1", "u2", "u3"} {
		run(t, a, p)
	}
	return a, s, m
}

func compactNow(t *testing.T, a *Agent) []contract.Event {
	t.Helper()
	r, err := a.Compact(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	events, res := wait(t, r)
	if !res.Compacted {
		t.Fatalf("not compacted: %+v\n%s", res, types(events))
	}
	return events
}

// What the session rebuilds on resume is exactly what the agent holds in memory.
func sameAsSession(t *testing.T, a *Agent, s contract.Session) {
	t.Helper()
	sc, err := s.Context()
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	mem := jsonOf(t, a.messages)
	a.mu.Unlock()
	if got := jsonOf(t, sc.Messages); got != mem {
		t.Errorf("the session rebuilds a different context\nmemory:  %s\nsession: %s", mem, got)
	}
}

func TestPlanApplication(t *testing.T) {
	K, S, D := contract.Keep, contract.Summarize, contract.Drop
	cases := map[string]struct {
		plan []contract.Disposition
		want []string
		// entries expected after the three runs: compaction entries and context edits.
		compactions, edits int
	}{
		"leading cut and a drop":  {[]contract.Disposition{S, S, K, D, K, K}, []string{"sys", "SUM:S1", "U:u2", "U:u3", "A:a3"}, 1, 1},
		"a summary in the middle": {[]contract.Disposition{K, K, S, S, K, K}, []string{"sys", "U:u1", "A:a1", "SUM:S1", "U:u3", "A:a3"}, 0, 2},
		"drops at the start":      {[]contract.Disposition{D, D, K, K, K, K}, []string{"sys", "U:u2", "A:a2", "U:u3", "A:a3"}, 0, 2},
		"two runs and a drop":     {[]contract.Disposition{S, S, D, K, S, K}, []string{"sys", "SUM:S1", "A:a2", "SUM:S2", "A:a3"}, 1, 1}, // the drop is part of the leading cut
		"keep, drop, summarize":   {[]contract.Disposition{K, D, S, S, K, K}, []string{"sys", "U:u1", "SUM:S1", "U:u3", "A:a3"}, 0, 3},
	}
	for name, tc := range cases {
		for storeName, store := range stores(t) {
			t.Run(name+"/"+storeName, func(t *testing.T) {
				a, s, _ := converse3(t, store, tc.plan)
				events := compactNow(t, a)
				if got := viewOf(a.Messages()); !equalStrings(got, tc.want[1:]) {
					t.Errorf("conversation %v, want %v", got, tc.want[1:])
				}
				a.mu.Lock()
				full := viewOf(a.messages)
				a.mu.Unlock()
				if !equalStrings(full, tc.want) {
					t.Errorf("context %v, want %v", full, tc.want)
				}
				comp, edits := 0, 0
				for _, e := range s.Entries() {
					switch e.(type) {
					case *contract.CompactionEntry:
						comp++
					case *contract.ContextEditEntry:
						edits++
					}
				}
				if comp != tc.compactions || edits != tc.edits {
					t.Errorf("session has %d compaction and %d context_edit entries, want %d and %d", comp, edits, tc.compactions, tc.edits)
				}
				sameAsSession(t, a, s)
				larptest.AssertConsistent(t, a.Messages())
				var end *contract.CompactionEnd
				for _, e := range ofType[*contract.CompactionEnd](events) {
					end = e
				}
				hasSummary := strings.Contains(strings.Join(tc.want, " "), "SUM:")
				if end == nil || (end.SummaryMessageID != "") != hasSummary || end.TokensAfter <= 0 {
					t.Errorf("compaction_end %+v", end)
				}
				if hasSummary {
					found := false
					for _, m := range a.Messages() {
						found = found || m.MessageID() == end.SummaryMessageID
					}
					if !found {
						t.Errorf("compaction_end names %q, which is not in the context", end.SummaryMessageID)
					}
				}

				// A resumed agent holds the same context, and the conversation goes on from it.
				m2 := larptest.NewMockProvider(larptest.Turn().Text("a4").Build())
				resumed, err := FromSession(context.Background(), s, Options{Provider: m2, NewID: counterIDs()})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(resumed.Close)
				if got := viewOf(resumed.Messages()); !equalStrings(got, tc.want[1:]) {
					t.Errorf("resumed conversation %v, want %v", got, tc.want[1:])
				}
				run(t, resumed, "u4")
				larptest.AssertConsistent(t, m2.Requests()[0].Messages)
			})
		}
	}
}

func equalStrings(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

// A second compaction works on the result of the first, whichever way the first was persisted.
func TestPlansCompose(t *testing.T) {
	K, S, D := contract.Keep, contract.Summarize, contract.Drop
	for storeName, store := range stores(t) {
		t.Run(storeName, func(t *testing.T) {
			// First a summary in the middle, then (over the 5 messages u1 a1 SUM u3 a3) a leading cut that
			// takes the summary with it, then a drop of a message that holds a summary.
			s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
			m := larptest.NewMockProvider(larptest.Turn().Text("a1").Build(), larptest.Turn().Text("a2").Build(), larptest.Turn().Text("a3").Build())
			var next []contract.Disposition
			a := compactAgent(t, m, s, func(o *Options) {
				o.Compactor = fakeCompactor{func(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
					return planCompactor(next...).fn(ctx, in)
				}}
			})
			for _, p := range []string{"u1", "u2", "u3"} {
				run(t, a, p)
			}
			next = []contract.Disposition{K, K, S, S, K, K}
			compactNow(t, a)
			sameAsSession(t, a, s)
			if got := viewOf(a.Messages()); !equalStrings(got, []string{"U:u1", "A:a1", "SUM:S1", "U:u3", "A:a3"}) {
				t.Fatalf("after the first: %v", got)
			}
			// Drop the summary that sits in a message's place, and the first message.
			next = []contract.Disposition{D, K, D, K, K}
			compactNow(t, a)
			sameAsSession(t, a, s)
			if got := viewOf(a.Messages()); !equalStrings(got, []string{"A:a1", "U:u3", "A:a3"}) {
				t.Fatalf("after the second: %v", got)
			}
			// A leading cut over what is left (a summary run at the start becomes a compaction entry).
			next = []contract.Disposition{S, S, K}
			compactNow(t, a)
			sameAsSession(t, a, s)
			if got := viewOf(a.Messages()); !equalStrings(got, []string{"SUM:S1", "A:a3"}) {
				t.Fatalf("after the third: %v", got)
			}
			// The conversation goes on from the composed context, also after a resume.
			m2 := larptest.NewMockProvider(larptest.Turn().Text("a4").Build())
			resumed, err := FromSession(context.Background(), s, Options{Provider: m2, NewID: counterIDs()})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(resumed.Close)
			if got := viewOf(resumed.Messages()); !equalStrings(got, []string{"SUM:S1", "A:a3"}) {
				t.Errorf("resumed: %v", got)
			}
			run(t, resumed, "u4")
			larptest.AssertConsistent(t, m2.Requests()[0].Messages)
		})
	}
}

// An invalid plan is replaced by the digest's, with a warning; the context is still compacted.
func TestInvalidPlanFallsBackToDigest(t *testing.T) {
	for storeName, store := range stores(t) {
		t.Run(storeName, func(t *testing.T) {
			s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
			m := larptest.NewMockProvider(larptest.Turn().Text(big(400)).Build(), larptest.Turn().Text(big(400)).Build(), larptest.Turn().Text("last").Build())
			a := compactAgent(t, m, s, func(o *Options) {
				o.Compaction.KeepRecentTokens = 100
				o.Compactor = fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
					res := contract.PrefixPlan(len(in.Messages), 2, summary("fine"))
					res.Plan = res.Plan[:1] // the wrong length
					res.Usage = &contract.Usage{InputTokens: 5}
					return res, nil
				}}
			})
			for _, p := range []string{big(400), big(400), "go on"} {
				run(t, a, p)
			}
			events := compactNow(t, a)
			var warn *contract.ErrorEvent
			for _, e := range ofType[*contract.ErrorEvent](events) {
				if e.Code == "compaction_fallback" {
					warn = e
				}
			}
			if warn == nil || !strings.Contains(warn.Message, "the plan has 1 dispositions") || !strings.Contains(warn.Message, "digest was used") {
				t.Fatalf("events %s, warning %+v", types(events), warn)
			}
			if _, ok := a.Messages()[0].(*contract.CompactionSummaryMessage); !ok {
				t.Errorf("first message is %T", a.Messages()[0])
			}
			if got := a.State().Usage.InputTokens; got < 5 {
				t.Errorf("the failed compactor's usage was lost: %d", got)
			}
			sameAsSession(t, a, s)
			if e := s.Entries()[len(s.Entries())-1].(*contract.CompactionEntry); e.Compactor != "digest" {
				t.Errorf("compactor recorded as %q", e.Compactor)
			}
		})
	}
}

// Pinned messages survive, and a tool call keeps its results.
func TestPlanRespectsPinnedAndToolPairs(t *testing.T) {
	for storeName, store := range stores(t) {
		t.Run(storeName, func(t *testing.T) {
			s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
			m := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(), larptest.Turn().Text("done").Build(), larptest.Turn().Text("a2").Build())
			a := compactAgent(t, m, s, nil)
			a.opts.Compactor = fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
				// Summarize everything but the last message; the user message is pinned, the tool result drops.
				plan := make([]contract.Disposition, len(in.Messages))
				for i := range plan {
					plan[i] = contract.Summarize
				}
				plan[len(plan)-1] = contract.Keep
				for i, msg := range in.Messages {
					if _, ok := msg.(*contract.ToolResultMessage); ok {
						plan[i] = contract.Drop
					}
				}
				return &contract.CompactionResult{Plan: plan, Summaries: []*contract.CompactionSummaryMessage{summary("S1"), summary("S2")}}, nil
			}}
			run(t, a, "important")
			a.mu.Lock()
			a.messages[1].(*contract.UserMessage).Pinned = true // the user message is the first after the system message
			a.mu.Unlock()
			run(t, a, "more")
			compactNow(t, a)
			got := viewOf(a.Messages())
			// user "important" pinned (kept); assistant+result kept as a group (summarize + drop: summarize wins... then
			// the group is summarized with the run); the rest as planned.
			if got[0] != "U:important" {
				t.Errorf("view %v", got)
			}
			larptest.AssertConsistent(t, a.Messages())
			for _, g := range got {
				if strings.HasPrefix(g, "R:") && !contains(got, "A:") {
					t.Errorf("a result without its call: %v", got)
				}
			}
		})
	}
}

func contains(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// randomConversation fills a session with users, assistants with and without tool calls, and the
// tool results, some of them pinned.
func randomConversation(t *testing.T, s contract.Session, rng *rand.Rand) {
	t.Helper()
	add := func(m contract.Message) {
		if _, err := s.Append(context.Background(), &contract.MessageEntry{Message: m}); err != nil {
			t.Fatal(err)
		}
	}
	call, n := 0, 0
	pin := func() bool { return rng.Intn(8) == 0 }
	for turns := 2 + rng.Intn(7); turns > 0; turns-- {
		if n == 0 || rng.Intn(3) == 0 {
			n++
			add(&contract.UserMessage{ID: fmt.Sprintf("u%d", n), Content: contract.Blocks{&contract.TextBlock{Text: fmt.Sprintf("request %d", n)}}, Pinned: pin()})
		}
		var ids []string
		for k := rng.Intn(3); k > 0; k-- {
			call++
			ids = append(ids, fmt.Sprintf("c%d", call))
		}
		n++
		am := &contract.AssistantMessage{ID: fmt.Sprintf("a%d", n), Content: contract.Blocks{&contract.TextBlock{Text: fmt.Sprintf("work %d", n)}}, StopReason: contract.StopEndTurn, Pinned: pin()}
		for _, id := range ids {
			am.Content = append(am.Content, &contract.ToolCallBlock{ID: id, Name: "echo", Args: []byte(`{"text":"x"}`)})
			am.StopReason = contract.StopToolUse
		}
		add(am)
		for _, id := range ids {
			n++
			add(&contract.ToolResultMessage{ID: fmt.Sprintf("r%d", n), ToolCallID: id, ToolName: "echo", Content: contract.Blocks{&contract.TextBlock{Text: "out " + id}}, Pinned: pin()})
		}
	}
}

// Random conversations, random plans: whatever the plan, the compacted context is consistent, it
// is exactly what the session rebuilds, and a second compaction on top of it still works.
func TestPlanProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	applied := 0
	for storeName, store := range stores(t) {
		for iter := 0; iter < 150; iter++ {
			s, err := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
			if err != nil {
				t.Fatal(err)
			}
			randomConversation(t, s, rng)
			plans := 2
			a, err := FromSession(context.Background(), s, Options{
				Provider: larptest.NewMockProvider(), NewID: counterIDs(), Tools: mustRegistry(t),
				Compactor: fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
					res := &contract.CompactionResult{Plan: make([]contract.Disposition, len(in.Messages))}
					for i := range res.Plan {
						res.Plan[i] = []contract.Disposition{contract.Keep, contract.Summarize, contract.Summarize, contract.Drop}[rng.Intn(4)]
						if res.Plan[i] == contract.Summarize && (i == 0 || res.Plan[i-1] != contract.Summarize) {
							res.Summaries = append(res.Summaries, summary(fmt.Sprintf("S%d", len(res.Summaries)+1)))
						}
					}
					return res, nil
				}},
			})
			if err != nil {
				t.Fatalf("%s %d: %v", storeName, iter, err)
			}
			for round := 0; round < plans; round++ {
				r, err := a.Compact(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				events, res := wait(t, r)
				if !res.Compacted {
					continue // a plan that leaves everything as it is is refused, and the context stays
				}
				applied++
				larptest.AssertConsistent(t, a.Messages())
				a.mu.Lock()
				mem := jsonOf(t, a.messages)
				a.mu.Unlock()
				sc, _ := s.Context()
				if got := jsonOf(t, sc.Messages); got != mem {
					t.Fatalf("%s %d round %d: the session rebuilds another context\nmemory:  %s\nsession: %s\nevents %s", storeName, iter, round, mem, got, types(events))
				}
			}
			a.Close()
		}
	}
	if applied < 200 {
		t.Errorf("only %d compactions were applied", applied)
	}
}

func mustRegistry(t *testing.T) contract.ToolRegistry {
	t.Helper()
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	return reg
}
