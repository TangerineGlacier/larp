package compaction_test

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
)

const (
	K = contract.Keep
	S = contract.Summarize
	D = contract.Drop
)

func sum(text string) *contract.CompactionSummaryMessage {
	return &contract.CompactionSummaryMessage{Summary: text, TokensBefore: 100}
}

func asst(text string, calls ...string) *contract.AssistantMessage {
	m := &contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: text}}, StopReason: contract.StopEndTurn}
	for _, id := range calls {
		m.Content = append(m.Content, &contract.ToolCallBlock{ID: id, Name: "echo", Args: []byte(`{}`)})
		m.StopReason = contract.StopToolUse
	}
	return m
}

func result(id string) *contract.ToolResultMessage {
	return &contract.ToolResultMessage{ToolCallID: id, ToolName: "echo", Content: contract.Blocks{&contract.TextBlock{Text: "r" + id}}}
}

// transcript: 0 user, 1 assistant(call c1,c2), 2 result c1, 3 result c2, 4 assistant, 5 user, 6 assistant(call c3), 7 result c3.
func transcript() contract.Messages {
	return contract.Messages{
		user("task"), asst("a", "c1", "c2"), result("c1"), result("c2"), asst("b"), user("more"), asst("c", "c3"), result("c3"),
	}
}

func resultOf(plan []contract.Disposition, texts ...string) *contract.CompactionResult {
	var ss []*contract.CompactionSummaryMessage
	for _, t := range texts {
		ss = append(ss, sum(t))
	}
	return &contract.CompactionResult{Plan: plan, Summaries: ss}
}

func TestResolveAcceptsAPlanAsItIs(t *testing.T) {
	msgs := transcript()
	plan := []contract.Disposition{S, S, S, S, D, K, K, K}
	got, err := compaction.Resolve(msgs, resultOf(plan, "early work"))
	if err != nil || got.Repaired || !slices.Equal(got.Plan, plan) || len(got.Runs) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if r := got.Runs[0]; r.Start != 0 || r.End != 4 || r.Summary.Summary != "early work" {
		t.Errorf("run %+v", r)
	}
	if got.First() != 5 {
		t.Errorf("first kept %d", got.First())
	}
	// Two runs, a drop between them, and a kept message in the middle.
	plan = []contract.Disposition{K, S, S, S, D, S, K, K}
	got, err = compaction.Resolve(msgs, resultOf(plan, "one", "two"))
	if err != nil || got.Repaired || len(got.Runs) != 2 || got.Runs[1].Start != 5 || got.Runs[1].Summary.Summary != "two" || got.First() != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestResolveRepairsByKeepingMore(t *testing.T) {
	msgs := transcript()
	// A tool call and its results share a disposition (the least destructive), and the last message group is kept.
	plan := []contract.Disposition{S, S, D, D, S, S, S, S}
	got, err := compaction.Resolve(msgs, resultOf(plan, "early", "later"))
	if err != nil || !got.Repaired {
		t.Fatalf("%+v %v", got, err)
	}
	want := []contract.Disposition{S, S, S, S, S, S, K, K}
	if !slices.Equal(got.Plan, want) {
		t.Errorf("plan %v, want %v", got.Plan, want)
	}
	if len(got.Runs) != 1 || got.Runs[0].End != 6 || got.Runs[0].Summary.Summary != "early\n\nlater" {
		t.Errorf("runs %+v", got.Runs)
	}

	// A result kept pulls its call (and the sibling result) back.
	plan = []contract.Disposition{S, S, K, S, S, S, K, K}
	got, _ = compaction.Resolve(msgs, resultOf(plan, "x", "y"))
	if want := []contract.Disposition{S, K, K, K, S, S, K, K}; !slices.Equal(got.Plan, want) {
		t.Errorf("plan %v, want %v", got.Plan, want)
	}

	// Pinned messages are kept (with their tool group).
	pinned := transcript()
	pinned[2].(*contract.ToolResultMessage).Pinned = true
	pinned[0].(*contract.UserMessage).Pinned = true
	got, _ = compaction.Resolve(pinned, resultOf([]contract.Disposition{S, S, S, S, S, S, K, K}, "x"))
	if want := []contract.Disposition{K, K, K, K, S, S, K, K}; !slices.Equal(got.Plan, want) {
		t.Errorf("plan %v, want %v", got.Plan, want)
	}
}

func TestResolveSplitAndMergedRuns(t *testing.T) {
	msgs := transcript()
	// A kept message in the middle of a run splits it: the first part keeps the summary, the
	// rest of the run is kept instead of getting no text.
	msgs[4].(*contract.AssistantMessage).Pinned = true
	got, err := compaction.Resolve(msgs, resultOf([]contract.Disposition{S, S, S, S, S, S, K, K}, "one run"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []contract.Disposition{S, S, S, S, K, K, K, K}; !slices.Equal(got.Plan, want) || len(got.Runs) != 1 {
		t.Errorf("split: plan %v runs %+v", got.Plan, got.Runs)
	}
	// Two submitted runs that a repair joins share one summary, in order.
	msgs = transcript()
	got, err = compaction.Resolve(msgs, resultOf([]contract.Disposition{S, S, D, S, K, K, K, K}, "first", "second"))
	if err != nil || len(got.Runs) != 1 || got.Runs[0].Summary.Summary != "first\n\nsecond" || got.Runs[0].End != 4 {
		t.Fatalf("merge: %+v %v", got, err)
	}
	// A run that is kept away entirely loses its summary.
	got, err = compaction.Resolve(msgs, resultOf([]contract.Disposition{K, S, K, K, S, K, K, K}, "kept away", "stays"))
	if err != nil || len(got.Runs) != 1 || got.Runs[0].Summary.Summary != "stays" {
		t.Fatalf("lost run: %+v %v", got, err)
	}
}

func TestResolveOldSummaryNeedsALeadingSummary(t *testing.T) {
	msgs := append(contract.Messages{sum("older")}, transcript()...)
	// Dropped with nothing summarized before the first kept message: it cannot be dropped.
	got, err := compaction.Resolve(msgs, resultOf([]contract.Disposition{D, D, D, D, D, D, K, K, K}))
	if err != nil || got.Plan[0] != K || got.Plan[1] != D || got.First() != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	// Summarized with the rest of the leading region, it goes.
	got, err = compaction.Resolve(msgs, resultOf([]contract.Disposition{D, S, S, S, S, D, K, K, K}, "everything so far"))
	if err != nil || got.Plan[0] != D || got.First() != 6 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestResolveRejectsInvalidPlans(t *testing.T) {
	msgs := transcript()
	ok := []contract.Disposition{S, S, S, S, S, K, K, K}
	cases := map[string]struct {
		res  *contract.CompactionResult
		want string
	}{
		"nil":             {nil, "no plan"},
		"short plan":      {resultOf(ok[:4], "x"), "4 dispositions for 8 messages"},
		"unknown":         {resultOf([]contract.Disposition{S, S, S, S, S, K, K, "burn"}, "x"), `unknown disposition "burn"`},
		"too few texts":   {resultOf(ok), "1 summarized runs but 0 summaries"},
		"too many texts":  {resultOf(ok, "a", "b"), "1 summarized runs but 2 summaries"},
		"empty text":      {resultOf(ok, " \n"), "summary 0 is empty"},
		"nil summary":     {&contract.CompactionResult{Plan: ok, Summaries: []*contract.CompactionSummaryMessage{nil}}, "summary 0 is empty"},
		"nothing changes": {resultOf([]contract.Disposition{K, K, K, K, K, K, K, K}), "leaves every message"},
		"only the tail":   {resultOf([]contract.Disposition{K, K, K, K, K, K, S, S}, "x"), "leaves every message"}, // repaired to keep
	}
	for name, c := range cases {
		if _, err := compaction.Resolve(msgs, c.res); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := compaction.Resolve(nil, resultOf(nil)); err == nil {
		t.Error("an empty conversation was accepted")
	}
}

// randomTranscript builds a conversation of users, assistants with and without tool calls, their
// results, and sometimes an earlier summary at the start.
func randomTranscript(rng *rand.Rand) contract.Messages {
	var msgs contract.Messages
	if rng.Intn(4) == 0 {
		msgs = append(msgs, sum("earlier"))
	}
	call := 0
	for turns := 1 + rng.Intn(8); turns > 0; turns-- {
		if rng.Intn(3) == 0 || len(msgs) == 0 {
			msgs = append(msgs, user(fmt.Sprintf("request %d", len(msgs))))
		}
		var ids []string
		for n := rng.Intn(4); n > 0; n-- {
			call++
			ids = append(ids, fmt.Sprintf("c%d", call))
		}
		msgs = append(msgs, asst("work", ids...))
		for _, id := range ids {
			msgs = append(msgs, result(id))
		}
	}
	for _, m := range msgs {
		if rng.Intn(8) == 0 {
			switch m := m.(type) {
			case *contract.UserMessage:
				m.Pinned = true
			case *contract.AssistantMessage:
				m.Pinned = true
			case *contract.ToolResultMessage:
				m.Pinned = true
			}
		}
	}
	return msgs
}

func randomPlan(rng *rand.Rand, n int) *contract.CompactionResult {
	plan := make([]contract.Disposition, n)
	runs := 0
	for i := range plan {
		plan[i] = []contract.Disposition{K, S, S, D}[rng.Intn(4)]
		if plan[i] == S && (i == 0 || plan[i-1] != S) {
			runs++
		}
	}
	res := &contract.CompactionResult{Plan: plan}
	for k := 0; k < runs; k++ {
		res.Summaries = append(res.Summaries, sum(fmt.Sprintf("summary %d", k)))
	}
	return res
}

func rank(d contract.Disposition) int {
	return map[contract.Disposition]int{D: 0, S: 1, K: 2}[d]
}

// Whatever plan a compactor returns, a resolved plan satisfies the engine's rules, only keeps more
// than was asked, and resolving it again changes nothing.
func TestResolveProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(70))
	resolved, rejected := 0, 0
	for iter := 0; iter < 5000; iter++ {
		msgs := randomTranscript(rng)
		res := randomPlan(rng, len(msgs))
		got, err := compaction.Resolve(msgs, res)
		if err != nil {
			rejected++
			if !strings.Contains(err.Error(), "leaves every message") {
				t.Fatalf("iteration %d: a well-formed plan was rejected: %v", iter, err)
			}
			continue
		}
		resolved++
		plan := got.Plan
		ctx := func() string { return fmt.Sprintf("iteration %d\nplan %v\ngot  %v", iter, res.Plan, plan) }
		if len(plan) != len(msgs) {
			t.Fatalf("%s\nlength", ctx())
		}
		// Only ever keeps more (or turns a drop into a summary through a tool group).
		for i := range plan {
			if rank(plan[i]) < rank(res.Plan[i]) {
				t.Fatalf("%s\nmessage %d was made more destructive", ctx(), i)
			}
		}
		// Pinned messages and the last message are kept.
		for i, m := range msgs {
			if contract.IsPinned(m) && plan[i] != K {
				t.Fatalf("%s\npinned message %d not kept", ctx(), i)
			}
		}
		if plan[len(plan)-1] != K {
			t.Fatalf("%s\nthe last message is not kept", ctx())
		}
		// A tool call and its results share one disposition.
		for i, m := range msgs {
			am, ok := m.(*contract.AssistantMessage)
			if !ok {
				continue
			}
			for _, c := range am.ToolCalls() {
				for j := i + 1; j < len(msgs); j++ {
					if tr, ok := msgs[j].(*contract.ToolResultMessage); ok && tr.ToolCallID == c.ID && plan[j] != plan[i] {
						t.Fatalf("%s\ncall at %d and result at %d differ", ctx(), i, j)
					}
				}
			}
		}
		// The runs are exactly the maximal runs of Summarize, each with text, in order.
		var want [][2]int
		for i := 0; i < len(plan); {
			if plan[i] != S {
				i++
				continue
			}
			j := i
			for j < len(plan) && plan[j] == S {
				j++
			}
			want = append(want, [2]int{i, j})
			i = j
		}
		if len(want) != len(got.Runs) {
			t.Fatalf("%s\nruns %v vs %+v", ctx(), want, got.Runs)
		}
		var again []*contract.CompactionSummaryMessage
		for k, r := range got.Runs {
			if r.Start != want[k][0] || r.End != want[k][1] || strings.TrimSpace(r.Summary.Summary) == "" {
				t.Fatalf("%s\nrun %d is %+v, want %v with text", ctx(), k, r, want[k])
			}
			again = append(again, r.Summary)
		}
		// A leading old summary is only dropped together with a summary.
		if _, old := msgs[0].(*contract.CompactionSummaryMessage); old && plan[0] == D {
			hasSummary := false
			for _, d := range plan {
				if d == K {
					break
				}
				hasSummary = hasSummary || d == S
			}
			if !hasSummary {
				t.Fatalf("%s\nthe old summary was dropped without a leading summary", ctx())
			}
		}
		// Idempotent.
		second, err := compaction.Resolve(msgs, &contract.CompactionResult{Plan: plan, Summaries: again})
		if err != nil || second.Repaired || !slices.Equal(second.Plan, plan) {
			t.Fatalf("%s\nresolving again: %+v %v", ctx(), second, err)
		}
	}
	if resolved < 3000 || rejected == 0 {
		t.Errorf("the generator is off: %d resolved, %d rejected", resolved, rejected)
	}
}

// After a context overflow the last message is the failed assistant message, which is never sent.
// The tail that is kept starts at the last message that is sent: the request that failed.
func TestResolveKeepsTheLastSentMessage(t *testing.T) {
	failed := &contract.AssistantMessage{Content: contract.Blocks{}, StopReason: contract.StopError, ErrorMessage: "prompt is too long"}
	msgs := contract.Messages{user("hello"), asst("first"), user("the real request"), failed}
	got, err := compaction.Resolve(msgs, resultOf([]contract.Disposition{S, S, S, K}, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []contract.Disposition{S, S, K, K}; !slices.Equal(got.Plan, want) {
		t.Errorf("plan %v, want %v", got.Plan, want)
	}
	// With a tool group at the end of what is sent, the whole group is kept.
	msgs = contract.Messages{user("task"), asst("a", "c1"), result("c1"), failed}
	got, err = compaction.Resolve(msgs, resultOf([]contract.Disposition{S, S, S, D}, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []contract.Disposition{S, K, K, K}; !slices.Equal(got.Plan, want) {
		t.Errorf("plan %v, want %v", got.Plan, want)
	}
}
