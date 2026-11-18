package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestHighlightCodeAndLineNumbers(t *testing.T) {
	src := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}"
	rendered, lang := highlightCode(src, "go", true)
	if lang != "go" {
		t.Errorf("expected lang go, got %q", lang)
	}
	for _, want := range []string{" 1 │", " 5 │", "package", "main"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("highlighted output missing %q:\n%s", want, rendered)
		}
	}
}

func TestHighlightCodeLanguageDetection(t *testing.T) {
	goCode := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(42)\n}\n"
	_, lang := highlightCode(goCode, "", true)
	if lang == "" || lang == "text" {
		t.Errorf("expected language detection to identify non-text language, got %q", lang)
	}
}

func TestHighlightLongCodeBlock(t *testing.T) {
	var lines []string
	for i := 1; i <= 120; i++ {
		lines = append(lines, fmt.Sprintf("x_%d := %d", i, i))
	}
	rendered, _ := highlightCode(strings.Join(lines, "\n"), "go", true)
	if !strings.Contains(rendered, "  1 │") || !strings.Contains(rendered, "120 │") {
		t.Errorf("expected 3-digit aligned line numbers for 120-line block:\n%s", rendered)
	}
}

func TestSplitFencedCodeBlocksStreaming(t *testing.T) {
	src := "Intro\n```python\ndef add(a, b):\n    return a + b\n```\nMiddle\n~~~sh\necho streaming"
	replaced, blocks := splitFencedCodeBlocks(src)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	if blocks[0].lang != "python" || !strings.Contains(blocks[0].code, "return a + b") {
		t.Errorf("unexpected block 0: %+v", blocks[0])
	}
	if blocks[1].lang != "sh" || blocks[1].code != "echo streaming" {
		t.Errorf("unexpected streaming block 1: %+v", blocks[1])
	}
	if !strings.Contains(replaced, codePlaceholder(0)) || !strings.Contains(replaced, codePlaceholder(1)) {
		t.Errorf("placeholders missing in %q", replaced)
	}
}

func TestTUICopyCodeBlockToClipboard(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	a, err := agent.New(agent.Options{Provider: p})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := newTUIModel(context.Background(), a, nil, nil, nil)
	defer m.sub.Close()

	var copied string
	m.copyFn = func(s string) error {
		copied = s
		return nil
	}

	// Copy when no code blocks exist.
	if cmd := m.copyCodeBlock(0); cmd != nil || m.status != "no code blocks to copy" {
		t.Fatalf("expected no code blocks status, got %q", m.status)
	}

	msgMd := "First:\n```go\nfmt.Println(1)\n```\nSecond:\n```sh\necho two\n```"
	m.apply(&contract.MessageEnd{
		Message: &contract.AssistantMessage{
			Content: contract.Blocks{&contract.TextBlock{Text: msgMd}},
		},
	})
	m.refresh()

	// ctrl+y copies the latest code block (#2).
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected clipboard command from ctrl+y")
	}
	// Execute batch commands and deliver clipboardCopiedMsg.
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub != nil {
				if msg := sub(); msg != nil {
					m.Update(msg)
				}
			}
		}
	}
	if copied != "echo two" {
		t.Errorf("expected latest block %q, got %q", "echo two", copied)
	}
	if !strings.Contains(m.status, "copied code #2") {
		t.Errorf("unexpected status %q", m.status)
	}

	// /copy 1 copies block #1.
	m.input.SetValue("/copy 1")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub != nil {
				if msg := sub(); msg != nil {
					m.Update(msg)
				}
			}
		}
	}
	if copied != "fmt.Println(1)" {
		t.Errorf("expected block #1 %q, got %q", "fmt.Println(1)", copied)
	}
}
