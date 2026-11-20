package main

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

func decisionModel(t *testing.T) *tuiModel {
	t.Helper()
	a, err := agent.New(agent.Options{Provider: larptest.NewMockProvider(larptest.Turn().Text("ok").Build())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	m := newTUIModel(context.Background(), a, nil, nil, nil)
	t.Cleanup(m.sub.Close)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	return m
}

// TestTUIShowsDecisions: a decision the layer acted on is a dim line in the transcript; a shadow
// decision shows only in the status bar.
func TestTUIShowsDecisions(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	m := decisionModel(t)

	m.Update(teabridge.EventMsg{Event: &contract.DecisionMade{
		Hook: "route", Action: "route:frontier", Acted: true, Reason: "test failure ignored", Probability: 0.82,
	}})
	view := plain(m.View().Content)
	if !strings.Contains(view, "◇ route route:frontier: test failure ignored, p=0.82") {
		t.Errorf("an acted decision is not in the transcript:\n%s", view)
	}
	if !strings.Contains(m.status, "route route:frontier: test failure ignored, p=0.82") {
		t.Errorf("status %q", m.status)
	}

	m = decisionModel(t)
	m.Update(teabridge.EventMsg{Event: &contract.DecisionMade{
		Hook: "permission", Action: "ask", Acted: false, Reason: "external", Probability: 0.71,
	}})
	view = plain(m.View().Content)
	if strings.Contains(view, "◇") || strings.Count(view, "permission ask: external, p=0.71") != 1 {
		t.Errorf("a shadow decision must be in the status bar only:\n%s", view)
	}
	if !strings.Contains(m.status, "shadow · permission ask: external, p=0.71") {
		t.Errorf("status %q", m.status)
	}

	m = decisionModel(t)
	m.Update(teabridge.EventMsg{Event: &contract.DecisionMade{Hook: "route", Action: "none", Error: "connection refused"}})
	view = plain(m.View().Content)
	if strings.Contains(view, "◇") || !strings.Contains(m.status, "route: no decision (connection refused)") {
		t.Errorf("a failed decision: status %q\n%s", m.status, view)
	}
}
