package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

type echoParams struct {
	Text string `json:"text"`
}

func echoTool() contract.Tool {
	return tool.New(contract.ToolSpec{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)},
		func(_ context.Context, p echoParams, _ *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("echo: " + p.Text), nil
		})
}

// probe is a hook implementation for tests: at its hook point it asks one bool question, records
// the decision, and acts (blocks, for the permission hook) only when the policy says to act.
func probe(calls *atomic.Int32) Builder {
	return func(api contract.ExtensionAPI, d Deps) error {
		decide := func(ctx context.Context, subject decisionlog.Subject) (acted bool, blocked bool) {
			calls.Add(1)
			req := &contract.ClassifyRequest{
				State: json.RawMessage(`{"hook":"` + string(d.Hook) + `"}`),
				Questions: contract.Questions{"risky": &contract.BoolQuestion{
					Instructions: "Is it risky?", Criteria: contract.BoolCriteria{True: "risky", False: "fine"},
				}},
			}
			start := time.Now()
			rec := decisionlog.Record{Hook: string(d.Hook), Subject: subject, Action: "allow", Acted: d.Policy.Acts()}
			res, err := d.Classifier.Classify(ctx, req)
			if err != nil {
				rec.Acted, rec.Action, rec.Error = false, "none", err.Error()
			} else {
				rec.Classification = res
				if res.Answers["risky"].(*contract.BoolAnswer).Probability >= 0.5 {
					rec.Action, rec.Reason = "block", "risky"
					blocked = true
				}
			}
			rec.LatencyMs = time.Since(start).Milliseconds()
			if _, err := d.Log.Record(ctx, &rec); err != nil {
				d.Logger.Warn("record", "err", err)
			}
			return rec.Acted, blocked && rec.Acted
		}
		switch d.Hook {
		case policy.HookPermission:
			api.BeforeToolCall(func(ctx context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
				if _, block := decide(ctx, decisionlog.Subject{ToolCallID: c.ToolCallID, Turn: c.Turn, RunID: c.RunID}); block {
					return contract.BeforeDecision{Block: true, Reason: "blocked by the permission probe"}, nil
				}
				return contract.BeforeDecision{}, nil
			})
		case policy.HookErrors:
			api.AfterToolCall(func(ctx context.Context, c contract.ToolCallInfo, _ contract.ToolResult) (*contract.ResultOverride, error) {
				decide(ctx, decisionlog.Subject{ToolCallID: c.ToolCallID})
				return nil, nil
			})
		case policy.HookEscalate:
			api.FinishTurn(func(ctx context.Context, _ *contract.TurnOutcome) (contract.TurnDecision, error) {
				decide(ctx, decisionlog.Subject{})
				return contract.TurnDecision{}, nil
			})
		case policy.HookEvict:
			api.TransformContext(func(ctx context.Context, req *contract.Request, info contract.TurnInfo) (*contract.Request, error) {
				decide(ctx, decisionlog.Subject{Turn: info.Turn})
				return req, nil
			})
		case policy.HookCompact:
			api.BeforeCompact(func(context.Context, *contract.CompactionPrep) error { return nil })
		default: // route, tools, skills
			api.PrepareRequest(func(ctx context.Context, st *contract.RequestState) error {
				decide(ctx, decisionlog.Subject{Turn: st.Turn})
				return nil
			})
		}
		return nil
	}
}

// builders returns a probe for every hook.
func allProbes(calls *atomic.Int32) map[policy.Hook]Builder {
	m := map[policy.Hook]Builder{}
	for _, h := range policy.Hooks {
		m[h] = probe(calls)
	}
	return m
}

// testPolicy puts every hook in mode, asking the "mock" backend.
func testPolicy(mode policy.Mode) policy.Policy {
	p := policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{}}
	for _, h := range policy.Hooks {
		p.Hooks[h] = policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}}
	}
	return p
}

func mockOpts(mock contract.Classifier, mode policy.Mode, calls *atomic.Int32) Options {
	return Options{
		Policy:      testPolicy(mode),
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		Builders:    allProbes(calls),
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return mock, nil },
	}
}

// runOnce runs one conversation (a tool call, then an answer) on an agent with optional
// extensions and returns the events and the session's entries.
func runOnce(t *testing.T, exts ...contract.Extension) ([]contract.Event, []contract.SessionEntry, *agent.Agent) {
	t.Helper()
	store := session.NewMemory(session.Options{NewID: counter("e"), Clock: fixedClock})
	sess, err := store.Create(context.Background(), contract.CreateOptions{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tool.NewRegistry(echoTool())
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().Text("calling").ToolCall("echo", `{"text":"hi"}`).Build(),
		larptest.Turn().Text("all done").Build())
	a, err := agent.New(agent.Options{
		Provider: p, Tools: reg, Session: sess, Extensions: exts, NewID: counterPrefix(), Clock: fixedClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(r.Events())
	r.Wait()
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatalf("event order: %v", err)
	}
	return events, sess.Entries(), a
}

func counter(prefix string) func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("%s%d", prefix, n) }
}

func counterPrefix() func(string) string {
	n := map[string]int{}
	return func(prefix string) string { n[prefix]++; return fmt.Sprintf("%s_%d", prefix, n[prefix]) }
}

func fixedClock() time.Time { return time.Unix(1_800_000_000, 0) }

// normalize turns events into comparable JSON lines without sequence numbers, and drops the
// decision events.
func normalizeEvents(t *testing.T, events []contract.Event) []string {
	t.Helper()
	var out []string
	for _, e := range events {
		if e.Type() == contract.EventDecision {
			continue
		}
		e.SetMeta(contract.EventMeta{RunID: e.Meta().RunID})
		if end, ok := e.(*contract.ToolExecutionEnd); ok {
			end.DurationMs = 0 // a slow backend makes a hook, and so the call, take longer
		}
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

// normalizeEntries drops decision entries and the IDs, which differ when entries were added.
func normalizeEntries(t *testing.T, entries []contract.SessionEntry) []string {
	t.Helper()
	var out []string
	for _, e := range entries {
		if c, ok := e.(*contract.CustomEntry); ok && strings.HasPrefix(c.CustomType, "larp.decision") {
			continue
		}
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		delete(m, "id")
		delete(m, "parentId")
		b, _ = json.Marshal(m)
		out = append(out, string(b))
	}
	return out
}

func diff(t *testing.T, what string, want, got []string) {
	t.Helper()
	if len(want) != len(got) {
		t.Errorf("%s: %d items with the layer, %d without:\nwith:\n%s\nwithout:\n%s", what, len(got), len(want), strings.Join(got, "\n"), strings.Join(want, "\n"))
		return
	}
	for i := range want {
		if want[i] != got[i] {
			t.Errorf("%s differs at %d:\nwithout: %s\nwith:    %s", what, i, want[i], got[i])
		}
	}
}

// TestShadowHooksChangeNothing is CORE-096's integration test: an agent on a MockProvider with
// a MockClassifier and every hook in shadow behaves exactly as with no hooks: the same events
// apart from decision events, and the same session apart from larp.decision entries.
func TestShadowHooksChangeNothing(t *testing.T) {
	baseEvents, baseEntries, _ := runOnce(t)

	var calls atomic.Int32
	mock := larptest.NewMockClassifier().Bool("risky", 0.97) // would block, if acting
	events, entries, _ := runOnce(t, Extension(mockOpts(mock, policy.ModeShadow, &calls)))

	if calls.Load() == 0 || mock.Calls() == 0 {
		t.Fatalf("the hooks did not run: %d decisions, %d classifier calls", calls.Load(), mock.Calls())
	}
	diff(t, "events", normalizeEvents(t, baseEvents), normalizeEvents(t, events))
	diff(t, "session", normalizeEntries(t, baseEntries), normalizeEntries(t, entries))

	// The decisions are there to see: decision events, and larp.decision entries that read back.
	var decisions []*contract.DecisionMade
	for _, e := range events {
		if d, ok := e.(*contract.DecisionMade); ok {
			decisions = append(decisions, d)
		}
	}
	if len(decisions) == 0 {
		t.Fatal("no decision events")
	}
	seen := map[string]bool{}
	for _, d := range decisions {
		seen[d.Hook] = true
		if d.Acted || d.Action != "block" || d.Probability < 0.96 || d.ID == "" {
			t.Errorf("decision event %+v: a shadow hook decides (would block, p=0.97) and does not act", d)
		}
	}
	for _, h := range []string{"permission", "errors", "escalate", "evict", "route", "tools", "skills"} {
		if !seen[h] {
			t.Errorf("no decision from the %s hook", h)
		}
	}
	read, err := decisionlog.Read(entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != len(decisions) {
		t.Errorf("%d records in the session for %d events", len(read), len(decisions))
	}
	for _, d := range read {
		if d.Acted || d.Classification == nil || d.Classification.Answers["risky"] == nil {
			t.Errorf("record %+v", d)
		}
	}
}

func TestHooksActWhenOn(t *testing.T) {
	var calls atomic.Int32
	mock := larptest.NewMockClassifier().Bool("risky", 0.97)
	events, _, _ := runOnce(t, Extension(mockOpts(mock, policy.ModeOn, &calls)))
	var blocked bool
	for _, e := range events {
		if end, ok := e.(*contract.ToolExecutionEnd); ok && end.Result.IsError && strings.Contains(end.Result.Content.Text(), "permission probe") {
			blocked = true
		}
		if d, ok := e.(*contract.DecisionMade); ok && d.Hook == "permission" && !d.Acted {
			t.Errorf("an hook in mode on reported a decision it did not act on: %+v", d)
		}
	}
	if !blocked {
		t.Error("the permission hook in mode on did not block")
	}
}

func TestOffAndUnconfiguredHooksAreNotBuilt(t *testing.T) {
	var built []policy.Hook
	b := func(api contract.ExtensionAPI, d Deps) error { built = append(built, d.Hook); return nil }
	p := policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{
		policy.HookPermission: {Mode: policy.ModeOff, Tiers: []string{"x"}},    // off
		policy.HookRoute:      {Mode: policy.ModeShadow},                       // nothing to ask
		policy.HookEscalate:   {Mode: policy.ModeShadow, Tiers: []string{"x"}}, // built
		policy.HookEvict:      {Mode: policy.ModeOn, Tiers: []string{"x"}},     // built
	}}
	runOnce(t, Extension(Options{Policy: p, Builders: map[policy.Hook]Builder{
		policy.HookPermission: b, policy.HookRoute: b, policy.HookEscalate: b, policy.HookEvict: b,
	}}))
	if len(built) != 2 || built[0] != policy.HookEscalate || built[1] != policy.HookEvict {
		t.Errorf("built %v", built)
	}
}

func TestHookWithoutImplementationIsReportedOnce(t *testing.T) {
	var logs bytes.Buffer
	opts := Options{
		Policy: policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookTools: {Mode: policy.ModeShadow, Tiers: []string{"x"}}}},
		// Every hook ships with a builder now, so the test removes one.
		Builders: map[policy.Hook]Builder{policy.HookTools: nil},
		Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
	}
	layer := Extension(opts)
	runOnce(t, layer)
	runOnce(t, layer) // a second agent on the same layer
	if n := strings.Count(logs.String(), "configured but not implemented"); n != 1 {
		t.Errorf("%d warnings:\n%s", n, logs.String())
	}
}

func TestBuilderErrorFailsSetup(t *testing.T) {
	opts := Options{
		Policy:   policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookRoute: {Mode: policy.ModeShadow, Tiers: []string{"x"}}}},
		Builders: map[policy.Hook]Builder{policy.HookRoute: func(contract.ExtensionAPI, Deps) error { return errors.New("bad config") }},
	}
	reg, _ := tool.NewRegistry()
	_, err := agent.New(agent.Options{Provider: larptest.NewMockProvider(), Tools: reg, Extensions: []contract.Extension{Extension(opts)}})
	if err == nil || !strings.Contains(err.Error(), "decision hook route: bad config") {
		t.Errorf("error %v", err)
	}
}

// TestDownBackendNeverFailsARun covers a backend that errors, times out, is unknown, cannot be
// opened, and one that answers badly: the run is the same as with no hooks, and each decision
// records the failure.
func TestDownBackendNeverFailsARun(t *testing.T) {
	baseEvents, baseEntries, _ := runOnce(t)

	slow := larptest.NewMockClassifier().Bool("risky", 0.9).WithLatency(5 * time.Second)
	for name, c := range map[string]struct {
		opts    func(calls *atomic.Int32) Options
		wantErr string
	}{
		"error": {func(calls *atomic.Int32) Options {
			return mockOpts(larptest.NewMockClassifier().WithError(&contract.ProviderError{Message: "connection refused", Code: contract.ErrNetwork, Retryable: true}), policy.ModeOn, calls)
		}, "connection refused"},
		"timeout": {func(calls *atomic.Int32) Options {
			o := mockOpts(slow, policy.ModeOn, calls)
			for h, hp := range o.Policy.Hooks {
				hp.Timeout = policy.Duration(30 * time.Millisecond)
				o.Policy.Hooks[h] = hp
			}
			return o
		}, "timed out"},
		"unknown backend": {func(calls *atomic.Int32) Options {
			o := mockOpts(nil, policy.ModeOn, calls)
			o.Backends = nil
			return o
		}, `"mock" is not defined under decide.backends`},
		"cannot be opened": {func(calls *atomic.Int32) Options {
			o := mockOpts(nil, policy.ModeOn, calls)
			o.OpenBackend = func(classify.BackendConfig) (contract.Classifier, error) {
				return nil, errors.New("TYPESAFE_API_KEY is empty")
			}
			return o
		}, "TYPESAFE_API_KEY is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			start := time.Now()
			events, entries, _ := runOnce(t, Extension(c.opts(&calls)))
			if time.Since(start) > 4*time.Second {
				t.Errorf("the run waited for a backend that was down: %v", time.Since(start))
			}
			if calls.Load() == 0 {
				t.Fatal("the hooks did not run")
			}
			diff(t, "events", normalizeEvents(t, baseEvents), normalizeEvents(t, events))
			diff(t, "session", normalizeEntries(t, baseEntries), normalizeEntries(t, entries))
			for _, e := range events {
				if d, ok := e.(*contract.DecisionMade); ok {
					if d.Acted || !strings.Contains(d.Error, c.wantErr) {
						t.Errorf("decision %+v: want an unacted decision with the error %q", d, c.wantErr)
					}
				}
			}
		})
	}
}

func TestBackendsAreOpenedOnceAndSharedByAgents(t *testing.T) {
	var opened atomic.Int32
	var calls atomic.Int32
	mock := larptest.NewMockClassifier().Bool("risky", 0.1)
	opts := mockOpts(mock, policy.ModeShadow, &calls)
	opts.OpenBackend = func(classify.BackendConfig) (contract.Classifier, error) { opened.Add(1); return mock, nil }
	layer := Extension(opts)
	runOnce(t, layer)
	runOnce(t, layer)
	if opened.Load() != 1 {
		t.Errorf("the backend was opened %d times for two agents and eight hooks", opened.Load())
	}
}

func TestTiersAndFloorsReachTheClassifier(t *testing.T) {
	var calls atomic.Int32
	cheap := larptest.NewMockClassifier().Bool("risky", 0.55).Identify("cheap-api", "cheap", "m1") // confidence 0.55 < floor 0.9
	dear := larptest.NewMockClassifier().Bool("risky", 0.99).Identify("dear-api", "dear", "m2")
	opts := Options{
		Policy: policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{
			policy.HookRoute: {Mode: policy.ModeShadow, Tiers: []string{"cheap", "dear"}, Floors: []float64{0.9}},
		}},
		Backends: map[string]classify.BackendConfig{
			"cheap": {Type: classify.TypeChat, Provider: "x", Model: "m1"}, "dear": {Type: classify.TypeChat, Provider: "x", Model: "m2"},
		},
		Builders: map[policy.Hook]Builder{policy.HookRoute: probe(&calls)},
		OpenBackend: func(c classify.BackendConfig) (contract.Classifier, error) {
			if c.Model == "m1" {
				return cheap, nil
			}
			return dear, nil
		},
	}
	events, _, _ := runOnce(t, Extension(opts))
	if cheap.Calls() == 0 || dear.Calls() != cheap.Calls() {
		t.Errorf("cheap tier asked %d times, dear tier %d: an answer under the floor must go to the next tier", cheap.Calls(), dear.Calls())
	}
	for _, e := range events {
		if d, ok := e.(*contract.DecisionMade); ok && d.Probability < 0.98 {
			t.Errorf("the decision rests on the cheap answer: %+v", d)
		}
	}
}

func TestExtensionAPIAppendEntryAndEmitDecision(t *testing.T) {
	// Without a session AppendEntry does nothing, and outside a run EmitDecision is dropped.
	var api contract.ExtensionAPI
	reg, _ := tool.NewRegistry()
	a, err := agent.New(agent.Options{Provider: larptest.NewMockProvider(), Tools: reg, Extensions: []contract.Extension{extFunc(func(x contract.ExtensionAPI) error { api = x; return nil })}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := api.AppendEntry(context.Background(), "x", json.RawMessage(`{}`)); err != nil {
		t.Errorf("AppendEntry without a session: %v", err)
	}
	api.EmitDecision(&contract.DecisionMade{Hook: "route", Action: "x"}) // no run: dropped
	api.EmitDecision(nil)
}

type extFunc func(contract.ExtensionAPI) error

func (extFunc) Name() string                            { return "t" }
func (f extFunc) Setup(api contract.ExtensionAPI) error { return f(api) }

func TestSetupFunctionRegistersTheHooks(t *testing.T) {
	var calls atomic.Int32
	mock := larptest.NewMockClassifier().Bool("risky", 0.97)
	opts := mockOpts(mock, policy.ModeShadow, &calls)
	var setup extFunc = func(api contract.ExtensionAPI) error { return Setup(api, opts) }
	events, _, _ := runOnce(t, setup)
	if calls.Load() == 0 {
		t.Error("Setup registered no hooks")
	}
	var seen bool
	for _, e := range events {
		_, ok := e.(*contract.DecisionMade)
		seen = seen || ok
	}
	if !seen {
		t.Error("no decision events")
	}
}

func TestOpenBackendDefaultsToClassifyOpen(t *testing.T) {
	// With no injected opener a backend is opened by classify.Open; a config it rejects is a
	// down backend (the hook records an error), not a failed run.
	var calls atomic.Int32
	opts := Options{
		Policy:   testPolicy(policy.ModeOn),
		Backends: map[string]classify.BackendConfig{"mock": {Type: "no-such-type"}},
		Builders: allProbes(&calls),
	}
	events, _, _ := runOnce(t, Extension(opts))
	var failed bool
	for _, e := range events {
		if d, ok := e.(*contract.DecisionMade); ok {
			failed = failed || (d.Error != "" && !d.Acted)
		}
	}
	if calls.Load() == 0 || !failed {
		t.Errorf("a backend that cannot be opened must fail the decision, not the run: calls=%d failed=%v", calls.Load(), failed)
	}

	// A valid config reaches classify.Open's real constructors.
	l := Extension(Options{})
	c, err := l.open(classify.BackendConfig{Type: classify.TypeLlama, URL: "http://127.0.0.1:1", Model: "m"})
	if err != nil || c == nil {
		t.Errorf("llama-server backend: %v", err)
	}
}

func TestAppenderOnlyTakesCustomEntries(t *testing.T) {
	a := appender{}
	if _, err := a.Append(context.Background(), &contract.MessageEntry{}); err == nil {
		t.Error("a message entry was accepted")
	}
}

func TestLoad(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	backends := map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}}

	// No policy files: every hook in its default mode with no tier, so nothing runs.
	l, err := Load(LoadOptions{Home: home, Project: project, Backends: backends})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range policy.Hooks {
		if l.opts.Policy.Hook(h).Active() {
			t.Errorf("hook %s is active with no policy file", h)
		}
	}
	if l.Name() != "decide" {
		t.Errorf("name %q", l.Name())
	}

	// A user file turns a hook on; the project file may only tighten it, and a looser value
	// is reported to the logger.
	write := func(dir, rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(home, "hooks.json", `{"hooks":{"permission":{"mode":"shadow","tiers":["mock"]}}}`)
	write(project, ".larp/hooks.json", `{"hooks":{"permission":{"mode":"on"}}}`)
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	l, err = Load(LoadOptions{Home: home, Project: project, Backends: backends, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	hp := l.opts.Policy.Hook(policy.HookPermission)
	if hp.Mode != policy.ModeShadow || !hp.Active() {
		t.Errorf("a project file must not loosen the user's mode: %+v", hp)
	}
	if !strings.Contains(buf.String(), "WARN") {
		t.Errorf("the ignored looser value was not reported: %q", buf.String())
	}

	// A tier that names no backend is an error.
	write(home, "hooks.json", `{"hooks":{"permission":{"mode":"on","tiers":["nope"]}}}`)
	if _, err := Load(LoadOptions{Home: home, Backends: backends}); err == nil {
		t.Error("a tier naming no backend was accepted")
	}
}

// TestTiersReachTheLayer: the resolved model tiers are passed in as values, and a tier that
// falls back to the session's model is warned about only when a routing hook is active
// (CORE-105).
func TestTiersReachTheLayer(t *testing.T) {
	home := t.TempDir()
	backends := map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}}
	mid := route.Model{Info: contract.ModelInfo{Provider: "anthropic", ID: "claude-sonnet-5-5"}}
	tiers := route.Set{route.Mid: mid}
	load := func(hooks string) (*Layer, string) {
		t.Helper()
		if hooks != "" {
			if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(hooks), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var buf bytes.Buffer
		l, err := Load(LoadOptions{Home: home, Backends: backends, Tiers: tiers, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
		if err != nil {
			t.Fatal(err)
		}
		return l, buf.String()
	}
	l, logged := load("")
	if l.Tiers()[route.Mid] != mid {
		t.Errorf("Tiers() = %v", l.Tiers())
	}
	if logged != "" {
		t.Errorf("warned with routing off: %s", logged)
	}
	// Routing hooks in shadow with a classifier tier are active: each unset tier is named.
	_, logged = load(`{"hooks":{"escalate":{"mode":"shadow","tiers":["mock"]},"route":{"mode":"on","tiers":["mock"]}}}`)
	for _, tier := range []string{`"small"`, `"frontier"`} {
		if !strings.Contains(logged, "model tier "+strings.ReplaceAll(tier, `"`, `\"`)) {
			t.Errorf("no warning for tier %s: %s", tier, logged)
		}
	}
	if strings.Contains(logged, `\"mid\"`) || !strings.Contains(logged, "escalate and route hook") {
		t.Errorf("warnings: %s", logged)
	}
	// A permission hook alone does not route.
	if _, logged = load(`{"hooks":{"permission":{"mode":"on","tiers":["mock"]}}}`); strings.Contains(logged, "model tier") {
		t.Errorf("warned with only the permission hook: %s", logged)
	}
}
