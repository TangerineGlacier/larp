package decide

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

// flaky is a tool that fails its first failures calls and then answers "ok".
type flaky struct {
	name     string
	failures int32
	calls    atomic.Int32
}

func (f *flaky) Spec() contract.ToolSpec {
	return contract.ToolSpec{Name: f.name, Description: "A tool.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"}},"required":["pattern"]}`)}
}

func (f *flaky) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyShared}
}

func (f *flaky) Execute(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
	if f.calls.Add(1) <= f.failures {
		return tool.Fail("connection reset by peer"), nil
	}
	return tool.Text("ok"), nil
}

type retrySafeFlaky struct{ *flaky }

func (retrySafeFlaky) RetrySafe() bool { return true }

func testErrors(t *testing.T, mode policy.Mode, cls contract.Classifier, tools ...contract.Tool) (*errorClasses, contract.Session) {
	t.Helper()
	sess := newMemorySession(t)
	reg := toolRegistry(t, tools...)
	return &errorClasses{tools: reg, cwd: t.TempDir(), d: Deps{
		Hook: policy.HookErrors, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}},
		Classifier: cls, Log: decisionlog.New(sess), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}, sess
}

func failed(text string) contract.ToolResult { return tool.Fail(text) }

func callOf(name string) contract.ToolCallInfo {
	return contract.ToolCallInfo{ToolCallID: "call-1", ToolName: name, Args: json.RawMessage(`{"pattern":"x"}`), Turn: 2, RunID: "r1"}
}

func classIs(class string, confidence float64) *larptest.MockClassifier {
	return larptest.NewMockClassifier().Choice(QuestionErrorClass, class, confidence)
}

// applied returns the result after the hook's override.
func applied(res contract.ToolResult, o *contract.ResultOverride) contract.ToolResult {
	if o == nil {
		return res
	}
	if o.Content != nil {
		res.Content = o.Content
	}
	if o.IsError != nil {
		res.IsError = *o.IsError
	}
	return res
}

// A transient failure of a tool that may be repeated is retried once, in code.
func TestTransientErrorIsRetriedOnce(t *testing.T) {
	grep := &flaky{name: "grep"} // the original failure is passed in; the retry succeeds
	h, sess := testErrors(t, policy.ModeOn, classIs(ErrorTransient, 0.9), grep)
	res := failed("connection reset by peer")
	o, err := h.after(context.Background(), callOf("grep"), res)
	if err != nil {
		t.Fatal(err)
	}
	got := applied(res, o)
	if got.IsError || !strings.HasPrefix(got.Content.Text(), "ok") || !strings.Contains(got.Content.Text(), "retried once after a temporary failure") || grep.calls.Load() != 1 {
		t.Errorf("result %+v %q, %d calls", got.IsError, got.Content.Text(), grep.calls.Load())
	}
	d := lastDecision(t, sess)
	if d.Hook != "errors" || d.Action != "retry" || !d.Acted || d.Subject.ToolCallID != "call-1" {
		t.Errorf("decision %+v", d.Record)
	}

	// A retry that fails again says so and stays an error.
	grep2 := &flaky{name: "grep", failures: 5}
	h, _ = testErrors(t, policy.ModeOn, classIs(ErrorTransient, 0.9), grep2)
	got = applied(res, mustAfter(t, h, callOf("grep"), res))
	if !got.IsError || !strings.Contains(got.Content.Text(), "retried once; it failed again") || grep2.calls.Load() != 1 {
		t.Errorf("second failure %+v %q", got.IsError, got.Content.Text())
	}
}

func mustAfter(t *testing.T, h *errorClasses, call contract.ToolCallInfo, res contract.ToolResult) *contract.ResultOverride {
	t.Helper()
	o, err := h.after(context.Background(), call, res)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// A tool that may have side effects is never repeated: the model is told the failure looks
// temporary. A tool that says it is safe to repeat (MCP's read-only and idempotent tools) is.
func TestTransientErrorOfAToolWithSideEffects(t *testing.T) {
	bash := &flaky{name: "bash", failures: 1}
	h, sess := testErrors(t, policy.ModeOn, classIs(ErrorTransient, 0.9), bash)
	res := failed("connection reset by peer")
	got := applied(res, mustAfter(t, h, callOf("bash"), res))
	if bash.calls.Load() != 0 || !got.IsError || !strings.Contains(got.Content.Text(), "looks temporary") {
		t.Errorf("%d calls, %q", bash.calls.Load(), got.Content.Text())
	}
	if d := lastDecision(t, sess); d.Action != "hint:transient" {
		t.Errorf("action %q", d.Action)
	}

	safe := retrySafeFlaky{&flaky{name: "mcp__db__query"}}
	h, _ = testErrors(t, policy.ModeOn, classIs(ErrorTransient, 0.9), safe)
	got = applied(res, mustAfter(t, h, callOf("mcp__db__query"), res))
	if safe.calls.Load() != 1 || got.IsError {
		t.Errorf("retry-safe tool: %d calls, %q", safe.calls.Load(), got.Content.Text())
	}
}

func TestUsageAndEnvironmentHints(t *testing.T) {
	res := failed("unknown flag --foo")
	h, sess := testErrors(t, policy.ModeOn, classIs(ErrorUsage, 0.9), &flaky{name: "grep"})
	got := applied(res, mustAfter(t, h, callOf("grep"), res))
	text := got.Content.Text()
	if !got.IsError || !strings.HasPrefix(text, "unknown flag --foo") || !strings.Contains(text, "wrong use of grep") || !strings.Contains(text, "pattern (required), path") {
		t.Errorf("usage %q", text)
	}
	if d := lastDecision(t, sess); d.Action != "hint:usage" || !d.Acted {
		t.Errorf("decision %+v", d.Record)
	}

	res = failed("bash: rg: command not found")
	h, _ = testErrors(t, policy.ModeOn, classIs(ErrorEnvironment, 0.9), &flaky{name: "bash"})
	got = applied(res, mustAfter(t, h, callOf("bash"), res))
	if !strings.Contains(got.Content.Text(), "problem with the environment") {
		t.Errorf("environment %q", got.Content.Text())
	}
}

// A real error, an unsure answer and a backend that is down leave the result alone; each is
// still recorded.
func TestErrorsLeftToTheModel(t *testing.T) {
	res := failed("assertion failed: want 3, got 2")
	for name, cls := range map[string]*larptest.MockClassifier{
		"real":   classIs(ErrorReal, 0.95),
		"unsure": classIs(ErrorTransient, 0.4),
		"down":   larptest.NewMockClassifier().WithError(errors.New("backend down")),
	} {
		g := &flaky{name: "grep"}
		h, sess := testErrors(t, policy.ModeOn, cls, g)
		if o := mustAfter(t, h, callOf("grep"), res); o != nil || g.calls.Load() != 0 {
			t.Errorf("%s: override %+v, %d calls", name, o, g.calls.Load())
		}
		d := lastDecision(t, sess)
		if d.Action != "leave" || d.Acted {
			t.Errorf("%s: decision %+v", name, d.Record)
		}
		if name == "down" && !strings.Contains(d.Error, "backend down") {
			t.Errorf("down: error %q", d.Error)
		}
	}
}

// In shadow mode nothing changes and nothing is retried.
func TestErrorClassesShadow(t *testing.T) {
	g := &flaky{name: "grep", failures: 1}
	h, sess := testErrors(t, policy.ModeShadow, classIs(ErrorTransient, 0.9), g)
	if o := mustAfter(t, h, callOf("grep"), failed("timeout")); o != nil || g.calls.Load() != 0 {
		t.Errorf("override %+v, %d calls", o, g.calls.Load())
	}
	if d := lastDecision(t, sess); d.Acted || d.Action != "retry" {
		t.Errorf("decision %+v", d.Record)
	}
}

// Successful calls are not judged.
func TestSuccessIsNotClassified(t *testing.T) {
	cls := larptest.NewMockClassifier()
	h, sess := testErrors(t, policy.ModeOn, cls, &flaky{name: "grep"})
	if o := mustAfter(t, h, callOf("grep"), tool.Text("fine")); o != nil || cls.Calls() != 0 || len(decisions(t, sess)) != 0 {
		t.Errorf("override %+v, %d calls", o, cls.Calls())
	}
}

// What the classifier is shown: the tool, its arguments and the error, cut.
func TestErrorQuestion(t *testing.T) {
	cls := classIs(ErrorReal, 0.9)
	h, _ := testErrors(t, policy.ModeOn, cls, &flaky{name: "grep"})
	_ = mustAfter(t, h, callOf("grep"), failed(strings.Repeat("e", 5000)))
	req := cls.Requests()[0]
	var st map[string]any
	if err := json.Unmarshal(req.State, &st); err != nil {
		t.Fatal(err)
	}
	if st["tool"] != "grep" || !strings.Contains(st["args"].(string), "pattern") || len(st["error"].(string)) > errorMaxText+10 {
		t.Errorf("state %v", st)
	}
	q, _ := req.Questions[QuestionErrorClass].(*contract.ChoiceQuestion)
	if q == nil || len(q.Criteria) != 4 {
		t.Errorf("question %+v", q)
	}
}

// Through the layer in an agent: the model sees the hint in the tool result.
func TestErrorClassesInAnAgent(t *testing.T) {
	cls := classIs(ErrorEnvironment, 0.9)
	layer := Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookErrors: {Mode: policy.ModeOn, Tiers: []string{"mock"}}}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return cls, nil },
	})
	reg := toolRegistry(t, &flaky{name: "bash", failures: 9})
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("bash", `{"pattern":"x"}`).Build(), larptest.Turn().Text("done").Build())
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Extensions: []contract.Extension{layer}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	var result string
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			result = tr.Content.Text()
		}
	}
	if !strings.Contains(result, "connection reset by peer") || !strings.Contains(result, "problem with the environment") {
		t.Errorf("result %q", result)
	}
}
