package compaction_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// padded is a text of about n tokens that starts with tag.
func padded(tag string, n int) string { return tag + " " + strings.Repeat("w", n*4) }

func toolUse(id, text string) *contract.AssistantMessage {
	return &contract.AssistantMessage{StopReason: contract.StopToolUse, Content: contract.Blocks{
		&contract.TextBlock{Text: text}, &contract.ToolCallBlock{ID: id, Name: "read", Args: []byte(`{"path":"` + id + `.go"}`)},
	}}
}

func output(id, text string) *contract.ToolResultMessage {
	return &contract.ToolResultMessage{ToolCallID: id, ToolName: "read", Content: contract.Blocks{&contract.TextBlock{Text: text}}}
}

// conversation returns a conversation whose units, asked about as m1 to m7, are:
//
//	m1 user task (0)       m2 call c1 and its result (1, 2)   m3 assistant text (3)   m4 user (4)
//	m5 call c2 and result (5, 6)   m6 assistant text (7)   m7 call c3 and result (8, 9)
//
// and message 10, a last user message, is the recent tail.
func conversation() contract.Messages {
	return contract.Messages{
		user(padded("task", 60)),
		toolUse("c1", padded("reading", 60)), output("c1", padded("c1 output", 200)),
		asst(padded("thinking", 60)),
		user(padded("more", 60)),
		toolUse("c2", padded("reading", 60)), output("c2", padded("c2 output", 200)),
		asst(padded("noting", 60)),
		toolUse("c3", padded("reading", 60)), output("c3", padded("c3 output", 200)),
		user("now"),
	}
}

func inputFor(msgs contract.Messages) contract.CompactionInput {
	return contract.CompactionInput{Messages: msgs, EstimatedTokens: compaction.MessagesTokens(msgs), Reason: contract.CompactManual}
}

// choices scripts one answer for each of m1 to m7.
func choices(answers ...any) *larptest.MockClassifier {
	m := larptest.NewMockClassifier()
	for i := 0; i < len(answers); i += 2 {
		m.Choice(fmt.Sprintf("m%d", i/2+1), string(answers[i].(contract.Disposition)), answers[i+1].(float64))
	}
	return m
}

func newDecision(cls contract.Classifier) *compaction.Decision {
	return &compaction.Decision{Classifier: cls, KeepRecentTokens: 1}
}

// CORE-111: the plan follows the answers, by confidence; a tool call and its results share a
// disposition; the user's messages are never dropped; summaries are one per run of summarized
// messages; and the engine accepts the plan.
func TestDecisionPlanFollowsTheAnswers(t *testing.T) {
	msgs := conversation()
	cls := choices(K, 0.9, S, 0.7, D, 0.95, D, 0.95, D, 0.6, S, 0.3, K, 0.9)
	var trace *compaction.DecisionTrace
	d := newDecision(cls)
	d.Observe = func(tr *compaction.DecisionTrace) { trace = tr }
	res, err := d.Compact(context.Background(), inputFor(msgs))
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	// m1 keep; m2 (1,2) summarize; m3 (3) drop; m4 (4) a user message: dropped at 0.95 would be
	// summarized; m5 (5,6) drop at 0.6, below the drop confidence, is summarized; m6 (7) summarize at
	// 0.3, below the summarize confidence, is kept; m7 (8,9) keep; 10 is the tail.
	want := []contract.Disposition{K, S, S, D, S, S, S, K, K, K, K}
	if fmt.Sprint(res.Plan) != fmt.Sprint(want) {
		t.Errorf("plan %v, want %v", res.Plan, want)
	}
	if len(res.Summaries) != 2 || res.Summaries[0].Summary == "" || res.Summaries[1].Summary == "" {
		t.Errorf("%d summaries", len(res.Summaries))
	}
	if _, err := compaction.Resolve(msgs, res); err != nil {
		t.Errorf("the engine rejects the plan: %v", err)
	}
	if cls.Calls() != 1 || len(cls.Requests()[0].Questions) != 7 {
		t.Fatalf("%d calls", cls.Calls())
	}
	if st := string(cls.Requests()[0].State); !strings.Contains(st, `"userTask":"task `) || !strings.Contains(st, "calls read") || !strings.Contains(st, "c1 output") {
		t.Errorf("state %.300s", st)
	}
	if trace == nil || trace.Fallback != "" || trace.Calls != 1 || len(trace.Units) != 7 || trace.Classification == nil ||
		len(trace.Classification.Answers) != 7 || trace.TokensAfter >= trace.TokensBefore {
		t.Fatalf("trace %+v", trace)
	}
	if u := trace.Units[3]; u.ID != "m4" || u.Choice != "drop" || u.Disposition != S || !u.Asked {
		t.Errorf("unit m4 %+v", u)
	}
	if c := trace.Counts(); c[K] != 5 || c[S] != 5 || c[D] != 1 {
		t.Errorf("counts %v", c)
	}
}

// A pinned message is kept and not even asked about.
func TestDecisionKeepsPinnedWithoutAsking(t *testing.T) {
	msgs := conversation()
	msgs[4].(*contract.UserMessage).Pinned = true
	cls := larptest.NewMockClassifier() // no answer for m4: asking about it would fail the call
	for _, id := range []string{"m1", "m2", "m3", "m5", "m6", "m7"} {
		cls.Choice(id, "drop", 0.95)
	}
	res, err := newDecision(cls).Compact(context.Background(), inputFor(msgs))
	if err != nil || res == nil || res.Warning != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Plan[4] != K || res.Plan[3] != D {
		t.Errorf("plan %v", res.Plan)
	}
}

// One call judges ChunkSize units and a compaction makes at most MaxChunks calls; the oldest units
// beyond that are summarized without asking.
func TestDecisionChunksAndCaps(t *testing.T) {
	cls := larptest.NewMockClassifier()
	for _, id := range []string{"m4", "m5", "m6", "m7"} {
		cls.Choice(id, "keep", 0.9)
	}
	var trace *compaction.DecisionTrace
	d := newDecision(cls)
	d.ChunkSize, d.MaxChunks = 2, 2
	d.Observe = func(tr *compaction.DecisionTrace) { trace = tr }
	res, err := d.Compact(context.Background(), inputFor(conversation()))
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	if cls.Calls() != 2 || trace.Calls != 2 {
		t.Errorf("%d calls, want 2", cls.Calls())
	}
	for i, u := range trace.Units {
		if asked := i >= 3; u.Asked != asked || (!asked && u.Disposition != S) || (asked && u.Disposition != K) {
			t.Errorf("unit %s: %+v", u.ID, u)
		}
	}
	// m1 to m3 (messages 0 to 3) are summarized together, the rest kept.
	if res.Plan[0] != S || res.Plan[3] != S || res.Plan[4] != K || len(res.Summaries) != 1 {
		t.Errorf("plan %v, %d summaries", res.Plan, len(res.Summaries))
	}
}

// What the classifier cannot do, the fallback compactor does, with a warning, and the trace says why.
func TestDecisionFallsBack(t *testing.T) {
	cases := map[string]struct {
		cls    contract.Classifier
		tune   func(*contract.CompactionInput)
		reason string
	}{
		"classifier down":   {larptest.NewMockClassifier().WithError(errors.New("backend down")), nil, "backend down"},
		"keeps everything":  {choices(K, 0.9, K, 0.9, K, 0.9, K, 0.9, K, 0.9, K, 0.9, K, 0.9), nil, "kept every message"},
		"nothing confident": {choices(D, 0.2, D, 0.2, D, 0.2, D, 0.2, D, 0.2, D, 0.2, D, 0.2), nil, "kept every message"},
		"frees too little": {
			choices(K, 0.9, K, 0.9, K, 0.9, K, 0.9, K, 0.9, S, 0.9, K, 0.9),
			func(in *contract.CompactionInput) { in.Reason, in.TargetTokens = contract.CompactThreshold, 100 }, "frees too little",
		},
		"unanswered": {larptest.NewMockClassifier().Choice("m1", "keep", 0.9), nil, "no scripted answer"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var trace *compaction.DecisionTrace
			d := newDecision(c.cls)
			d.Observe = func(tr *compaction.DecisionTrace) { trace = tr }
			in := inputFor(conversation())
			if c.tune != nil {
				c.tune(&in)
			}
			res, err := d.Compact(context.Background(), in)
			if err != nil || res == nil {
				t.Fatalf("%v %v", res, err)
			}
			if !strings.Contains(res.Warning, "fell back to the digest") || !strings.Contains(res.Warning, c.reason) {
				t.Errorf("warning %q", res.Warning)
			}
			if trace == nil || !strings.Contains(trace.Fallback, c.reason) {
				t.Errorf("trace fallback %+v", trace)
			}
			// The digest's plan: everything before the tail is summarized.
			if res.Plan[0] != S || res.Plan[len(res.Plan)-1] != K {
				t.Errorf("plan %v", res.Plan)
			}
			if _, err := compaction.Resolve(conversation(), res); err != nil {
				t.Errorf("the engine rejects the fallback: %v", err)
			}
		})
	}
	// With no classifier at all.
	res, err := (&compaction.Decision{KeepRecentTokens: 1}).Compact(context.Background(), inputFor(conversation()))
	if err != nil || res == nil || !strings.Contains(res.Warning, "no classifier") {
		t.Errorf("no classifier: %+v %v", res, err)
	}
}

// fakeSummarizer writes a summary of a run without a model.
type fakeSummarizer struct {
	calls atomic.Int32
	fail  int32 // the call number that fails, 0 for none
}

func (f *fakeSummarizer) SummarizeRun(_ context.Context, _ contract.CompactionInput, run contract.Messages) (string, *contract.Usage, error) {
	n := f.calls.Add(1)
	u := &contract.Usage{InputTokens: 100, OutputTokens: 10}
	if n == f.fail {
		return "", u, errors.New("model overloaded")
	}
	return fmt.Sprintf("MODEL SUMMARY of %d messages", len(run)), u, nil
}

// The summaries of the summarized runs come from the summarizer, one call each, and its usage is
// reported; a failing call falls back to the digest's text for that run only; runs beyond
// MaxSummaryRuns get the digest's text without a call.
func TestDecisionSummarizer(t *testing.T) {
	ans := func() *larptest.MockClassifier {
		return choices(K, 0.9, S, 0.9, D, 0.9, D, 0.9, S, 0.9, K, 0.9, K, 0.9)
	}
	// Plan: K | S S | D | D→S (user) S S | K K K K: two runs, (1,2) and (4,5,6).
	f := &fakeSummarizer{}
	d := newDecision(ans())
	d.Summarizer = f
	res, err := d.Compact(context.Background(), inputFor(conversation()))
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	if len(res.Summaries) != 2 || res.Summaries[0].Summary != "MODEL SUMMARY of 2 messages" || res.Summaries[1].Summary != "MODEL SUMMARY of 3 messages" {
		t.Errorf("summaries %q", []string{res.Summaries[0].Summary, res.Summaries[1].Summary})
	}
	if res.Usage == nil || res.Usage.InputTokens != 200 || res.Usage.OutputTokens != 20 || res.Warning != "" {
		t.Errorf("usage %+v, warning %q", res.Usage, res.Warning)
	}

	f = &fakeSummarizer{fail: 2}
	d = newDecision(ans())
	d.Summarizer = f
	res, _ = d.Compact(context.Background(), inputFor(conversation()))
	if res.Summaries[0].Summary != "MODEL SUMMARY of 2 messages" || !strings.Contains(res.Summaries[1].Summary, "Earlier conversation compacted") ||
		!strings.Contains(res.Warning, "model overloaded") || res.Usage.InputTokens != 200 {
		t.Errorf("failing second summary: %q, warning %q", res.Summaries[1].Summary, res.Warning)
	}

	f = &fakeSummarizer{}
	d = newDecision(ans())
	d.Summarizer, d.MaxSummaryRuns = f, 1
	res, _ = d.Compact(context.Background(), inputFor(conversation()))
	if f.calls.Load() != 1 || !strings.Contains(res.Summaries[1].Summary, "Earlier conversation compacted") {
		t.Errorf("%d summarizer calls; second summary %q", f.calls.Load(), res.Summaries[1].Summary)
	}
}

// Nothing old enough is no compaction, a cancelled context is an abort, and the summaries made for a
// plan the engine then rejects are not lost: the usage stays.
func TestDecisionEdges(t *testing.T) {
	short := contract.Messages{user("hi"), asst("hello")}
	roomy := &compaction.Decision{Classifier: larptest.NewMockClassifier()} // keeps the last 20k tokens, all of it
	if res, err := roomy.Compact(context.Background(), inputFor(short)); res != nil || err != nil {
		t.Errorf("short conversation: %v %v", res, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newDecision(choices(K, 0.9)).Compact(ctx, inputFor(conversation())); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	// A summary paid for, then a plan that frees too little: the fallback result carries the usage.
	f := &fakeSummarizer{}
	d := newDecision(choices(K, 0.9, K, 0.9, K, 0.9, K, 0.9, K, 0.9, S, 0.9, K, 0.9))
	d.Summarizer = f
	in := inputFor(conversation())
	in.Reason, in.TargetTokens = contract.CompactThreshold, 100
	res, err := d.Compact(context.Background(), in)
	if err != nil || res == nil || res.Usage == nil || res.Usage.InputTokens != 100 {
		t.Errorf("paid usage lost: %+v %v", res, err)
	}
}

// SummarizeRun is what Summary.Compact does for its prefix: no provider is an error the caller falls
// back from.
func TestSummarizeRunWithoutProvider(t *testing.T) {
	_, _, err := (&compaction.Summary{}).SummarizeRun(context.Background(), contract.CompactionInput{}, conversation())
	if err == nil || !strings.Contains(err.Error(), "no provider") {
		t.Errorf("%v", err)
	}
}
