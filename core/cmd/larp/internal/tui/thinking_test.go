package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestThinkingStreamsThenCollapses(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().Thinking("first I plan\nthen I list the files\nthen I read them\nthen I answer\nfinally I stop", "sig").
			Text("Looking.").ToolCall("ls", `{}`).Build(),
		larptest.Turn().RedactedThinking("opaque").Text("Done.").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	submit(m, "go")

	// Live: deltas until the text starts show the reasoning's latest lines.
	sawLive := false
	for m.running {
		msg := m.sub.Next()()
		m.Update(msg)
		if m.think.text.Len() > 0 && m.stream.Len() == 0 {
			view := plain(m.View().Content)
			if strings.Contains(view, "✻ Thinking…") {
				sawLive = true
				if strings.Contains(view, "first I plan") && strings.Contains(view, "finally I stop") {
					t.Errorf("more than %d reasoning lines while streaming:\n%s", thinkingPreviewLines, view)
				}
			}
		}
	}
	if !sawLive {
		t.Error("reasoning never showed while streaming")
	}

	view := plain(m.transcript(100))
	for _, want := range []string{"▸ Thought", "first I plan", "Looking.", "⏺ ls", "▸ Thinking (hidden by the provider)", "Done."} {
		if !strings.Contains(view, want) {
			t.Errorf("transcript lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "then I read them") {
		t.Errorf("finished reasoning is not collapsed:\n%s", view)
	}
	if strings.Index(view, "▸ Thought") > strings.Index(view, "Looking.") {
		t.Error("reasoning shows after the reply")
	}

	// The reasoning block opens whole; the redacted one has nothing to open.
	var thought, hidden *block
	for _, b := range m.blocks {
		out := plain(b.view(100))
		switch {
		case strings.Contains(out, "▸ Thought ·"):
			thought = b
		case strings.Contains(out, "hidden by the provider"):
			hidden = b
		}
	}
	if thought == nil || !thought.collapsible() || hidden == nil || hidden.collapsible() {
		t.Fatalf("collapsible: thought %v, hidden %v", thought, hidden)
	}
	thought.open = true
	if out := plain(thought.view(100)); !strings.Contains(out, "▾ Thought") || !strings.Contains(out, "finally I stop") {
		t.Errorf("opened reasoning:\n%s", out)
	}

	// Resumed: the same collapsed reasoning.
	again := newTUIModel(context.Background(), rt, nil)
	defer again.close()
	if v := plain(again.transcript(100)); !strings.Contains(v, "▸ Thought · first I plan") || !strings.Contains(v, "hidden by the provider") {
		t.Errorf("resumed:\n%s", v)
	}
}

func TestThinkingRenders(t *testing.T) {
	b := &contract.ThinkingBlock{Thinking: "  plan the change\nthen do it  "}
	if got := plain(renderThinkingCollapsed(b, 4200*time.Millisecond, 80)); got != "  ▸ Thought for 4.2s · plan the change" {
		t.Errorf("collapsed %q", got)
	}
	if got := plain(renderThinkingCollapsed(b, 300*time.Millisecond, 80)); !strings.HasPrefix(got, "  ▸ Thought · ") {
		t.Errorf("under a second %q", got)
	}
	if got := plain(renderThinkingCollapsed(&contract.ThinkingBlock{Signature: "x"}, 0, 80)); got != "  ▸ Thinking (hidden by the provider)" {
		t.Errorf("empty %q", got)
	}
	// Narrow: no line wider than the window.
	long := &contract.ThinkingBlock{Thinking: strings.Repeat("a long line of reasoning ", 20)}
	for _, out := range []string{renderThinkingCollapsed(long, 0, 30), renderThinkingFull(long, 0, 30), renderThinkingLive(long.Thinking, 30)} {
		for _, l := range strings.Split(plain(out), "\n") {
			if len([]rune(l)) > 30 {
				t.Errorf("line of %d: %q", len([]rune(l)), l)
			}
		}
	}
	var th thinking
	if th.took() != 0 {
		t.Error("took before anything")
	}
	now := time.Now()
	th.add("x", now)
	th.stop(now.Add(2 * time.Second))
	th.stop(now.Add(5 * time.Second)) // only the first stop counts
	if th.took() != 2*time.Second {
		t.Errorf("took %v", th.took())
	}
}
