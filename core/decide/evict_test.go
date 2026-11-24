package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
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

// evictCfg keeps the thresholds small so a short conversation exercises them.
var evictCfg = compaction.EvictionSettings{KeepRecentTurns: 2, EveryTurns: 3, MinItemTokens: 50, MinSavedTokens: 100, MaxItems: 16}

func testEvictor(t *testing.T, mode policy.Mode, cls contract.Classifier, cfg compaction.EvictionSettings, thresholds map[string]float64) (*evictor, contract.Session) {
	t.Helper()
	sess := newMemorySession(t)
	return &evictor{cfg: cfg.Resolved(), d: Deps{
		Hook: policy.HookEvict, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}, Thresholds: thresholds},
		Classifier: cls, Log: decisionlog.New(sess), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}, sess
}

// bigText is about n tokens of output (four bytes to a token).
func bigText(n int, tag string) string { return tag + strings.Repeat("x", n*4) }

// turns builds a conversation: a prompt, then one assistant turn per tool call (call ID cN, tool
// "read" with path file_N), each with a result of tokens[N-1] tokens, then a new prompt, as at the
// start of a run.
func turns(tokens ...int) contract.Messages {
	msgs := contract.Messages{userMsg("fix the bug", contract.OriginPrompt)}
	for i, n := range tokens {
		id := fmt.Sprintf("c%d", i+1)
		msgs = append(msgs,
			&contract.AssistantMessage{ID: fmt.Sprintf("a%d", i+1), StopReason: contract.StopToolUse, Content: contract.Blocks{
				&contract.TextBlock{Text: "reading"},
				&contract.ToolCallBlock{ID: id, Name: "read", Args: json.RawMessage(fmt.Sprintf(`{"path": "file_%d.go"}`, i+1))},
			}},
			&contract.ToolResultMessage{ID: "tr" + id, ToolCallID: id, ToolName: "read", Content: contract.Blocks{&contract.TextBlock{Text: bigText(n, id+":")}}},
		)
	}
	return append(msgs, &contract.AssistantMessage{ID: "last", Content: contract.Blocks{&contract.TextBlock{Text: "done"}}}, userMsg("now the tests", contract.OriginPrompt))
}

func decisions(t *testing.T, s contract.Session) []decisionlog.Decision {
	t.Helper()
	recs, err := decisionlog.Read(s.Entries())
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func edited(st *contract.RequestState) map[string]string {
	out := map[string]string{}
	for _, e := range st.ContextEdits {
		out[e.MessageID] = e.Content.Text()
	}
	return out
}

// CORE-110: one batched call asks about the old tool results, and those the classifier says are
// no longer needed are replaced by a stub that names the tool and its arguments and says how to get
// the content back. The recent turns are left alone.
func TestEvictOldToolOutput(t *testing.T) {
	// 5 tool turns and a final reply: 6 assistant turns, the last 2 recent, so c1 to c4 are the
	// candidates (e1 to e4).
	msgs := turns(400, 400, 400, 400, 400)
	cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.5).Bool("e3", 0.9).Bool("e4", 0.1)
	e, sess := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	st := request("r2", 1, "mid", msgs...)
	if err := e.prepare(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if cls.Calls() != 1 {
		t.Fatalf("%d classifier calls, want one batched call", cls.Calls())
	}
	var asked evictStateJSON
	req := cls.Requests()[0]
	if err := json.Unmarshal(req.State, &asked); err != nil || len(asked.Items) != 4 || len(req.Questions) != 4 {
		t.Fatalf("%d items, %d questions: %v", len(asked.Items), len(req.Questions), err)
	}
	if asked.Items[0].Tool != "read" || !strings.Contains(asked.Items[0].Arguments, "file_1.go") || asked.Request[0] != "now the tests" || asked.Reply != "done" {
		t.Errorf("first item %+v, request %v, reply %q", asked.Items[0], asked.Request, asked.Reply)
	}
	got := edited(st)
	if len(got) != 2 || got["trc2"] != "" || got["trc4"] != "" {
		t.Fatalf("%d edits: want c1 and c3 only", len(got))
	}
	for id, call := range map[string]string{"trc1": "file_1.go", "trc3": "file_3.go"} {
		stub := got[id]
		if !strings.HasPrefix(stub, evictStubPrefix) || !strings.Contains(stub, "read") || !strings.Contains(stub, call) ||
			!strings.Contains(stub, "call read again") || len(stub) > 300 {
			t.Errorf("stub for %s: %q", id, stub)
		}
	}
	recs := decisions(t, sess)
	if len(recs) != 1 || recs[0].Action != "evict" || !recs[0].Acted || !strings.Contains(recs[0].Reason, "evict 2 of 4") {
		t.Errorf("decisions %+v", recs)
	}
}

// In shadow mode the hook asks and logs what it would evict, and evicts nothing.
func TestEvictShadow(t *testing.T) {
	cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.95).Bool("e3", 0.95).Bool("e4", 0.95)
	e, sess := testEvictor(t, policy.ModeShadow, cls, evictCfg, nil)
	st := request("r2", 1, "mid", turns(400, 400, 400, 400, 400)...)
	_ = e.prepare(context.Background(), st)
	if len(st.ContextEdits) != 0 {
		t.Errorf("shadow mode edited %v", edited(st))
	}
	if recs := decisions(t, sess); len(recs) != 1 || recs[0].Action != "evict" || recs[0].Acted {
		t.Errorf("decisions %+v", recs)
	}
}

// The threshold is the policy's: a looser one evicts more.
func TestEvictThreshold(t *testing.T) {
	msgs := turns(400, 400, 400, 400, 400)
	for threshold, want := range map[float64]int{0.5: 3, 0.8: 2, 0.97: 0} {
		cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.6).Bool("e3", 0.9).Bool("e4", 0.1)
		e, _ := testEvictor(t, policy.ModeOn, cls, evictCfg, map[string]float64{ThresholdEvict: threshold})
		st := request("r2", 1, "mid", msgs...)
		_ = e.prepare(context.Background(), st)
		if len(st.ContextEdits) != want {
			t.Errorf("threshold %v: %d edits, want %d", threshold, len(st.ContextEdits), want)
		}
	}
}

// Never in the middle of a run: the prefix up to the last breakpoint is cached, and an edit in it
// would write the whole conversation again on every request.
func TestEvictNeverMidRun(t *testing.T) {
	cls := larptest.NewMockClassifier().Bool("e1", 0.99).Bool("e2", 0.99).Bool("e3", 0.99).Bool("e4", 0.99)
	e, _ := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	msgs := turns(400, 400, 400, 400, 400)
	// Drop the new prompt: the last message is now a tool result, a continuation of a run.
	mid := msgs[:len(msgs)-2]
	st := request("r1", 6, "mid", mid...)
	_ = e.prepare(context.Background(), st)
	if cls.Calls() != 0 || len(st.ContextEdits) != 0 {
		t.Errorf("mid-run: %d calls, edits %v", cls.Calls(), edited(st))
	}
	// A steering message or a follow-up starts a request like a prompt does.
	st = request("r1", 7, "mid", append(contract.Messages(nil), append(mid, userMsg("also", contract.OriginSteer))...)...)
	_ = e.prepare(context.Background(), st)
	if cls.Calls() != 1 {
		t.Errorf("after a steering message: %d calls", cls.Calls())
	}
}

// Evictions are batched: once the classifier was asked, it is not asked again until EveryTurns more
// assistant turns have passed, so the cached prefix moves rarely.
func TestEvictIsBatched(t *testing.T) {
	cls := larptest.NewMockClassifier()
	for i := 1; i <= 8; i++ {
		cls.Bool(fmt.Sprintf("e%d", i), 0.1) // nothing is evicted, but each look is a call
	}
	e, _ := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	ask := func(toolTurns int) {
		sizes := make([]int, toolTurns)
		for i := range sizes {
			sizes[i] = 400
		}
		_ = e.prepare(context.Background(), request("r", 1, "mid", turns(sizes...)...))
	}
	ask(5) // 6 assistant turns: first look
	ask(5) // the same conversation again: too soon
	ask(6) // 7 turns: one more than at the first look
	ask(7) // 8 turns: two more
	if cls.Calls() != 1 {
		t.Fatalf("%d calls after turns 6, 6, 7 and 8, want 1", cls.Calls())
	}
	ask(8) // 9 turns: three more, so it looks again
	if cls.Calls() != 2 {
		t.Errorf("%d calls after turn 9, want 2", cls.Calls())
	}
}

// What is never evicted: pinned results, stubs, results with no ID, small ones, the latest tool
// group (even when the conversation is short) and anything in the recent turns.
func TestEvictNeverTouches(t *testing.T) {
	msgs := turns(400, 400, 400, 400, 400)
	tr := func(id string) *contract.ToolResultMessage {
		return msgs[indexOfResult(msgs, id)].(*contract.ToolResultMessage)
	}
	tr("c1").Pinned = true
	tr("c2").Content = contract.Blocks{&contract.TextBlock{Text: evictStubPrefix + " to save context: read {} (about 300 tokens)]"}}
	tr("c3").ID, tr("c3").Content = "", contract.Blocks{&contract.TextBlock{Text: bigText(400, "c3:")}}
	tr("c4").Content = contract.Blocks{&contract.TextBlock{Text: "short"}}
	// c5 and the final reply are the last two turns: recent. Only c1 to c4 are old, and none may go.
	cls := larptest.NewMockClassifier()
	e, _ := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	st := request("r2", 1, "mid", msgs...)
	_ = e.prepare(context.Background(), st)
	if cls.Calls() != 0 || len(st.ContextEdits) != 0 {
		t.Errorf("%d calls, %d edits", cls.Calls(), len(st.ContextEdits))
	}

	// The latest tool group is out whatever the window: with one recent turn (the final reply) the
	// results of c3, the last assistant message that called a tool, are older than it and still not
	// candidates.
	e, _ = testEvictor(t, policy.ModeOn, larptest.NewMockClassifier(), compaction.EvictionSettings{KeepRecentTurns: 1, EveryTurns: 1, MinItemTokens: 50, MinSavedTokens: 100}, nil)
	conv := turns(400, 400, 400)
	cands, _ := e.candidates(conv[:len(conv)-1])
	if len(cands) != 2 || cands[0].msg.ToolCallID != "c1" || cands[1].msg.ToolCallID != "c2" {
		t.Errorf("candidates %d: want c1 and c2, not the latest tool group", len(cands))
	}
}

func indexOfResult(msgs contract.Messages, callID string) int {
	for i, m := range msgs {
		if tr, ok := m.(*contract.ToolResultMessage); ok && tr.ToolCallID == callID {
			return i
		}
	}
	return -1
}

// A batch that saves too little is not worth writing the cache again, and nothing is asked when the
// old output is small to begin with.
func TestEvictNeedsEnoughToSave(t *testing.T) {
	cfg := evictCfg
	cfg.MinSavedTokens = 1000
	// Three old results of 400 tokens: 1200 tokens, enough to ask. Only one is judged evictable.
	cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.1).Bool("e3", 0.1)
	e, sess := testEvictor(t, policy.ModeOn, cls, cfg, nil)
	st := request("r2", 1, "mid", turns(400, 400, 400, 400, 400)...)
	_ = e.prepare(context.Background(), st)
	if len(st.ContextEdits) != 0 {
		t.Errorf("evicted for too little: %v", edited(st))
	}
	if recs := decisions(t, sess); len(recs) != 1 || recs[0].Action != "keep" || recs[0].Acted {
		t.Errorf("decisions %+v", recs)
	}
	// Under 1000 tokens of old output in all: the classifier is not asked.
	cls = larptest.NewMockClassifier()
	e, _ = testEvictor(t, policy.ModeOn, cls, cfg, nil)
	_ = e.prepare(context.Background(), request("r2", 1, "mid", turns(100, 100, 100, 100, 100)...))
	if cls.Calls() != 0 {
		t.Errorf("asked about %d tokens", 300)
	}
}

// A failed classifier call means no eviction, a logged error and no retry until the next batch.
func TestEvictClassifierFailure(t *testing.T) {
	cls := larptest.NewMockClassifier().WithError(errors.New("backend down"))
	e, sess := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	st := request("r2", 1, "mid", turns(400, 400, 400, 400, 400)...)
	if err := e.prepare(context.Background(), st); err != nil || len(st.ContextEdits) != 0 {
		t.Fatalf("err %v, edits %v", err, edited(st))
	}
	recs := decisions(t, sess)
	if len(recs) != 1 || recs[0].Action != "keep" || !strings.Contains(recs[0].Error, "backend down") {
		t.Errorf("decisions %+v", recs)
	}
}

// One call judges at most MaxItems results, the oldest first; the rest wait for the next batch.
func TestEvictMaxItems(t *testing.T) {
	cfg := evictCfg
	cfg.MaxItems = 2
	cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.95)
	e, _ := testEvictor(t, policy.ModeOn, cls, cfg, nil)
	st := request("r2", 1, "mid", turns(400, 400, 400, 400, 400)...)
	_ = e.prepare(context.Background(), st)
	if len(cls.Requests()[0].Questions) != 2 {
		t.Fatalf("%d questions", len(cls.Requests()[0].Questions))
	}
	if got := edited(st); len(got) != 2 || got["trc1"] == "" || got["trc2"] == "" {
		t.Errorf("edits %v: want the two oldest", got)
	}
}

// The minimum counts only the results one call can ask about: three old results of 400 tokens are
// 1200 in all, but with MaxItems 2 a call could free 800, so the classifier is not asked.
func TestEvictMaxItemsCountsTowardTheMinimum(t *testing.T) {
	cfg := evictCfg
	cfg.MaxItems = 2
	cfg.MinSavedTokens = 1000
	cls := larptest.NewMockClassifier()
	e, _ := testEvictor(t, policy.ModeOn, cls, cfg, nil)
	_ = e.prepare(context.Background(), request("r2", 1, "mid", turns(400, 400, 400, 400, 400)...))
	if cls.Calls() != 0 {
		t.Errorf("asked about a batch that frees at most 800 tokens")
	}
}

// Through an agent and a session: the hook asks at the start of the second run and not within it, the
// stubs go to the provider and into the session as context_edit entries, and a session rebuilt from
// the file shows the same shorter conversation.
func TestEvictThroughTheAgent(t *testing.T) {
	sess := newMemorySession(t)
	var script []larptest.TurnScript
	for i := 1; i <= 5; i++ { // run 1: five tool turns of about 400 tokens each, then an answer
		script = append(script, larptest.Turn().ToolCallID(fmt.Sprintf("k%d", i), "echo",
			fmt.Sprintf(`{"text":%q}`, bigText(400, fmt.Sprintf("k%d:", i)))).Build())
	}
	script = append(script, larptest.Turn().Text("first done").Build(),
		larptest.Turn().ToolCallID("k6", "echo", `{"text":"small"}`).Build(), // run 2: a tool turn, then an answer
		larptest.Turn().Text("second done").Build())
	cls := larptest.NewMockClassifier().Bool("e1", 0.95).Bool("e2", 0.95).Bool("e3", 0.95).Bool("e4", 0.95)
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookEvict: {Mode: policy.ModeOn, Tiers: []string{"mock"}}}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		Evict:       evictCfg,
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(script...)
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Session: sess, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	prompt := func(text string) {
		r, err := a.PromptText(context.Background(), text)
		if err != nil {
			t.Fatal(err)
		}
		if res := r.Wait(); res.Reason != contract.EndCompleted {
			t.Fatalf("%q: %+v", text, res)
		}
	}
	prompt("read the files")
	if cls.Calls() != 0 {
		t.Fatalf("asked %d times in the first run, which has nothing old", cls.Calls())
	}
	prompt("now the tests")
	if cls.Calls() != 1 {
		t.Fatalf("asked %d times, want once at the start of run 2 and not within it", cls.Calls())
	}

	reqs := p.Requests()
	if len(reqs) != 8 {
		t.Fatalf("%d requests", len(reqs))
	}
	resultText := func(msgs contract.Messages, id string) string {
		for _, m := range msgs {
			if tr, ok := m.(*contract.ToolResultMessage); ok && tr.ToolCallID == id {
				return tr.Content.Text()
			}
		}
		return "<none>"
	}
	if got := resultText(reqs[5].Messages, "k1"); !strings.HasPrefix(got, "echo: k1:") {
		t.Errorf("the last request of run 1 already has %q", got[:min(len(got), 40)])
	}
	for _, n := range []int{6, 7} { // both requests of run 2
		for _, id := range []string{"k1", "k2", "k3", "k4"} {
			if got := resultText(reqs[n].Messages, id); !strings.HasPrefix(got, evictStubPrefix) || !strings.Contains(got, "echo") {
				t.Errorf("request %d, %s: %q", n+1, id, got[:min(len(got), 60)])
			}
		}
		if got := resultText(reqs[n].Messages, "k5"); !strings.HasPrefix(got, "echo: k5:") {
			t.Errorf("request %d keeps k5 whole: %q", n+1, got[:min(len(got), 40)])
		}
	}

	var edits int
	for _, e := range sess.Entries() {
		if _, ok := e.(*contract.ContextEditEntry); ok {
			edits++
		}
	}
	if edits != 4 {
		t.Errorf("%d context_edit entries, want 4", edits)
	}
	rebuilt, _, err := sess.BuildContext()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"k1", "k4"} {
		if got := resultText(rebuilt, id); !strings.HasPrefix(got, evictStubPrefix) {
			t.Errorf("a resumed session shows %s as %q", id, got[:min(len(got), 40)])
		}
	}
	if got := resultText(rebuilt, "k5"); !strings.HasPrefix(got, "echo: k5:") {
		t.Errorf("a resumed session shows k5 as %q", got[:min(len(got), 40)])
	}
	recs := decisions(t, sess)
	if len(recs) != 1 || recs[0].Hook != "evict" || !recs[0].Acted || recs[0].Action != "evict" {
		t.Errorf("decisions %+v", recs)
	}
}

// After a compaction the conversation has fewer assistant turns than at the last look. The batching
// counts from the start again, instead of waiting until the old count is passed.
func TestEvictAfterCompaction(t *testing.T) {
	cls := larptest.NewMockClassifier()
	for i := 1; i <= 16; i++ {
		cls.Bool(fmt.Sprintf("e%d", i), 0.1)
	}
	e, _ := testEvictor(t, policy.ModeOn, cls, evictCfg, nil)
	ask := func(toolTurns int) {
		sizes := make([]int, toolTurns)
		for i := range sizes {
			sizes[i] = 400
		}
		_ = e.prepare(context.Background(), request("r", 1, "mid", turns(sizes...)...))
	}
	ask(20) // 21 assistant turns: a look
	ask(4)  // compacted down to 5 turns: at least EveryTurns (3), so it looks again
	if cls.Calls() != 2 {
		t.Fatalf("%d calls, want 2: the look after the compaction waited for the old turn count", cls.Calls())
	}
}
