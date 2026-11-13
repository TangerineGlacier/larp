package prompt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Skill limits from the Agent Skills spec, as pi enforces them (warnings, not refusals).
const (
	maxSkillName        = 64
	maxSkillDescription = 1024
)

// SkillsDir is the directory, inside a project directory or $LARP_HOME, that holds skills.
const SkillsDir = "skills"

// ProjectSkillsDir is where a project keeps its skills, relative to a directory from the repository
// root down to the working directory.
var ProjectSkillsDir = filepath.Join(".agents", SkillsDir)

// Skill is an Agent Skills skill: a SKILL.md (or a loose .md file at the top of a skills directory)
// whose front matter has a description (CORE-086, pi's skills.ts).
type Skill struct {
	// Name is the front matter's name, or the skill's directory name.
	Name        string
	Description string
	// Path is the skill file; Dir is its directory, against which the skill's relative paths resolve.
	Path, Dir string
	// DisableModelInvocation keeps the skill out of the system prompt; it can still be invoked as
	// "/skill:<name>".
	DisableModelInvocation bool
	// Global is true for skills in $LARP_HOME/skills (read from the local disk).
	Global bool
	stat   string // size and modification time, for change detection
}

// skillFS is the file access discovery needs: the local disk for $LARP_HOME, the ExecEnv for the
// project, as for AGENTS.md (D-048).
type skillFS interface {
	readDir(ctx context.Context, dir string) ([]contract.DirEntry, error)
	readFile(ctx context.Context, path string) ([]byte, error)
	stat(ctx context.Context, path string) (*contract.FileStat, error)
}

type envFS struct{ env contract.ExecEnv }

func (f envFS) readDir(ctx context.Context, dir string) ([]contract.DirEntry, error) {
	return f.env.ReadDir(ctx, dir)
}

func (f envFS) readFile(ctx context.Context, path string) ([]byte, error) {
	return f.env.ReadFile(ctx, path)
}

func (f envFS) stat(ctx context.Context, path string) (*contract.FileStat, error) {
	return f.env.Stat(ctx, path)
}

type localFS struct{}

func (localFS) readDir(_ context.Context, dir string) ([]contract.DirEntry, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]contract.DirEntry, 0, len(des))
	for _, de := range des {
		e := contract.DirEntry{Name: de.Name(), Type: contract.TypeOther}
		if fi, err := os.Stat(filepath.Join(dir, de.Name())); err == nil { // follow symlinks, as pi does
			switch {
			case fi.IsDir():
				e.Type = contract.TypeDir
			case fi.Mode().IsRegular():
				e.Type, e.Size = contract.TypeFile, fi.Size()
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func (localFS) readFile(_ context.Context, path string) ([]byte, error) { return os.ReadFile(path) }

func (localFS) stat(_ context.Context, path string) (*contract.FileStat, error) {
	fi, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := &contract.FileStat{Size: fi.Size(), ModTime: fi.ModTime(), Type: contract.TypeOther}
	switch {
	case fi.IsDir():
		st.Type = contract.TypeDir
	case fi.Mode().IsRegular():
		st.Type = contract.TypeFile
	}
	return st, nil
}

// DiscoverSkills finds the skills for pc: $LARP_HOME/skills (pc.GlobalDir) first, then
// .agents/skills in each directory from the repository root down to pc.CWD. A name already taken
// is skipped with a warning, so the first one found wins (user skills over project ones, as in pi).
// Problems are reported to warn and never fail discovery.
func DiscoverSkills(ctx context.Context, pc contract.PromptContext, warn func(string)) []Skill {
	if warn == nil {
		warn = func(string) {}
	}
	var out []Skill
	seen := map[string]string{}
	add := func(skills []Skill) {
		for _, s := range skills {
			if prev, dup := seen[s.Name]; dup {
				if prev != s.Path {
					warn(fmt.Sprintf("Skill %q in %s is skipped: %s has the same name", s.Name, s.Path, prev))
				}
				continue
			}
			seen[s.Name] = s.Path
			out = append(out, s)
		}
	}
	if pc.GlobalDir != "" {
		add(skillsIn(ctx, localFS{}, filepath.Join(pc.GlobalDir, SkillsDir), true, warn))
	}
	if pc.Env == nil || pc.CWD == "" {
		return out
	}
	_, root, err := discover(ctx, contract.PromptContext{Env: pc.Env, CWD: pc.CWD}, []string{})
	if err != nil {
		return out
	}
	cwd := filepath.Clean(pc.CWD)
	dirs := []string{cwd}
	if root != "" {
		dirs = nil
		for dir := cwd; ; dir = filepath.Dir(dir) {
			dirs = append([]string{dir}, dirs...)
			if dir == root || filepath.Dir(dir) == dir {
				break
			}
		}
	}
	for _, dir := range dirs {
		add(skillsIn(ctx, envFS{pc.Env}, filepath.Join(dir, ProjectSkillsDir), false, warn))
	}
	return out
}

// skillsIn loads the skills of one skills directory (pi's loadSkillsFromDir): a directory holding
// SKILL.md is one skill and is not searched further; loose .md files count at the top level only;
// hidden entries and node_modules are skipped.
func skillsIn(ctx context.Context, fsys skillFS, dir string, global bool, warn func(string)) []Skill {
	var out []Skill
	var walk func(dir string, top bool)
	walk = func(dir string, top bool) {
		if ctx.Err() != nil {
			return
		}
		entries, err := fsys.readDir(ctx, dir)
		if err != nil {
			return // a missing directory is the usual case
		}
		for _, e := range entries {
			if e.Name == "SKILL.md" && e.Type == contract.TypeFile {
				if s, ok := loadSkill(ctx, fsys, filepath.Join(dir, e.Name), true, global, warn); ok {
					out = append(out, s)
				}
				return
			}
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name, ".") || e.Name == "node_modules" {
				continue
			}
			p := filepath.Join(dir, e.Name)
			switch {
			case e.Type == contract.TypeDir:
				walk(p, false)
			case top && e.Type == contract.TypeFile && strings.HasSuffix(e.Name, ".md"):
				if s, ok := loadSkill(ctx, fsys, p, false, global, warn); ok {
					out = append(out, s)
				}
			}
		}
	}
	walk(dir, true)
	return out
}

var skillName = regexp.MustCompile(`^[a-z0-9-]+$`)

// loadSkill reads one skill file. A file without a description is not a skill (with a warning
// when it is a SKILL.md); name and length problems are warnings, as in pi.
func loadSkill(ctx context.Context, fsys skillFS, path string, declared, global bool, warn func(string)) (Skill, bool) {
	data, err := fsys.readFile(ctx, path)
	if err != nil {
		warn(fmt.Sprintf("Skipping skill %s: %v", path, err))
		return Skill{}, false
	}
	fm, _, err := parseFrontMatter(string(data))
	if err != nil {
		if declared {
			warn(fmt.Sprintf("Skipping skill %s: %v", path, err))
		}
		return Skill{}, false
	}
	desc := strings.TrimSpace(fm["description"])
	if desc == "" {
		if declared {
			warn(fmt.Sprintf("Skipping skill %s: description is required", path))
		}
		return Skill{}, false
	}
	dir := filepath.Dir(path)
	name := fm["name"]
	switch {
	case name != "":
	case declared:
		name = filepath.Base(dir) // a SKILL.md is named after its directory
	default:
		// A loose file is named after itself. (pi uses the directory here too, which names every
		// loose file "skills".)
		name = strings.TrimSuffix(filepath.Base(path), ".md")
	}
	var problems []string
	if len(name) > maxSkillName {
		problems = append(problems, fmt.Sprintf("name exceeds %d characters", maxSkillName))
	}
	if !skillName.MatchString(name) || strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		problems = append(problems, "name should be lowercase a-z, 0-9 and single inner hyphens")
	}
	if len(desc) > maxSkillDescription {
		problems = append(problems, fmt.Sprintf("description exceeds %d characters", maxSkillDescription))
	}
	for _, p := range problems {
		warn(fmt.Sprintf("Skill %s: %s", path, p))
	}
	s := Skill{Name: name, Description: desc, Path: path, Dir: dir, DisableModelInvocation: fm["disable-model-invocation"] == "true", Global: global}
	if st, err := fsys.stat(ctx, path); err == nil && st != nil {
		s.stat = fmt.Sprintf("%d/%d", st.Size, st.ModTime.UnixNano())
	}
	return s, true
}

// skillsText is the "skills" section: pi's formatSkillsForPrompt (the Agent Skills XML), naming the
// tool that loads a skill. It is "" when no skill is visible to the model.
func skillsText(skills []Skill, tools []contract.ToolSpec) string {
	var visible []Skill
	for _, s := range skills {
		if !s.DisableModelInvocation {
			visible = append(visible, s)
		}
	}
	if len(visible) == 0 {
		return ""
	}
	how := "Load a skill's file when the task matches its description."
	for _, t := range tools {
		if t.Name == "read" {
			how = "Use the read tool to load a skill's file when the task matches its description."
			break
		}
		if t.Name == "bash" {
			how = "Use bash to load a skill's file when the task matches its description."
		}
	}
	var b strings.Builder
	b.WriteString("The following skills provide specialized instructions for specific tasks.\n")
	b.WriteString(how + "\n")
	b.WriteString("Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls.\n\n")
	b.WriteString("<available_skills>\n")
	for _, s := range visible {
		fmt.Fprintf(&b, "  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>\n",
			escapeXML(s.Name), escapeXML(s.Description), escapeXML(s.Path))
	}
	b.WriteString("</available_skills>")
	return b.String()
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func escapeXML(s string) string { return xmlEscaper.Replace(s) }

// SkillCommandPrefix starts a message that invokes a skill: "/skill:<name> [arguments]".
const SkillCommandPrefix = "/skill:"

// ExpandSkillCommand turns "/skill:<name> [arguments]" into the skill's instructions followed by
// the arguments, as pi does. Any other text, or an unknown skill, is returned unchanged with
// ok=false; a skill that cannot be read is an error.
func ExpandSkillCommand(ctx context.Context, text string, skills []Skill, env contract.ExecEnv) (out string, ok bool, err error) {
	if !strings.HasPrefix(text, SkillCommandPrefix) {
		return text, false, nil
	}
	name, args, _ := strings.Cut(text[len(SkillCommandPrefix):], " ")
	for _, s := range skills {
		if s.Name != name {
			continue
		}
		var data []byte
		if s.Global || env == nil {
			data, err = os.ReadFile(s.Path)
		} else {
			data, err = env.ReadFile(ctx, s.Path)
		}
		if err != nil {
			return text, false, fmt.Errorf("skill %s: %w", name, err)
		}
		_, body, perr := parseFrontMatter(string(data))
		if perr != nil {
			body = string(data)
		}
		block := fmt.Sprintf("<skill name=%q location=%q>\nReferences are relative to %s.\n\n%s\n</skill>", s.Name, s.Path, s.Dir, strings.TrimSpace(body))
		if args = strings.TrimSpace(args); args != "" {
			block += "\n\n" + args
		}
		return block, true, nil
	}
	return text, false, nil
}

// parseFrontMatter splits a Markdown file's YAML front matter ("---" lines) from its body and
// reads its top-level scalar keys: plain, single- or double-quoted values, and block scalars ("|"
// and ">"). Nested values are skipped. A file without front matter has none and is all body.
func parseFrontMatter(text string) (map[string]string, string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fm := map[string]string{}
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return fm, text, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, "", fmt.Errorf("front matter is not closed with ---")
	}
	body := strings.Join(lines[end+1:], "\n")
	for i := 1; i < end; i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, "", fmt.Errorf("front matter line %d is not \"key: value\"", i+1)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">"):
			folded := value[0] == '>'
			var block []string
			for i+1 < end && (strings.TrimSpace(lines[i+1]) == "" || lines[i+1][0] == ' ' || lines[i+1][0] == '\t') {
				i++
				block = append(block, strings.TrimSpace(lines[i]))
			}
			sep := "\n"
			if folded {
				sep = " "
			}
			fm[key] = strings.TrimSpace(strings.Join(block, sep))
		case len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"':
			fm[key] = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(value[1 : len(value)-1])
		case len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'':
			fm[key] = strings.ReplaceAll(value[1:len(value)-1], "''", "'")
		default:
			if j := strings.Index(value, " #"); j >= 0 {
				value = strings.TrimSpace(value[:j])
			}
			fm[key] = value
		}
	}
	return fm, body, nil
}
