package subagent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAgentFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "list.md", "---\nname: list\ndescription: Tools as a list\ntools:\n  - read\n  - \"grep\"\nmodel: tier:small\n---\nBody line.\n\nMore.\n")
	write(t, dir, "flow.md", "---\nname: flow\ndescription: 'Flow tools'\ntools: [read, edit, 'bash']\n---\nx")
	write(t, dir, "csv.md", "---\nname: csv\ndescription: Comma tools\ntools: read, grep, find, ls\n# a comment\n---\nx")
	write(t, dir, "all.md", "---\r\nname: all\r\ndescription: No tools line\r\n---\r\nEverything.")
	write(t, dir, "empty.md", "---\nname: empty\ndescription: Empty tools\ntools:\n---\nx")

	var warnings []string
	got := loadAgents(dir, SourceUser, func(m string) { warnings = append(warnings, m) })
	by := map[string]Agent{}
	for _, a := range got {
		by[a.Name] = a
	}
	if len(warnings) != 0 || len(by) != 5 {
		t.Fatalf("%d agents, warnings %q", len(by), warnings)
	}
	check := func(name string, tools []string, model, prompt string, readOnly bool) {
		t.Helper()
		a := by[name]
		if !slices.Equal(a.Tools, tools) || a.Model != model || a.Prompt != prompt || a.ReadOnly() != readOnly || a.Source != SourceUser || a.Path == "" {
			t.Errorf("%s: %+v", name, a)
		}
	}
	check("list", []string{"read", "grep"}, "tier:small", "Body line.\n\nMore.", true)
	check("flow", []string{"read", "edit", "bash"}, "", "x", false)
	check("csv", []string{"read", "grep", "find", "ls"}, "", "x", true)
	check("all", nil, "", "Everything.", false)
	check("empty", nil, "", "x", false)
	if by["all"].Description != "No tools line" || by["flow"].Description != "Flow tools" {
		t.Errorf("descriptions %q %q", by["all"].Description, by["flow"].Description)
	}
}

func TestBadAgentFilesAreSkippedWithAWarning(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "good.md", "---\nname: good\ndescription: Fine\n---\nx")
	for name, text := range map[string]string{
		"nofront.md":   "just text",
		"unclosed.md":  "---\nname: a\ndescription: b\n",
		"noname.md":    "---\ndescription: b\n---\nx",
		"nodesc.md":    "---\nname: a\n---\nx",
		"badname.md":   "---\nname: has space\ndescription: b\n---\nx",
		"badtool.md":   "---\nname: a\ndescription: b\ntools: read, teleport\n---\nx",
		"badline.md":   "---\nname: a\nno colon here\n---\nx",
		"notmd.txt":    "---\nname: n\ndescription: d\n---\nx",
		"slashname.md": "---\nname: a/b\ndescription: d\n---\nx",
	} {
		write(t, dir, name, text)
	}
	var warnings []string
	got := loadAgents(dir, SourceProject, func(m string) { warnings = append(warnings, m) })
	if len(got) != 1 || got[0].Name != "good" || got[0].Source != SourceProject {
		t.Errorf("agents %+v", got)
	}
	if len(warnings) != 8 {
		t.Errorf("%d warnings: %q", len(warnings), warnings)
	}
	for _, w := range warnings {
		if !strings.Contains(w, "ignored") {
			t.Errorf("warning %q", w)
		}
	}
	if !strings.Contains(strings.Join(warnings, "\n"), `unknown tool "teleport"`) {
		t.Errorf("warnings %q", warnings)
	}
	// A missing directory has no agents, and no warning is needed.
	if got := loadAgents(filepath.Join(dir, "nowhere"), SourceUser, nil); len(got) != 0 {
		t.Errorf("agents %+v", got)
	}
	// A nil warn function is allowed.
	_ = loadAgents(dir, SourceUser, nil)
}

func TestReadOnly(t *testing.T) {
	cases := []struct {
		tools []string
		want  bool
	}{{nil, false}, {[]string{}, true}, {[]string{"read", "ls"}, true}, {[]string{"read", "bash"}, false}, {[]string{"write"}, false}}
	for _, c := range cases {
		if got := (Agent{Tools: c.tools}).ReadOnly(); got != c.want {
			t.Errorf("%v: %v", c.tools, got)
		}
	}
	scouts := builtinAgents()
	if len(scouts) != 1 || scouts[0].Name != DefaultAgent || !scouts[0].ReadOnly() {
		t.Errorf("builtin agents %+v", scouts)
	}
}

func TestEntryOfAndNote(t *testing.T) {
	c := Child{Agent: "scout", ToolCalls: 3, DurationMs: 2500}
	c.Usage.InputTokens, c.Usage.OutputTokens = 10, 5
	if got := c.note(); got != "[scout: 3 tool calls, 15 tokens, 2.5s]" {
		t.Errorf("note %q", got)
	}
	if _, ok := EntryOf(nil); ok {
		t.Error("nil entry")
	}
}
