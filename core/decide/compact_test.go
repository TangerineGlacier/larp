package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// ruleClassifier answers every compaction question by what the item says: noise is dropped, the
// user's request is kept, anything else is summarized.
type ruleClassifier struct {
	calls atomic.Int32
	err   error
}

func (r *ruleClassifier) Classify(_ context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	r.calls.Add(1)
	if r.err != nil {
		return nil, r.err
	}
	var st struct {
		Items []struct {
			ID    string   `json:"id"`
			Parts []string `json:"messages"`
		} `json:"items"`
	}
	if err := json.Unmarshal(req.State, &st); err != nil {
		return nil, err
	}
	answers := contract.Answers{}
	for _, it := range st.Items {
		text := strings.Join(it.Parts, " ")
		choice := "summarize"
		switch {
		case strings.Contains(text, "NOISE"):
			choice = "drop"
		case strings.HasPrefix(text, "user:"):
			choice = "keep"
		}
		answers[it.ID] = &contract.ChoiceAnswer{Choice: choice, Confidence: 0.95, Probabilities: map[string]float64{choice: 0.95}}
	}
	return &contract.ClassifyResult{Answers: answers, StopReason: contract.ClassifierStop}, nil
}

// compactAgent runs three prompts (the second with a noisy tool result) and compacts by hand, with the
// compact hook in the given mode.
func runCompaction(t *testing.T, mode policy.Mode, cls contract.Classifier) (*agent.Agent, contract.Session, []contract.Event) {
	t.Helper()
	sess := newMemorySession(t)
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookCompact: {Mode: mode, Tiers: []string{"mock"}}}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		Compaction:  compaction.Settings{KeepRecentTokens: 30},
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCallID("n1", "echo", fmt.Sprintf(`{"text":%q}`, bigText(300, "NOISE"))).Build(),
		larptest.Turn().Text("looked at it, nothing there").Build(),
		larptest.Turn().ToolCallID("i1", "echo", fmt.Sprintf(`{"text":%q}`, bigText(300, "IMPORTANT"))).Build(),
		larptest.Turn().Text("found the answer").Build(),
		larptest.Turn().Text("all done").Build(),
	)
	a, err := agent.New(agent.Options{
		Provider: p, Tools: reg, Session: sess, Extensions: []contract.Extension{layer},
		Compaction: &compaction.Settings{KeepRecentTokens: 30},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	for _, prompt := range []string{"look at the noise", "now the important thing", "wrap up"} {
		r, err := a.PromptText(context.Background(), prompt)
		if err != nil {
			t.Fatal(err)
		}
		if res := r.Wait(); res.Reason != contract.EndCompleted {
			t.Fatalf("%q: %+v", prompt, res)
		}
	}
	r, err := a.Compact(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var events []contract.Event
	for e := range r.Events() {
		events = append(events, e)
	}
	if res := r.Wait(); !res.Compacted {
		t.Fatalf("not compacted: %+v", res)
	}
	return a, sess, events
}

func hasText(msgs contract.Messages, text string) bool {
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.ToolResultMessage:
			if strings.Contains(m.Content.Text(), text) {
				return true
			}
		case *contract.CompactionSummaryMessage:
			if strings.Contains(m.Summary, text) {
				return true
			}
		}
	}
	return false
}

func compactionEntry(s contract.Session) *contract.CompactionEntry {
	for _, e := range s.Entries() {
		if c, ok := e.(*contract.CompactionEntry); ok {
			return c
		}
	}
	return nil
}

// CORE-111: with the hook on, the plan is the decision model's: the noisy result is dropped, the user's
// requests are kept word for word, the rest is summarized, and the session records the compactor and
// the decision.
func TestCompactHookOn(t *testing.T) {
	cls := &ruleClassifier{}
	a, sess, events := runCompaction(t, policy.ModeOn, cls)
	msgs := a.Messages()
	if hasText(msgs, "NOISE") {
		t.Error("the noisy tool result is still in the context")
	}
	if !hasText(msgs, "IMPORTANT") && !hasText(msgs, "Earlier conversation compacted") {
		t.Errorf("nothing of the important result is left: %d messages", len(msgs))
	}
	var users []string
	for _, m := range msgs {
		if u, ok := m.(*contract.UserMessage); ok {
			users = append(users, u.Content.Text())
		}
	}
	if !strings.Contains(strings.Join(users, "|"), "look at the noise") || !strings.Contains(strings.Join(users, "|"), "now the important thing") {
		t.Errorf("the user's requests were not kept: %q", users)
	}
	// The plan keeps the first message, so there is no leading cut and no compaction entry; every
	// other change is a context edit (pi's own entry): the dropped messages are left out (a nil
	// replacement) and a summarized run becomes one summary.
	var dropped, replaced int
	for _, e := range sess.Entries() {
		switch e := e.(type) {
		case *contract.CompactionEntry:
			t.Errorf("unexpected compaction entry %+v", e)
		case *contract.ContextEditEntry:
			if e.Replacement == nil {
				dropped++
			} else {
				replaced++
			}
		}
	}
	if dropped == 0 || replaced == 0 {
		t.Errorf("%d dropped and %d replaced entries", dropped, replaced)
	}
	if cls.calls.Load() != 1 {
		t.Errorf("%d classifier calls", cls.calls.Load())
	}
	recs := decisions(t, sess)
	if len(recs) != 1 || recs[0].Hook != "compact" || recs[0].Action != "plan" || !recs[0].Acted || recs[0].Classification == nil {
		t.Fatalf("decisions %+v", recs)
	}
	var detail compactDetail
	if err := json.Unmarshal(recs[0].Detail, &detail); err != nil || detail.Decision == nil || detail.Default != nil ||
		!strings.Contains(detail.Decision.Plan, "d") || detail.Decision.Drop == 0 || len(detail.Decision.Units) == 0 {
		t.Errorf("detail %s: %v", recs[0].Detail, err)
	}
	for _, e := range events {
		if ev, ok := e.(*contract.ErrorEvent); ok {
			t.Errorf("error event %+v", ev)
		}
	}
}

// With the hook in shadow mode the agent's compactor does the compaction as before, and the record has
// both plans.
func TestCompactHookShadow(t *testing.T) {
	cls := &ruleClassifier{}
	a, sess, _ := runCompaction(t, policy.ModeShadow, cls)
	msgs := a.Messages()
	if !hasText(msgs, "Earlier conversation compacted") {
		t.Errorf("the digest did not compact: %d messages", len(msgs))
	}
	if c := compactionEntry(sess); c == nil || c.Compactor != "digest" {
		t.Errorf("compaction entry %+v", c)
	}
	recs := decisions(t, sess)
	if len(recs) != 1 || recs[0].Action != "plan" || recs[0].Acted || !strings.HasPrefix(recs[0].Reason, "shadow: ") ||
		!strings.Contains(recs[0].Reason, "the digest compactor did") {
		t.Fatalf("decisions %+v", recs)
	}
	var detail compactDetail
	if err := json.Unmarshal(recs[0].Detail, &detail); err != nil || detail.Decision == nil || detail.Default == nil ||
		len(detail.Decision.Plan) != len(detail.Default.Plan) || detail.Default.Compactor != "digest" || detail.Decision.Drop == 0 || detail.Default.Drop != 0 {
		t.Errorf("detail %s: %v", recs[0].Detail, err)
	}
}

// A classifier that is down changes nothing about the compaction: the agent's compactor does it, a
// warning says why, and the record is a fallback.
func TestCompactHookClassifierDown(t *testing.T) {
	for _, mode := range []policy.Mode{policy.ModeOn, policy.ModeShadow} {
		t.Run(string(mode), func(t *testing.T) {
			a, sess, events := runCompaction(t, mode, &ruleClassifier{err: errors.New("backend down")})
			if !hasText(a.Messages(), "Earlier conversation compacted") {
				t.Error("the compaction did not happen")
			}
			if mode == policy.ModeOn {
				warned := false
				for _, e := range events {
					if ev, ok := e.(*contract.ErrorEvent); ok && ev.Code == "compaction_fallback" && strings.Contains(ev.Message, "backend down") {
						warned = true
					}
				}
				if !warned {
					t.Error("no fallback warning")
				}
				recs := decisions(t, sess)
				if len(recs) != 1 || recs[0].Action != "fallback" || recs[0].Acted || !strings.Contains(recs[0].Error, "backend down") {
					t.Errorf("decisions %+v", recs)
				}
			}
		})
	}
}

// The thresholds are the policy's: a drop needs a confidence at least ThresholdDrop.
func TestCompactHookThresholds(t *testing.T) {
	h := &compactHook{d: Deps{Policy: policy.HookPolicy{Thresholds: map[string]float64{ThresholdDrop: 0.99, ThresholdSummarize: 0.2}}}}
	dec := h.decision()
	if dec.DropAt != 0.99 || dec.SummarizeAt != 0.2 {
		t.Errorf("thresholds %v %v", dec.DropAt, dec.SummarizeAt)
	}
	if (&compactHook{}).decision().DropAt != 0 { // 0 means the compactor's default
		t.Error("an unset threshold is not left to the default")
	}
}

// cancellingClassifier cancels the compaction's context while it is being asked, as a user abort
// during a compaction does.
type cancellingClassifier struct{ cancel context.CancelFunc }

func (c cancellingClassifier) Classify(ctx context.Context, _ *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	c.cancel()
	return nil, ctx.Err()
}

// A compaction cancelled while the classifier is asked is recorded as aborted, in either mode, and
// recording it does not panic (it used to dereference a missing plan).
func TestCompactHookAborted(t *testing.T) {
	var msgs contract.Messages
	for range 6 {
		msgs = append(msgs,
			&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "a request that is long enough"}}},
			&contract.AssistantMessage{Content: contract.Blocks{&contract.TextBlock{Text: "a reply that is long enough"}}})
	}
	in := contract.CompactionInput{Messages: msgs, EstimatedTokens: 1000}
	for _, mode := range []policy.Mode{policy.ModeOn, policy.ModeShadow} {
		t.Run(string(mode), func(t *testing.T) {
			sess := newMemorySession(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h := &compactHook{d: Deps{
				Hook: policy.HookCompact, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}},
				Classifier: cancellingClassifier{cancel}, Log: decisionlog.New(sess),
				Compaction: compaction.Settings{KeepRecentTokens: 1},
				Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			}}
			prep := &contract.CompactionPrep{Compactor: &compaction.Digest{KeepRecentTokens: 1}}
			if err := h.prepare(ctx, prep); err != nil {
				t.Fatal(err)
			}
			// In shadow mode the digest compacts first; the cancel cuts the shadow decision short.
			_, _ = prep.Compactor.Compact(ctx, in)
			ds := decisions(t, sess)
			if len(ds) != 1 {
				t.Fatalf("%d decision records, want 1", len(ds))
			}
			if r := ds[0].Record; r.Action != "aborted" || r.Acted {
				t.Errorf("record: action %q, acted %v; want aborted, not acted", r.Action, r.Acted)
			}
		})
	}
}
