package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// TestReplyStopsShortSaysWhy: a reply cut off at the output limit, an empty reply, a provider
// error and the turn limit each leave a line in the transcript saying what happened.
func TestReplyStopsShortSaysWhy(t *testing.T) {
	cases := []struct {
		name  string
		turns []larptest.TurnScript
		want  []string
	}{
		{
			"output limit",
			[]larptest.TurnScript{larptest.Turn().Text("The answer is").Usage(10, 4096).MaxTokens().Build()},
			[]string{"cut off", "output limit (4.1k tokens)", "maxOutputTokens"},
		},
		{"empty", []larptest.TurnScript{larptest.Turn().Build()}, []string{"empty reply", "/model"}},
		{"thinking only", []larptest.TurnScript{larptest.Turn().Thinking("hmm", "sig").Build()}, []string{"no answer"}},
		{
			"rate limit",
			[]larptest.TurnScript{larptest.Turn().Error(contract.ErrRateLimit, "429 slow down").Build()},
			[]string{"rate limit", "Wait a little", "429 slow down"},
		},
		{"auth", []larptest.TurnScript{larptest.Turn().Error(contract.ErrAuth, "bad key").Build()}, []string{"/login", "bad key"}},
		{
			"stream dropped",
			[]larptest.TurnScript{larptest.Turn().Text("half").NoTerminal().Build()},
			[]string{"reply stopped", "stopped unexpectedly", "stream closed"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(tc.turns...), ""), nil)
			defer m.close()
			m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
			submit(m, "go")
			drainRun(t, m)
			view := plain(m.View().Content)
			for _, w := range tc.want {
				if !strings.Contains(view, w) {
					t.Errorf("transcript missing %q:\n%s", w, view)
				}
			}
		})
	}
	// A normal reply says nothing extra.
	if label, why := replyNotice(&contract.AssistantMessage{
		StopReason: contract.StopEndTurn,
		Content:    contract.Blocks{&contract.TextBlock{Text: "done"}},
	}); label != "" || why != "" {
		t.Errorf("normal reply: %q %q", label, why)
	}
}

func TestTurnLimitSaysWhy(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("ls", `{}`).Build(), larptest.Turn().Text("never").Build())
	rt, err := app.Open(context.Background(), app.Config{
		Home: t.TempDir(), CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true, PermissionMode: "off", MaxTurns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	submit(m, "go")
	drainRun(t, m)
	if view := plain(m.View().Content); !strings.Contains(view, "turn limit") || !strings.Contains(view, "Stopped after 1 turn,") {
		t.Errorf("no turn-limit line:\n%s", view)
	}

	// The export says so too, so the log does not look as if the model gave up (ISSUES.md #20).
	submit(m, "/export")
	files, _ := filepath.Glob(filepath.Join(rt.Env().CWD(), "larp-*.md"))
	if len(files) != 1 {
		t.Fatalf("exported files %v", files)
	}
	data, _ := os.ReadFile(files[0])
	if !strings.Contains(string(data), "> **Turn limit.** Stopped after 1 turn,") || !strings.HasSuffix(strings.TrimSpace(string(data)), "(maxTurns).") {
		t.Errorf("export lacks the turn-limit note:\n%s", data)
	}
	// Once something is said after it, the note no longer belongs at the end.
	m.limitAt = -1
	submit(m, "/export chat.md")
	if data, _ := os.ReadFile(filepath.Join(rt.Env().CWD(), "chat.md")); strings.Contains(string(data), "Turn limit") {
		t.Errorf("a stale note was exported:\n%s", data)
	}
}

func TestStallStatus(t *testing.T) {
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.running, m.lastEvent = true, time.Now().Add(-45*time.Second)
	m.checkStall()
	if !m.stalled || !strings.Contains(m.status, "no response from the model for 45s") {
		t.Errorf("status %q", m.status)
	}
	m.stalled, m.status = false, ""
	m.activeTools["x"] = nil // a tool running is not the model going quiet
	m.checkStall()
	if m.stalled {
		t.Error("stalled while a tool ran")
	}
	m.running = false
}

// TestCompactionSkippedNotedOnce: an automatic compaction that finds nothing to do is a note, not
// an error, shown once a session; on a small window it says the window is the cause.
func TestCompactionSkippedNotedOnce(t *testing.T) {
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	skip := &contract.ErrorEvent{Message: "Compaction skipped: nothing old enough.", Source: contract.SourceEngine, Code: "compaction_skipped"}
	m.apply(skip)
	m.apply(skip)
	view := plain(m.View().Content)
	if strings.Count(view, "Compaction skipped") != 1 || strings.Contains(view, "✗") {
		t.Errorf("want one note, no error:\n%s", view)
	}
	if note := compactionSkippedNote("x", 4096); !strings.Contains(note, "only 4,096 tokens") || !strings.Contains(note, "-c 32768") {
		t.Errorf("small window: %q", note)
	}
}
