package agent

import (
	"context"
	"slices"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// toolPatches lists the tool changes of the system messages in the session, as "+name" and "-name".
func toolPatches(s contract.Session) [][]string {
	var out [][]string
	for _, e := range s.Entries() {
		me, ok := e.(*contract.MessageEntry)
		if !ok {
			continue
		}
		sm, ok := me.Message.(*contract.SystemMessage)
		if !ok || len(sm.ToolsAdded)+len(sm.ToolsRemoved) == 0 {
			continue
		}
		var p []string
		for _, t := range sm.ToolsAdded {
			p = append(p, "+"+t.Name)
		}
		for _, t := range sm.ToolsRemoved {
			p = append(p, "-"+t.Name)
		}
		out = append(out, p)
	}
	return out
}

// A tool a PrepareRequest hook keeps out stays out: the next turn does not declare it again only
// for the hook to remove it again (two system patches per turn).
func TestPrepareRequestHiddenToolStaysHidden(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().Text("1").Build(), larptest.Turn().Text("2").Build(),
		larptest.Turn().Text("3").Build(), larptest.Turn().Text("4").Build(),
	)
	var step int
	s := newSession(t)
	a := sessionAgent2(t, m, s, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			if step < 3 {
				st.ActiveTools = slices.DeleteFunc(st.ActiveTools, func(n string) bool { return n == "echo" })
			} else if !slices.Contains(st.ActiveTools, "echo") {
				st.ActiveTools = append(st.ActiveTools, "echo") // put it back
			}
			return nil
		})
	}))
	for step = 0; step < 4; step++ {
		run(t, a, "go")
	}
	want := [][]string{{"+echo"}, {"-echo"}, {"+echo"}}
	if got := toolPatches(s); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("tool patches %v, want %v", got, want)
	}
	reqs := m.Requests()
	for i, w := range [][]string{nil, nil, nil, {"echo"}} {
		if got := declared(reqs[i]); !slices.Equal(got, w) {
			t.Errorf("request %d declares %v, want %v", i+1, got, w)
		}
	}
	larptest.AssertConsistent(t, a.Messages())
}

// Compaction after a context overflow keeps the request that overflowed, even when the compactor
// asks to compact everything but the last message (the failed reply, which is never sent).
func TestOverflowCompactionKeepsTheRequest(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(
		larptest.Turn().Text("first").Build(),
		larptest.Turn().Error(contract.ErrContextOverflow, "prompt is too long").Build(),
		larptest.Turn().Text("recovered").Build(),
	)
	allButLast := fakeCompactor{func(_ context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
		plan := make([]contract.Disposition, len(in.Messages))
		for i := range plan {
			plan[i] = contract.Summarize
		}
		plan[len(plan)-1] = contract.Keep
		return &contract.CompactionResult{Plan: plan, Summaries: []*contract.CompactionSummaryMessage{summary("S")}}, nil
	}}
	a := compactAgent(t, m, s, func(o *Options) { o.Compactor = allButLast })
	run(t, a, "hello")
	if _, res := run(t, a, "the real request"); res.Reason != contract.EndCompleted || !res.Compacted {
		t.Fatalf("result %+v", res)
	}
	view := viewOf(m.Requests()[2].Messages)
	if len(view) == 0 || view[len(view)-1] != "U:the real request" {
		t.Errorf("the retry request is %q; it must end with the request that overflowed", view)
	}
	sameAsSession(t, a, s)
}

// A routed request is recorded as a model_change, and so is the return to the agent's model; a
// session whose last request was routed resumes on the routed model.
func TestRoutesAreRecordedAndCarryOverOnResume(t *testing.T) {
	resetHookProviders()
	home := larptest.NewMockProviderFunc(func(*contract.Request, int) larptest.TurnScript {
		return larptest.Turn().Text("home answer").Build()
	}).WithInfo(contract.ModelInfo{ID: "home", Provider: "hooks-test"})
	var route bool
	s := newSession(t)
	a := sessionAgent2(t, home, s, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			if route {
				st.Route = &contract.ModelRef{Provider: "hooks-test", Model: "fast"}
			}
			return nil
		})
	}))
	modelChanges := func() []string {
		var out []string
		for _, e := range s.Entries() {
			if mc, ok := e.(*contract.ModelChangeEntry); ok {
				out = append(out, mc.Model)
			}
		}
		return out
	}
	sessionModel := func() string {
		_, ref, err := s.BuildContext()
		if err != nil || ref == nil {
			t.Fatalf("model %v %v", ref, err)
		}
		return ref.Model
	}

	run(t, a, "one") // unrouted: nothing new to record
	if got := modelChanges(); !slices.Equal(got, []string{"home"}) {
		t.Errorf("model changes %v, want [home]", got)
	}
	route = true
	run(t, a, "two")
	if got := modelChanges(); !slices.Equal(got, []string{"home", "fast"}) || sessionModel() != "fast" {
		t.Errorf("after a route: model changes %v, session model %s", got, sessionModel())
	}
	route = false
	run(t, a, "three")
	if got := modelChanges(); !slices.Equal(got, []string{"home", "fast", "home"}) || sessionModel() != "home" {
		t.Errorf("after the return: model changes %v, session model %s", got, sessionModel())
	}
	route = true
	run(t, a, "four")
	if a.State().Model.ID != "home" {
		t.Error("a routed request changed the agent's model")
	}
	a.Close()

	b, err := FromSession(context.Background(), s, Options{NewID: counterIDs()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got := b.State().Model; got.Provider != "hooks-test" || got.ID != "fast" {
		t.Errorf("resumed on %s/%s, want the routed hooks-test/fast", got.Provider, got.ID)
	}
	if n := len(modelChanges()); n != 4 {
		t.Errorf("resuming wrote a model change: %v", modelChanges())
	}
}
