package permission

import (
	"fmt"
	"os"
	"slices"
	"strings"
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
			if _, err := ParseRule(r); err != nil {
				return fmt.Errorf("permissions.%s: %w", list.name, err)
			}
		}
	}
	return nil
}

// Rule matches tool calls. "edit" matches every call of the edit tool; "bash(git push)"
// matches shell commands whose simple commands begin with "git push", word for word; "bash"
// alone matches every shell command.
type Rule struct {
	// Tool is the tool's name.
	Tool string
	// Prefix is, for bash, the words a simple command must begin with; nil matches any.
	Prefix []string
}

// ParseRule parses "tool" or "tool(command prefix)". Only bash takes a prefix.
func ParseRule(s string) (Rule, error) {
	s = strings.TrimSpace(s)
	name, rest, has := strings.Cut(s, "(")
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t)") {
		return Rule{}, fmt.Errorf("rule %q is not a tool name or tool(prefix)", s)
	}
	if !has {
		return Rule{Tool: name}, nil
	}
	if !strings.HasSuffix(rest, ")") {
		return Rule{}, fmt.Errorf("rule %q has an unclosed parenthesis", s)
	}
	if name != "bash" {
		return Rule{}, fmt.Errorf("rule %q: only bash rules take a command prefix", s)
	}
	prefix := strings.Fields(strings.TrimSuffix(rest, ")"))
	if len(prefix) == 0 {
		return Rule{Tool: name}, nil
	}
	return Rule{Tool: name, Prefix: prefix}, nil
}

// String is the rule in the syntax ParseRule reads.
func (r Rule) String() string {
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
