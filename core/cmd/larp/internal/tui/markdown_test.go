package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMarkdownRenderer(t *testing.T) {
	md := newMarkdownRenderer(80)

	src := `# Heading

Paragraph with **bold** and ` + "`inline`" + ` text.

- item one
- item two

> quoted line

| Col A | Col B |
| ----- | ----- |
| 1     | 2     |

---`

	out := md.Render(src)
	text := plain(out)
	for _, want := range []string{"Heading", "bold", "inline", "item one", "quoted line", "Col A", "1"} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered markdown missing %q:\n%s", want, text)
		}
	}
	if strings.HasSuffix(out, "\n") {
		t.Errorf("rendered markdown should trim trailing newlines")
	}

	if got := md.Render("   "); got != "   " {
		t.Errorf("whitespace-only input should pass through unchanged, got %q", got)
	}
}

func TestMarkdownRendererWidthAndResize(t *testing.T) {
	md := newMarkdownRenderer(30)
	long := "This is a fairly long paragraph that should wrap cleanly within thirty columns."
	narrow := md.Render(long)
	if strings.Count(narrow, "\n") < 1 {
		t.Errorf("expected wrapping at width 30, got single line: %q", narrow)
	}

	md.SetWidth(120)
	wide := md.Render(long)
	if strings.Count(wide, "\n") >= strings.Count(narrow, "\n") {
		t.Errorf("expected fewer lines at width 120 than 30: wide=%d narrow=%d",
			strings.Count(wide, "\n"), strings.Count(narrow, "\n"))
	}
}

func TestTUIStreamingMarkdown(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("# Title\n\n- bullet").Build())
	rt := newRuntime(t, p, "")

	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// Simulate streaming delta before MessageEnd.
	m.apply(&contract.TextDelta{Delta: "# Streamed\n\n**bold**"})
	m.refresh()
	if !strings.Contains(m.View().Content, "Streamed") || !strings.Contains(m.View().Content, "bold") {
		t.Errorf("streaming view missing rendered markdown:\n%s", m.View().Content)
	}

	// Simulate resize re-rendering stored markdown lines.
	m.apply(&contract.MessageEnd{
		Message: &contract.AssistantMessage{
			Content: contract.Blocks{&contract.TextBlock{Text: "Word1 Word2 Word3 Word4 Word5 Word6 Word7 Word8"}},
		},
	})
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 24})
	md := 0
	for _, b := range m.blocks {
		if b.kind == kindMarkdown {
			md++
		}
	}
	if md != 1 {
		t.Errorf("expected 1 markdown block, got %d", md)
	}
}
