package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

func TestSystemBuilder(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"b"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"c"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	reg, _ := tool.NewRegistry(echoTool())
	calls := 0
	var seen contract.PromptContext
	builder := func(_ context.Context, pc contract.PromptContext) ([]contract.SystemPart, error) {
		calls++
		seen = pc
		switch calls {
		case 2:
			return nil, errors.New("disk on fire")
		case 3:
			panic("worse")
		}
		return []contract.SystemPart{{ID: "base", Text: "built " + string(rune('0'+calls))}}, nil
	}
	a, err := New(Options{
		Provider: m, Tools: reg, CWD: "/w", System: []contract.SystemPart{{ID: "static", Text: "unused"}},
		SystemBuilder: builder, NewID: counterIDs(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted || calls != 4 {
		t.Fatalf("%s, builder called %d times", res.Reason, calls)
	}
	want := []string{"built 1", "built 1", "built 1", "built 4"}
	for i, req := range m.Requests() {
		if req.System[0].Text != want[i] {
			t.Errorf("request %d system %q, want %q", i, req.System[0].Text, want[i])
		}
	}
	errs := ofType[*contract.ErrorEvent](events)
	if len(errs) != 2 || errs[0].Code != "system_prompt" || errs[0].Fatal || errs[1].Code != "system_prompt" {
		t.Errorf("errors %+v", errs)
	}
	if seen.CWD != "/w" || len(seen.Tools) != 1 || seen.Model.ID != m.Info().ID {
		t.Errorf("prompt context %+v", seen)
	}
}

func TestSystemBuilderFailingFirstUsesStaticSystem(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	a, err := New(Options{
		Provider: m, System: []contract.SystemPart{{ID: "static", Text: "fallback"}},
		SystemBuilder: func(context.Context, contract.PromptContext) ([]contract.SystemPart, error) { return nil, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, _ := run(t, a, "go")
	if m.Requests()[0].System[0].Text != "fallback" {
		t.Errorf("system %+v", m.Requests()[0].System)
	}
	if errs := ofType[*contract.ErrorEvent](events); len(errs) != 1 || errs[0].Code != "system_prompt" {
		t.Errorf("errors %+v", errs)
	}
}
