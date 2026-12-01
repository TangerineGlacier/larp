package permission

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// Mode is how calls that no rule settles are handled.
type Mode string

// Permission modes.
const (
	// ModeAsk asks the user before every call that no allow rule covers: reads inside the
	// working directory and read-only commands run without asking.
	ModeAsk Mode = "ask"
	// ModeAuto lets the classifier decide (CORE-102); until a classifier is attached it asks.
	ModeAuto Mode = "auto"
	// ModeOff asks about nothing. Hard deny rules still apply.
	ModeOff Mode = "off"
)

// Modes lists the modes.
var Modes = []Mode{ModeAsk, ModeAuto, ModeOff}

// Valid reports whether m is a mode.
func (m Mode) Valid() bool { return slices.Contains(Modes, m) }

// ParseMode parses a mode name; the empty string is ModeAsk, the default.
func ParseMode(s string) (Mode, error) {
	if s == "" {
		return ModeAsk, nil
	}
	if m := Mode(s); m.Valid() {
		return m, nil
	}
	return "", fmt.Errorf("permission mode must be one of ask, auto or off, not %q", s)
}

// Config is the "permissions" object of the settings file.
type Config struct {
	// Mode is the permission mode; empty means ask.
	Mode Mode `json:"mode,omitempty"`
	// Allow lists rules that let a call run without asking: "read", "edit", "bash(git status)".
	Allow []string `json:"allow,omitempty"`
	// Deny lists rules that block a call in every mode: "bash(curl)", "write".
	Deny []string `json:"deny,omitempty"`
	// AllowWritesOutsideCWD lifts the built-in refusal of write and edit outside the working
	// directory. It is the override of that deny rule.
	AllowWritesOutsideCWD bool `json:"allowWritesOutsideCWD,omitempty"`
	// AdditionalDirectories are directories outside the working directory that count as inside
	// it, for the rules and for the classifier: reads there run without asking, writes there are
	// not refused. Absolute, or starting with "~/". A project's settings cannot add any.
	// Sensitive paths (SensitivePath) are asked about even there.
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
}

// Validate reports a mode that does not exist or a rule that does not parse.
func (c Config) Validate() error {
	if c.Mode != "" && !c.Mode.Valid() {
		_, err := ParseMode(string(c.Mode))
		return fmt.Errorf("permissions.mode: %w", err)
	}
	for _, list := range []struct {
		name  string
		rules []string
	}{{"allow", c.Allow}, {"deny", c.Deny}} {
		for _, r := range list.rules {
			rule, err := ParseRule(r)
			if err != nil {
				return fmt.Errorf("permissions.%s: %w", list.name, err)
			}
			if (rule.Dir != "" || rule.Under != "") && list.name == "deny" {
				return fmt.Errorf("permissions.deny: %q: a directory rule can only allow", r)
			}
		}
	}
	for _, d := range c.AdditionalDirectories {
		if !filepath.IsAbs(d) && !strings.HasPrefix(d, "/") && d != "~" && !strings.HasPrefix(d, "~/") {
			return fmt.Errorf("permissions.additionalDirectories: %q is not an absolute path or one starting with ~/", d)
		}
	}
	return nil
}

// Rule matches tool calls. "edit" matches every call of the edit tool; "bash(git push)"
// matches shell commands whose simple commands begin with "git push", word for word; "bash"
// alone matches every shell command. "dir(/var/log)" is not about a tool: it makes a directory
// count as inside the working directory, as permissions.additionalDirectories does. It is what
// "allow always" grants for a read outside the working directory.
type Rule struct {
	// Tool is the tool's name; "" for a directory rule.
	Tool string
	// Prefix is, for bash, the words a simple command must begin with; nil matches any.
	Prefix []string
	// Dir is the absolute directory of a directory rule.
	Dir string
	// Under is, for write and edit, the absolute directory a rule is limited to: "edit(/repo/docs)"
	// allows edits of files in it and below (TUI-013). Only allow rules take one.
	Under string
}

// scopedTools are the tools whose rules may name a directory.
var scopedTools = []string{"write", "edit"}

// DirRule is the rule name of a directory rule.
const DirRule = "dir"

// ParseRule parses "tool", "tool(command prefix)" or "dir(/absolute/path)". Only bash takes a
// prefix.
func ParseRule(s string) (Rule, error) {
	s = strings.TrimSpace(s)
	name, rest, has := strings.Cut(s, "(")
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t)") {
		return Rule{}, fmt.Errorf("rule %q is not a tool name or tool(prefix)", s)
	}
	if !has {
		if name == DirRule {
			return Rule{}, fmt.Errorf("rule %q: dir needs a directory, dir(/path)", s)
		}
		return Rule{Tool: name}, nil
	}
	if !strings.HasSuffix(rest, ")") {
		return Rule{}, fmt.Errorf("rule %q has an unclosed parenthesis", s)
	}
	if name == DirRule {
		dir := strings.TrimSpace(strings.TrimSuffix(rest, ")"))
		if !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "/") {
			return Rule{}, fmt.Errorf("rule %q: the directory must be an absolute path", s)
		}
		return Rule{Dir: bashparse.CleanPath(dir)}, nil
	}
	if slices.Contains(scopedTools, name) {
		dir := strings.TrimSpace(strings.TrimSuffix(rest, ")"))
		if !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "/") {
			return Rule{}, fmt.Errorf("rule %q: the directory must be an absolute path", s)
		}
		return Rule{Tool: name, Under: filepath.Clean(dir)}, nil
	}
	if name != "bash" {
		return Rule{}, fmt.Errorf("rule %q: only bash rules take a command prefix, and write and edit rules a directory", s)
	}
	prefix := strings.Fields(strings.TrimSuffix(rest, ")"))
	if len(prefix) == 0 {
		return Rule{Tool: name}, nil
	}
	return Rule{Tool: name, Prefix: prefix}, nil
}

// String is the rule in the syntax ParseRule reads.
func (r Rule) String() string {
	if r.Dir != "" {
		return DirRule + "(" + r.Dir + ")"
	}
	if r.Under != "" {
		return r.Tool + "(" + r.Under + ")"
	}
	if len(r.Prefix) == 0 {
		return r.Tool
	}
	return r.Tool + "(" + strings.Join(r.Prefix, " ") + ")"
}

// matches reports whether the words of a simple command begin with the rule's prefix.
func (r Rule) matches(words []string) bool {
	return len(r.Prefix) <= len(words) && slices.Equal(r.Prefix, words[:len(r.Prefix)])
}

func parseRules(list []string) ([]Rule, error) {
	out := make([]Rule, 0, len(list))
	for _, s := range list {
		r, err := ParseRule(s)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// parseRuleList parses several rules joined by "; ", as an approval request carries them.
func parseRuleList(s string) ([]Rule, error) {
	var out []Rule
	for _, part := range strings.Split(s, "; ") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		r, err := ParseRule(part)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}
