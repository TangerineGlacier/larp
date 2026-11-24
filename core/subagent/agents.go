package subagent

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Source says where an agent definition came from.
type Source string

// The places agents are defined, from the least to the most specific: a later one replaces an
// earlier one of the same name.
const (
	SourceBuiltin Source = "builtin" // compiled in
	SourceUser    Source = "user"    // $LARP_HOME/agents/*.md
	SourceProject Source = "project" // <project>/.larp/agents/*.md, only with agentScope project or both
)

// Agent is a named kind of subagent, as pi defines them: a Markdown file whose front matter names
// it, says what it is for, which built-in tools it gets and which model it runs on, and whose body
// is its system prompt.
type Agent struct {
	Name        string
	Description string
	// Tools names the built-in tools the agent gets; nil means all of them, which includes write,
	// edit and bash. An agent is read-only when it names only read tools.
	Tools []string
	// Model is a model reference ("provider/id", "tier:small"); empty means the parent's model.
	Model string
	// Prompt is the agent's instructions.
	Prompt string
	Source Source
	// Path is the definition file; empty for a built-in agent.
	Path string
}

// readTools are the built-in tools that change nothing.
var readTools = []string{"read", "grep", "find", "ls"}

// allTools are the built-in tools an agent definition may name.
var allTools = []string{"read", "write", "edit", "bash", "grep", "find", "ls"}

// ReadOnly reports whether the agent can only read: it names its tools, and all of them read.
// Read-only agents may run side by side; one that can write runs alone, so the questions it asks
// are not asked at the same time as another's.
func (a Agent) ReadOnly() bool {
	if a.Tools == nil {
		return false
	}
	for _, t := range a.Tools {
		if !slices.Contains(readTools, t) {
			return false
		}
	}
	return true
}

// DefaultAgent is the agent a call that names none runs: the built-in read-only scout.
const DefaultAgent = "scout"

const scoutPrompt = `You are a scout. Investigate the codebase quickly and report what the caller needs without making them read everything again. Search with grep, find and ls; read only what matters. Your report: the relevant files with paths and line numbers, how they fit together, and what you could not find. You cannot change anything.`

func builtinAgents() []Agent {
	return []Agent{{
		Name:        DefaultAgent,
		Description: "Read-only codebase recon: finds and reads the relevant code and returns a compact report",
		Tools:       slices.Clone(readTools),
		Prompt:      scoutPrompt,
		Source:      SourceBuiltin,
	}}
}

// loadAgents reads the agent definitions of one directory. A file that does not define a usable
// agent is skipped with a warning, so one bad file never hides the others. A missing directory
// has none.
func loadAgents(dir string, src Source, warn func(string)) []Agent {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil
	}
	slices.Sort(files)
	var out []Agent
	for _, f := range files {
		a, err := readAgent(f, src)
		if err != nil {
			if warn != nil {
				warn(fmt.Sprintf("subagent definition %s ignored: %v", f, err))
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func readAgent(path string, src Source) (Agent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Agent{}, err
	}
	fm, lists, body, err := parseFrontMatter(string(data))
	if err != nil {
		return Agent{}, err
	}
	a := Agent{Name: fm["name"], Description: fm["description"], Model: fm["model"], Prompt: strings.TrimSpace(body), Source: src, Path: path}
	switch {
	case a.Name == "":
		return Agent{}, fmt.Errorf(`front matter needs a "name"`)
	case a.Description == "":
		return Agent{}, fmt.Errorf(`front matter needs a "description"`)
	case strings.ContainsAny(a.Name, " \t/\\"):
		return Agent{}, fmt.Errorf("name %q must not contain spaces or slashes", a.Name)
	}
	tools := lists["tools"]
	if v := fm["tools"]; v != "" {
		tools = splitList(v)
	}
	for _, t := range tools {
		if !slices.Contains(allTools, t) {
			return Agent{}, fmt.Errorf("unknown tool %q (the tools are %s)", t, strings.Join(allTools, ", "))
		}
	}
	if len(tools) > 0 {
		a.Tools = tools
	}
	return a, nil
}

// splitList reads "a, b, c" and "[a, b, c]".
func splitList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.Trim(strings.TrimSpace(p), `"'`); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseFrontMatter splits a Markdown file's "---" front matter from its body. It reads top-level
// "key: value" scalars, and "- item" lists under a "key:" with no value; anything else nested is
// skipped. A file without front matter is an error here: an agent needs its name.
func parseFrontMatter(text string) (scalars map[string]string, lists map[string][]string, body string, err error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, nil, "", fmt.Errorf("no front matter (the file must start with ---)")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, nil, "", fmt.Errorf("front matter is not closed with ---")
	}
	scalars, lists = map[string]string{}, map[string][]string{}
	key := ""
	for _, line := range lines[1:end] {
		trim := strings.TrimSpace(line)
		switch {
		case trim == "" || strings.HasPrefix(trim, "#"):
		case line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(trim, "- "):
			if item, ok := strings.CutPrefix(trim, "- "); ok && key != "" {
				lists[key] = append(lists[key], strings.Trim(strings.TrimSpace(item), `"'`))
			}
		default:
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, nil, "", fmt.Errorf("front matter line %q is not \"key: value\"", trim)
			}
			key = strings.TrimSpace(k)
			if v = strings.TrimSpace(v); len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			scalars[key] = v
		}
	}
	return scalars, lists, strings.Join(lines[end+1:], "\n"), nil
}
