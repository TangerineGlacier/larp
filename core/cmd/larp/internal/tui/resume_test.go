package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// timings are left out of the comparison: they are measured live and recorded to the
// millisecond, and the reasoning time is not recorded at all.
var timings = regexp.MustCompile(` · \d+ms| for \d+\.\ds`)

func TestResumeRendersLikeTheLiveRun(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().Thinking("plan: write, then check", "sig").Text("Writing it.").
			ToolCall("write", `{"path":"a.txt","content":"one\ntwo\n"}`).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"cat a.txt"}`).ToolCall("ls", `{}`).Build(),
		larptest.Turn().Text("All done: **two** lines.").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	submit(m, "make a file")
	drainRun(t, m)
	submit(m, "/expand") // opened blocks must match too
	live := timings.ReplaceAllString(plain(m.transcript(100)), "")

	again := newTUIModel(context.Background(), rt, nil)
	defer again.close()
	again.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	again.openAll(true)
	resumed := timings.ReplaceAllString(plain(again.transcript(100)), "")

	if live != resumed {
		ll, rl := strings.Split(live, "\n"), strings.Split(resumed, "\n")
		for i := range max(len(ll), len(rl)) {
			var a, b string
			if i < len(ll) {
				a = ll[i]
			}
			if i < len(rl) {
				b = rl[i]
			}
			if a != b {
				t.Errorf("line %d differs:\n live    %q\n resumed %q", i, a, b)
				break
			}
		}
		t.Logf("live:\n%s\nresumed:\n%s", live, resumed)
	}
	for _, want := range []string{"⏺ write  a.txt", "⏺ bash", "⏺ ls", "1 + one", "▾ Thought"} {
		if !strings.Contains(resumed, want) {
			t.Errorf("resumed lacks %q", want)
		}
	}
}

func TestResumeCallWithoutResult(t *testing.T) {
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.blocks = nil
	m.seedHistory(contract.Messages{
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "go"}}},
		&contract.AssistantMessage{Content: contract.Blocks{&contract.ToolCallBlock{ID: "c1", Name: "bash", Args: []byte(`{"command":"sleep 99"}`)}}},
	})
	if v := plain(m.transcript(80)); !strings.Contains(v, "⏺ bash") || !strings.Contains(v, "no result (the run stopped first)") {
		t.Errorf("unanswered call:\n%s", v)
	}
}
