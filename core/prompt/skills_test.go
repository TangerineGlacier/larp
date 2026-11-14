package prompt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skillMD(name, desc string, extra ...string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n" + strings.Join(extra, "\n") + "\n---\n# " + name + "\n\nDo the thing.\n"
}

// A repository with project skills in its root and in the working directory, and a home with
// user skills.
func skillFixture(t *testing.T) (contract.PromptContext, string, string) {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(repo, "pkg")
	writeFile(t, filepath.Join(repo, ".agents/skills/release/SKILL.md"), skillMD("release", "Cut a release."))
	writeFile(t, filepath.Join(repo, ".agents/skills/release/notes/SKILL.md"), skillMD("nested", "Never found: release/ is a skill root."))
	writeFile(t, filepath.Join(repo, ".agents/skills/group/pdf/SKILL.md"), skillMD("pdf", "Work with PDFs."))
	writeFile(t, filepath.Join(repo, ".agents/skills/quick.md"), "---\ndescription: A loose skill file.\n---\nbody")
	writeFile(t, filepath.Join(repo, ".agents/skills/notes.md"), "no front matter: not a skill")
	writeFile(t, filepath.Join(repo, ".agents/skills/.hidden/SKILL.md"), skillMD("hidden", "Skipped."))
	writeFile(t, filepath.Join(repo, ".agents/skills/node_modules/x/SKILL.md"), skillMD("dep", "Skipped."))
	writeFile(t, filepath.Join(repo, ".agents/skills/broken/SKILL.md"), "---\nname: broken\n")
	writeFile(t, filepath.Join(repo, ".agents/skills/nodesc/SKILL.md"), "---\nname: nodesc\n---\n")
	writeFile(t, filepath.Join(cwd, ".agents/skills/local/SKILL.md"), skillMD("local", "Only here.", "disable-model-invocation: true"))
	writeFile(t, filepath.Join(home, "skills/pdf/SKILL.md"), skillMD("pdf", "The user's PDF skill wins."))
	writeFile(t, filepath.Join(home, "skills/Bad_Name/SKILL.md"), "---\ndescription: |\n  Multi-line\n  description.\n---\n")
	env, err := execenv.NewLocal(cwd)
	if err != nil {
		t.Fatal(err)
	}
	return contract.PromptContext{Env: env, CWD: cwd, GlobalDir: home, Tools: []contract.ToolSpec{{Name: "read"}}}, repo, home
}

func TestDiscoverSkills(t *testing.T) {
	pc, repo, home := skillFixture(t)
	var warnings []string
	skills := DiscoverSkills(context.Background(), pc, func(m string) { warnings = append(warnings, m) })
	got := map[string]Skill{}
	var names []string
	for _, s := range skills {
		got[s.Name] = s
		names = append(names, s.Name)
	}
	// User skills first, then the repository root's, then the working directory's; each directory in
	// name order.
	if strings.Join(names, ",") != "Bad_Name,pdf,quick,release,local" {
		t.Errorf("skills %v", names)
	}
	if p := got["pdf"]; !p.Global || p.Path != filepath.Join(home, "skills/pdf/SKILL.md") || p.Description != "The user's PDF skill wins." {
		t.Errorf("pdf %+v", p)
	}
	if r := got["release"]; r.Dir != filepath.Join(repo, ".agents/skills/release") || r.Global {
		t.Errorf("release %+v", r)
	}
	if !got["local"].DisableModelInvocation || got["Bad_Name"].Description != "Multi-line\ndescription." {
		t.Errorf("local %+v, Bad_Name %+v", got["local"], got["Bad_Name"])
	}
	joined := strings.Join(warnings, "\n")
	for _, w := range []string{"same name", "not closed", "description is required", "lowercase"} {
		if !strings.Contains(joined, w) {
			t.Errorf("no warning containing %q in:\n%s", w, joined)
		}
	}
}

func TestSkillsSection(t *testing.T) {
	pc, _, _ := skillFixture(t)
	parts, err := Build(context.Background(), pc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var text string
	for _, p := range parts {
		names = append(names, p.Name)
		if p.Name == "skills" {
			text = p.Text
		}
	}
	if i, j := indexOf(names, "skills"), indexOf(names, "env"); i < 0 || j != i+1 {
		t.Errorf("sections %v", names)
	}
	if !strings.Contains(text, "<name>release</name>") || !strings.Contains(text, "Use the read tool") || strings.Contains(text, "<name>local</name>") {
		t.Errorf("skills section:\n%s", text)
	}
	if parts, _ := Build(context.Background(), pc, Options{NoSkills: true}); indexOf(sectionNames(parts), "skills") >= 0 {
		t.Error("NoSkills still added skills")
	}
	pc.Tools = []contract.ToolSpec{{Name: "bash"}}
	if s := skillsText(DiscoverSkills(context.Background(), pc, nil), pc.Tools); !strings.Contains(s, "Use bash") {
		t.Error("bash wording")
	}
	if s := skillsText([]Skill{{Name: "a<b", Description: `"x" & 'y'`, Path: "/p"}}, nil); !strings.Contains(s, "a&lt;b") || !strings.Contains(s, "&quot;x&quot; &amp; &apos;y&apos;") || !strings.Contains(s, "Load a skill's file") {
		t.Errorf("escaping:\n%s", s)
	}
	if skillsText([]Skill{{Name: "x", DisableModelInvocation: true}}, nil) != "" {
		t.Error("only hidden skills still gave a section")
	}
}

func sectionNames(parts []contract.Section) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p.Name)
	}
	return out
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

// Adding or editing a skill rebuilds the cached prompt; nothing else does.
func TestSkillsInvalidateTheCache(t *testing.T) {
	pc, repo, _ := skillFixture(t)
	c := NewCache(Options{})
	ctx := context.Background()
	first, _ := c.Build(ctx, pc)
	if _, err := c.Build(ctx, pc); err != nil || c.builds != 1 {
		t.Fatalf("builds %d", c.builds)
	}
	writeFile(t, filepath.Join(repo, ".agents/skills/new/SKILL.md"), skillMD("new", "Just added."))
	second, _ := c.Build(ctx, pc)
	if c.builds != 2 || len(second) != len(first) || !strings.Contains(sectionText(second, "skills"), "<name>new</name>") {
		t.Errorf("builds %d, skills:\n%s", c.builds, sectionText(second, "skills"))
	}
}

func sectionText(parts []contract.Section, name string) string {
	for _, p := range parts {
		if p.Name == name {
			return p.Text
		}
	}
	return ""
}

func TestExpandSkillCommand(t *testing.T) {
	pc, _, _ := skillFixture(t)
	ctx := context.Background()
	skills := DiscoverSkills(ctx, pc, nil)
	out, ok, err := ExpandSkillCommand(ctx, "/skill:release v1.2.0 please", skills, pc.Env)
	if err != nil || !ok || !strings.HasPrefix(out, `<skill name="release"`) || !strings.Contains(out, "Do the thing.") ||
		strings.Contains(out, "description:") || !strings.HasSuffix(out, "</skill>\n\nv1.2.0 please") {
		t.Errorf("%v %v\n%s", ok, err, out)
	}
	if out, ok, _ := ExpandSkillCommand(ctx, "/skill:pdf", skills, pc.Env); !ok || !strings.HasSuffix(out, "</skill>") || !strings.Contains(out, "References are relative to") {
		t.Errorf("global skill:\n%s", out)
	}
	for _, text := range []string{"/skill:unknown x", "plain text"} {
		if out, ok, err := ExpandSkillCommand(ctx, text, skills, pc.Env); ok || err != nil || out != text {
			t.Errorf("%q: %q %v %v", text, out, ok, err)
		}
	}
	gone := []Skill{{Name: "gone", Path: filepath.Join(t.TempDir(), "SKILL.md"), Global: true}}
	if _, _, err := ExpandSkillCommand(ctx, "/skill:gone", gone, nil); err == nil {
		t.Error("an unreadable skill expanded")
	}
}

func TestParseFrontMatter(t *testing.T) {
	fm, body, err := parseFrontMatter("\ufeff---\r\nname: x # comment\r\ndescription: 'it''s'\r\nquoted: \"a \\\"b\\\"\"\r\nfolded: >\r\n  one\r\n  two\r\nnested:\r\n  key: v\r\n---\r\nbody\r\n")
	if err != nil || fm["name"] != "x" || fm["description"] != "it's" || fm["quoted"] != `a "b"` || fm["folded"] != "one two" || fm["key"] != "" || body != "body\n" {
		t.Errorf("%q %q %v", fm, body, err)
	}
	if fm, body, err := parseFrontMatter("# no front matter"); err != nil || len(fm) != 0 || body != "# no front matter" {
		t.Errorf("%v %q %v", fm, body, err)
	}
	if _, _, err := parseFrontMatter("---\nnot a pair\n---\n"); err == nil {
		t.Error("a line without a colon was accepted")
	}
}
