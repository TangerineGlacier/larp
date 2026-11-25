package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func details(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// renderPlain renders a diff without colour, one string per line, trailing spaces trimmed.
func renderPlain(d *toolDiff, width, maxLines int) []string {
	lines := strings.Split(plain(d.render(width, maxLines)), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}

func TestDiffEdit(t *testing.T) {
	diff := "--- a/greet.go\n+++ b/greet.go\n@@ -5,4 +5,4 @@\n func main() {\n \tname := \"world\"\n-\tfmt.Println(\"Helo, \" + name)\n+\tfmt.Printf(\"Hello, %s!\\n\", name)\n }\n"
	d := diffFor("edit", nil, details(t, map[string]any{"path": "greet.go", "diff": diff}))
	if d == nil {
		t.Fatal("no diff for an edit")
	}
	want := []string{
		`    5   func main() {`,
		`    6       name := "world"`,
		`    7 -     fmt.Println("Helo, " + name)`,
		`    7 +     fmt.Printf("Hello, %s!\n", name)`,
		`    8   }`,
	}
	if got := renderPlain(d, 80, diffPreviewLines); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("edit diff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Narrow: long lines are cut, never wrapped, so the gutter stays aligned.
	for _, l := range renderPlain(d, 30, diffPreviewLines) {
		if w := len([]rune(l)); w > 30 {
			t.Errorf("line wider than 30 (%d): %q", w, l)
		}
	}
	if got := renderPlain(d, 30, diffPreviewLines)[3]; !strings.HasSuffix(got, "…") {
		t.Errorf("long line not cut with …: %q", got)
	}
}

func TestDiffHunksGapsAndNumbers(t *testing.T) {
	diff := "--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n-a\n+A\n b\n@@ -98,2 +98,3 @@\n y\n+inserted\n z\n\\ No newline at end of file\n"
	d := diffFor("edit", nil, details(t, map[string]any{"diff": diff}))
	got := renderPlain(d, 80, 0)
	want := []string{
		`      1 - a`,
		`      1 + A`,
		`      2   b`,
		`      ⋮`,
		`     98   y`,
		`     99 + inserted`,
		`    100   z`,
		`          No newline at end of file`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("multi-hunk diff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDiffCapsTruncatedAndFuzzy(t *testing.T) {
	var b strings.Builder
	b.WriteString("--- a/x\n+++ b/x\n@@ -1,0 +1,30 @@\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "+line %d\n", i)
	}
	b.WriteString("[diff truncated]\n")
	d := diffFor("edit", nil, details(t, map[string]any{"diff": b.String(), "diffTruncated": true, "fuzzyMatch": true}))
	got := renderPlain(d, 120, diffPreviewLines)
	if len(got) != diffPreviewLines+1 {
		t.Fatalf("%d lines, want %d diff lines and a note:\n%s", len(got), diffPreviewLines, strings.Join(got, "\n"))
	}
	note := got[len(got)-1]
	for _, want := range []string{"… 10 more lines", "diff truncated by the tool", "fuzzy match"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q lacks %q", note, want)
		}
	}
	if strings.Contains(strings.Join(got, "\n"), "[diff truncated]") {
		t.Error("the tool's marker is shown as a diff line")
	}
}

func TestDiffWrite(t *testing.T) {
	// A new file: its content, from the call's arguments, as additions numbered from 1.
	args := details(t, map[string]any{"path": "n.go", "content": "package n\n\tvar x = 1\n"})
	d := diffFor("write", args, details(t, map[string]any{"path": "n.go", "created": true, "lines": 2}))
	if d == nil || !d.created {
		t.Fatalf("new file: %+v", d)
	}
	want := []string{`    1 + package n`, `    2 +     var x = 1`}
	if got := renderPlain(d, 80, 0); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("new file:\n%s", strings.Join(got, "\n"))
	}
	// An overwrite: its diff. An overwrite with the same content: nothing.
	over := diffFor("write", args, details(t, map[string]any{"diff": "--- a/n.go\n+++ b/n.go\n@@ -1 +1 @@\n-old\n+new\n"}))
	if got := renderPlain(over, 80, 0); strings.Join(got, "|") != "    1 - old|    1 + new" {
		t.Errorf("overwrite: %q", got)
	}
	if d := diffFor("write", args, details(t, map[string]any{"created": false})); d != nil {
		t.Errorf("unchanged overwrite has a diff: %+v", d)
	}
	// Other tools, bad details and errors show none.
	if diffFor("bash", nil, details(t, map[string]any{"diff": "x"})) != nil || diffFor("edit", nil, json.RawMessage("nope")) != nil {
		t.Error("diff for a tool that has none")
	}
	if out := renderToolResult(true, "edit failed", 0, over, 80); strings.Contains(plain(out), "+ new") {
		t.Error("a failed call shows a diff")
	}
}

func TestToolStartShowsPathForEdits(t *testing.T) {
	line := plain(renderToolStart("write", details(t, map[string]any{"path": "a.go", "content": "secret body"}), 80))
	if !strings.Contains(line, "a.go") || strings.Contains(line, "secret body") {
		t.Errorf("write call line %q", line)
	}
	line = plain(renderToolStart("edit", details(t, map[string]any{"path": "a.go", "edits": []any{map[string]string{}, map[string]string{}}}), 80))
	if !strings.Contains(line, "a.go (2 edits)") {
		t.Errorf("edit call line %q", line)
	}
}

func TestTranscriptShowsDiffsLiveAndResumed(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"g.go","content":"package g\n\nvar name = \"Helo\"\n"}`).Build(),
		larptest.Turn().ToolCall("edit", `{"path":"g.go","edits":[{"oldText":"\"Helo\"","newText":"\"Hello\""}]}`).Build(),
		larptest.Turn().Text("fixed").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	submit(m, "fix it")
	drainRun(t, m)

	live := plain(m.transcript(100))
	for _, want := range []string{`1 + package g`, `3 + var name = "Helo"`, `3 - var name = "Helo"`, `3 + var name = "Hello"`} {
		if !strings.Contains(live, want) {
			t.Errorf("live transcript lacks %q:\n%s", want, live)
		}
	}
	if len(m.toolArgs) != 0 {
		t.Errorf("tool arguments kept after the run: %d", len(m.toolArgs))
	}

	// The same session, resumed: the same diffs.
	resumed := newTUIModel(context.Background(), rt, nil)
	defer resumed.close()
	again := plain(resumed.transcript(100))
	for _, want := range []string{`1 + package g`, `3 - var name = "Helo"`, `3 + var name = "Hello"`} {
		if !strings.Contains(again, want) {
			t.Errorf("resumed transcript lacks %q:\n%s", want, again)
		}
	}
}
