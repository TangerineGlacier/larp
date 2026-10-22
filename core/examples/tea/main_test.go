package main

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/teabridge"
)

// TestModelRendersRun drives the model's Elm loop by hand (no terminal) through a full
// scripted run and checks the rendered transcript.
func TestModelRendersRun(t *testing.T) {
	a, err := agent.New(agent.Options{Provider: demoProvider()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := newModel(a)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	if _, err := a.PromptText(context.Background(), "What's in this project?"); err != nil {
		t.Fatal(err)
	}
	for m.running {
		msg := m.sub.Next()()
		if _, closed := msg.(teabridge.ClosedMsg); closed {
			t.Fatal("stream closed before the run ended")
		}
		m.Update(msg)
	}
	view := m.View().Content
	for _, want := range []string{"you:", "What's in this project?", "→ ls", "✗", "Unknown tool", "completed", "q to quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	// Spinner ticks stop being re-issued once the run is over.
	if _, cmd := m.Update(m.spin.Tick()); cmd != nil {
		t.Error("spinner keeps ticking after the run")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil || !m.quitting || m.View().Content != "" {
		t.Error("q did not quit")
	}
}
