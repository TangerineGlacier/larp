package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func bashResult(t *testing.T, out string, details map[string]any) contract.ToolResult {
	t.Helper()
	d, err := json.Marshal(details)
	if err != nil {
		t.Fatal(err)
	}
	return contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: out}}, Details: d}
}

func TestToolResultSummaries(t *testing.T) {
	zero, one := 0, 1
	many := strings.Repeat("x\n", 400)
	for _, c := range []struct {
		out     string
		details map[string]any
		want    string
		fold    bool
	}{
		{"hello\n", map[string]any{"exitCode": &zero}, "hello · exit 0", true},
		{many, map[string]any{"exitCode": &one}, "400 lines · exit 1", true},
		{many, map[string]any{"timedOut": true}, "400 lines · timed out", true},
		{many, map[string]any{"aborted": true}, "400 lines · aborted", true},
		{many, map[string]any{}, "400 lines · killed", true},
		{"", map[string]any{"exitCode": &zero}, "0 lines · exit 0", false},
	} {
		tr := newToolResult("bash", nil, bashResult(t, c.out, c.details), 5)
		if got := tr.summary(); got != c.want || tr.collapsible() != c.fold {
			t.Errorf("%q: summary %q, collapsible %v; want %q, %v", c.details, got, tr.collapsible(), c.want, c.fold)
		}
	}
	// Expanded output is capped, and points at the full output.
	tr := newToolResult("bash", nil, bashResult(t, many, map[string]any{"exitCode": &zero, "fullOutputPath": "/tmp/out.txt"}), 0)
	full := plain(tr.full(80))
	if lines := strings.Count(full, "\n"); lines != expandedLines+1 || !strings.Contains(full, "… 100 more lines") || !strings.Contains(full, "/tmp/out.txt") {
		t.Errorf("expanded: %d lines\n%s", lines, full[len(full)-200:])
	}
	// A one-line result of another tool has nothing more to show.
	if tr := newToolResult("ls", nil, bashResult(t, "a.go", nil), 0); tr.collapsible() {
		t.Error("a one-line ls result is collapsible")
	}
	if tr := newToolResult("read", nil, bashResult(t, "1\n2\n3", nil), 0); !tr.collapsible() || !strings.Contains(plain(tr.full(80)), "    3") {
		t.Error("a three-line read result")
	}
	for in, want := range map[string]string{
		"a\nb\n\n[exit code: 0]": "a\nb", "[exit code: 1]": "", "plain\n": "plain\n", "x\n[not status": "x\n[not status",
	} {
		if got := withoutStatus(in); got != want {
			t.Errorf("withoutStatus(%q) = %q, want %q", in, got, want)
		}
	}
	if got := lastLines("a\n\nb\nc\n \nd\n", 3); strings.Join(got, ",") != "b,c,d" {
		t.Errorf("lastLines %q", got)
	}
}

func TestExpandCollapseAndScroll(t *testing.T) {
	defer verifyNoLeaks(t)
	var turns []larptest.TurnScript
	for i := range 6 {
		turns = append(turns, larptest.Turn().ToolCall("bash", fmt.Sprintf(`{"command":"seq 1 %d"}`, 30+i)).Build())
	}
	turns = append(turns, larptest.Turn().Text("done").Build())
	rt := newRuntime(t, larptest.NewMockProvider(turns...), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	submit(m, "go")
	drainRun(t, m)

	m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	if !m.hasCollapsible() || !strings.Contains(plain(m.View().Content), "^o expand") {
		t.Error("no ctrl+o hint")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	collapsed := plain(m.transcript(100))
	if !strings.Contains(collapsed, "30 lines · exit 0") || strings.Contains(collapsed, "    17") {
		t.Fatalf("not collapsed:\n%s", collapsed)
	}
	// ctrl+o opens the latest one only, and again closes it.
	m.Update(press("ctrl+o"))
	open := 0
	for _, b := range m.blocks {
		if b.open {
			open++
		}
	}
	if open != 1 || !strings.Contains(plain(m.transcript(100)), "    35") {
		t.Fatalf("ctrl+o: %d open", open)
	}
	m.Update(press("ctrl+o"))
	if strings.Contains(plain(m.transcript(100)), "    35") {
		t.Error("ctrl+o did not close it")
	}

	// Scrolled up to the third result: /expand grows the two above it, and the same
	// line stays at the top of the window.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 12}) // short enough to scroll
	m.view.GotoBottom()
	lines := strings.Split(plain(m.transcript(100)), "\n")
	target := -1
	for i, l := range lines {
		if strings.Contains(l, "32 lines · exit 0") {
			target = i
		}
	}
	m.view.SetYOffset(target)
	if m.view.AtBottom() || m.view.YOffset() != target {
		t.Fatalf("could not scroll to line %d (offset %d)", target, m.view.YOffset())
	}
	submit(m, "/expand")
	if !strings.Contains(m.status, "expanded 6 blocks") {
		t.Errorf("status %q", m.status)
	}
	top := strings.Split(plain(m.view.View()), "\n")[0]
	if !strings.Contains(top, "32 lines · exit 0") {
		t.Errorf("scroll position lost: top line %q", top)
	}
	submit(m, "/collapse")
	if !strings.Contains(m.status, "collapsed 6 blocks") || strings.Contains(plain(m.transcript(100)), "    17") {
		t.Errorf("/collapse: %q", m.status)
	}
	submit(m, "/collapse")
	if m.status != "nothing to collapse" {
		t.Errorf("second /collapse: %q", m.status)
	}

	// Resumed: the same folded results, and they open.
	again := newTUIModel(context.Background(), rt, nil)
	defer again.close()
	again.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	if v := plain(again.transcript(100)); !strings.Contains(v, "35 lines · exit 0") {
		t.Errorf("resumed:\n%s", v)
	}
	again.Update(press("ctrl+o"))
	if !strings.Contains(plain(again.transcript(100)), "    35") {
		t.Error("resumed result does not open")
	}
}

func TestBashProgressShowsLatestLines(t *testing.T) {
	out := renderToolProgressLines([]string{"one", "two", "three"}, 40)
	if lines := strings.Split(plain(out), "\n"); len(lines) != 3 || !strings.HasPrefix(lines[0], "  ⎿ one") || lines[2] != "    three" {
		t.Errorf("progress:\n%s", plain(out))
	}
	if !strings.Contains(plain(renderToolProgressLines(nil, 40)), "…") {
		t.Error("empty progress")
	}
}
