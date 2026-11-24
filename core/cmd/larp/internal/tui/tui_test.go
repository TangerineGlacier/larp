package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

func drainRun(t *testing.T, m *tuiModel) {
	t.Helper()
	for m.running {
		msg := m.sub.Next()()
		if _, closed := msg.(teabridge.ClosedMsg); closed {
			t.Fatal("stream closed before run ended")
		}
		m.Update(msg)
	}
}

func TestTUIRendersRun(t *testing.T) {
	defer verifyNoLeaks(t)

	p := larptest.NewMockProvider(
		larptest.Turn().Delay(5*time.Millisecond).Chunk(4).
			Thinking("plan", "sig").Text("Checking workspace.").ToolCall("ls", `{"path":"."}`).Build(),
		larptest.Turn().Delay(5*time.Millisecond).Chunk(4).
			Text("Done.").Build(),
	)
	rt := newRuntime(t, p, "")

	m := newTUIModel(context.Background(), rt, []string{"What's here?"})
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Init()

	drainRun(t, m)

	view := plain(m.View().Content)
	for _, want := range []string{"◆ larp", "you", "What's here?", "⏺ ls", "path=.", "✓", "Done.", "completed", "READY"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}

	// Spinner stops ticking once idle.
	if _, cmd := m.Update(m.spin.Tick()); cmd != nil {
		t.Error("spinner kept ticking after run ended")
	}

	// ctrl+c quits cleanly.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil || !m.quitting || m.View().Content != "" {
		t.Error("ctrl+c did not quit")
	}
}

func TestTUIInteractiveSubmitAndQuit(t *testing.T) {
	defer verifyNoLeaks(t)

	p := larptest.NewMockProvider(
		larptest.Turn().Text("First reply.").Build(),
	)
	rt := newRuntime(t, p, "")

	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	m.Init()

	m.editor.setValue("hello agent")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.running {
		t.Fatal("expected model to be running after submit")
	}

	drainRun(t, m)

	if !strings.Contains(plain(m.View().Content), "First reply.") {
		t.Errorf("missing reply in view:\n%s", m.View().Content)
	}

	m.editor.setValue("/quit")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !m.quitting {
		t.Error("/quit did not quit")
	}
}

func TestTUIAbortWithEsc(t *testing.T) {
	defer verifyNoLeaks(t)

	p := larptest.NewMockProvider(
		larptest.Turn().Delay(200 * time.Millisecond).Text("slow response").Build(),
	)
	rt := newRuntime(t, p, "")

	m := newTUIModel(context.Background(), rt, []string{"start"})
	defer m.close()
	m.Init()

	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	drainRun(t, m)

	if !strings.Contains(m.status, string(contract.EndAborted)) {
		t.Errorf("expected aborted status, got %q", m.status)
	}
	if label, _ := m.pill(); label != "ABORTED" {
		t.Errorf("pill %q after abort", label)
	}
}

func TestTUISeedsHistory(t *testing.T) {
	defer verifyNoLeaks(t)

	p := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	rt := newRuntime(t, p, "")
	a := rt.Agent()

	r, err := a.PromptText(context.Background(), "prior question")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()

	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	view := plain(m.View().Content)
	if !strings.Contains(view, "▌ prior question") || !strings.Contains(view, "ok") {
		t.Errorf("seeded history missing from view:\n%s", view)
	}
}

func TestTruncateLeft(t *testing.T) {
	for _, c := range []struct {
		in   string
		w    int
		want string
	}{
		{"~/code/larp", 20, "~/code/larp"},
		{"/very/long/path/to/project", 12, "…/to/project"},
		{"abc", 1, "abc"},
	} {
		if got := truncateLeft(c.in, c.w); got != c.want {
			t.Errorf("truncateLeft(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}

func TestColonQQuits(t *testing.T) {
	for _, in := range []string{":q", ":q!", ":wq"} {
		rt := newRuntime(t, larptest.NewMockProvider(), "")
		m := newTUIModel(context.Background(), rt, nil)
		cmd := submit(m, in)
		if !m.quitting || cmd == nil {
			t.Errorf("%q did not quit", in)
		}
		m.close()
	}
}
