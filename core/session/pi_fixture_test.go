package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// describe is one short string per message, the same strings scripts/pi-compat/check.mjs prints for pi's
// reading of a file, so the two can be compared.
func describe(m contract.Message) string {
	text := func(bs contract.Blocks) string {
		var sb strings.Builder
		for _, b := range bs {
			if t, ok := b.(*contract.TextBlock); ok {
				sb.WriteString(t.Text)
			}
		}
		return sb.String()
	}
	switch m := m.(type) {
	case *contract.SystemMessage:
		var names, tools []string
		for _, s := range m.Sections {
			names = append(names, s.Name)
		}
		for _, t := range m.ToolsAdded {
			tools = append(tools, t.Name)
		}
		return "system:" + strings.Join(names, ",") + "|" + strings.Join(tools, ",")
	case *contract.CompactionSummaryMessage:
		return "compactionSummary:" + m.Summary
	case *contract.BranchSummaryMessage:
		return "branchSummary:" + m.Summary
	case *contract.BashExecutionMessage:
		return "bashExecution:" + m.Command
	case *contract.CustomMessage:
		return "custom:" + text(m.Content)
	case *contract.UserMessage:
		return "user:" + text(m.Content)
	case *contract.AssistantMessage:
		return "assistant:" + text(m.Content)
	case *contract.ToolResultMessage:
		return "toolResult:" + text(m.Content)
	}
	return "?"
}

func describeAll(msgs contract.Messages) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = describe(m)
	}
	return out
}

// testdata/pi/session_v3.jsonl is a session shaped as pi writes one (its types in
// packages/coding-agent/src/core/session-manager.ts and packages/ai/src/types.ts, pi ab74d4624): a system
// message with sections, thinking blocks with signatures, a user-run bash command, a custom message, labels
// and a session name, a branch summary, a context edit, and a compaction with a system snapshot.
func TestLoadsPiShapedSession(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "pi", "session_v3.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	folder := filepath.Join(dir, "sessions", cwdSlug("/Users/me/proj")) // where a store lists sessions from
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(folder, "20261112T100000Z_0192f3a1.jsonl")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st := NewJSONL(dir, Options{})
	s, err := st.OpenFile(bg, p)
	if err != nil {
		t.Fatal(err)
	}
	if w := Warnings(s); w != nil {
		t.Fatalf("warnings reading a pi session: %v", w)
	}
	if h := s.Header(); h.Version != 3 || h.CWD != "/Users/me/proj" || h.Timestamp.Time().Format("2006-01-02T15:04:05.000Z") != "2026-11-12T10:00:00.000Z" {
		t.Errorf("header %+v", h)
	}
	kinds := map[string]int{}
	for _, e := range s.Entries() {
		kinds[e.EntryType()]++
		if u, ok := e.(*contract.UnknownEntry); ok {
			t.Errorf("entry %s of type %q was not understood", u.ID, u.Kind)
		}
	}
	if len(s.Entries()) != 17 || kinds["message"] != 8 || kinds["compaction"] != 1 || kinds["context_edit"] != 1 {
		t.Errorf("%d entries, kinds %v", len(s.Entries()), kinds)
	}

	c, err := s.Context()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"system:preamble,project_context|read,bash",
		"compactionSummary:## Goal\nFix the failing parser test.\n\n## Progress\nThe argument order was wrong; the test passes.",
		"assistant:The test had the wrong argument order.", // edited by the context_edit entry
		"bashExecution:go test ./...",
		"custom:Remember: small diffs.",
		"branchSummary:Tried reordering arguments in the test; reverted.",
		"user:now add a regression test", // string content
		"user:also run the linter",
	}
	got := describeAll(c.Messages)
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("context\n got %q\nwant %q", got, want)
	}
	if c.Model == nil || c.Model.Provider != "anthropic" || c.Model.Model != "claude-opus-4-5" || c.ThinkingLevel != "medium" {
		t.Errorf("model %+v level %q", c.Model, c.ThinkingLevel)
	}
	// Messages written by pi have no id; the session gives them their entry's.
	if id := c.Messages[2].MessageID(); id != "a1000007" {
		t.Errorf("projected assistant id %q", id)
	}
	cs := c.Messages[1].(*contract.CompactionSummaryMessage)
	if cs.ID != "a1000010" || cs.TokensBefore != 5980 || cs.Timestamp != 1794477631000 {
		t.Errorf("compaction summary %+v", cs)
	}
	if am := c.Messages[2].(*contract.AssistantMessage); am.StopReason != contract.StopEndTurn || am.Usage.TotalTokens != 5940 || am.API != "anthropic-messages" {
		t.Errorf("assistant %+v", am)
	}
	// The listing reads pi's session_info and counts message entries.
	list, err := st.List(bg, contract.ListFilter{})
	if err != nil || len(list) != 1 || list[0].Name != "Fix parser test" || list[0].FirstUserText != "fix the failing test in parser.go" || list[0].MessageCount != 8 {
		t.Errorf("list %+v (%v)", list, err)
	}
}

// Appending to a pi session leaves pi's lines exactly as they were.
func TestAppendingToAPiSessionKeepsItsLines(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join("testdata", "pi", "session_v3.jsonl"))
	dir := t.TempDir()
	p := filepath.Join(dir, "pi.jsonl")
	_ = os.WriteFile(p, data, 0o600)
	s, err := NewJSONL(dir, Options{}).OpenFile(bg, p)
	if err != nil {
		t.Fatal(err)
	}
	mustAppend(t, s, user("and then?"))
	after, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(after), string(data)) {
		t.Error("appending rewrote the lines pi wrote")
	}
	lines := strings.Split(strings.TrimSpace(string(after)), "\n")
	var last map[string]any
	_ = jsonUnmarshal(lines[len(lines)-1], &last)
	if last["parentId"] != "a1000011" { // continues from pi's leaf
		t.Errorf("new entry attaches to %v", last["parentId"])
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
