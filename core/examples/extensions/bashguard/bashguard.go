// Package bashguard is an example extension that blocks destructive shell commands
// before the bash tool runs them. The model gets an error result that explains why, and
// can choose a safer command.
//
// It matches command text with regular expressions, so it is a guard rail against
// mistakes, not a security boundary: a determined model can always find another
// spelling. Run untrusted work in a sandboxed ExecEnv.
//
//	agent.New(agent.Options{..., Extensions: []contract.Extension{bashguard.New()}})
package bashguard

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Rule blocks commands matching Pattern.
type Rule struct {
	Pattern *regexp.Regexp
	// Reason is shown to the model.
	Reason string
}

// cmd matches the start of a command: the beginning of the line or after a separator,
// optionally behind sudo.
const cmd = `(?:^|[;&|(\n]\s*)(?:sudo\s+)?`

// DefaultRules block commands that destroy data or history and are rarely what a coding
// task needs.
var DefaultRules = []Rule{
	{
		regexp.MustCompile(`\brm\s+((-[a-zA-Z]+|--[a-z-]+)\s+)*(-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)\s+((-[a-zA-Z]+|--[a-z-]+)\s+)*([^;&|\n]*\s)?(/|~/?|\$HOME/?|\*|\.\.?/?)\*?(\s|$|[;&|)])`),
		"recursive delete of the root, home, current or parent directory",
	},
	{regexp.MustCompile(`\bgit\s+push\b[^;&|\n]*\s(--force|-f)\b`), "force push"},
	{regexp.MustCompile(`\bgit\s+reset\s+--hard\b`), "git reset --hard discards uncommitted work"},
	{regexp.MustCompile(`\bgit\s+clean\s+(-[a-zA-Z]*\s+)*-[a-zA-Z]*f`), "git clean deletes untracked files"},
	{regexp.MustCompile(cmd + `mkfs(\.\w+)?\s`), "formatting a file system"},
	{regexp.MustCompile(cmd + `dd\s[^;&|\n]*\bof=/dev/`), "writing to a raw device"},
	{regexp.MustCompile(`>\s*/dev/(sd|nvme|disk|hd)`), "writing to a raw device"},
	{regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`), "fork bomb"},
	{regexp.MustCompile(`\bchmod\s+(-[a-zA-Z]*\s+)*-[a-zA-Z]*R[a-zA-Z]*\s+(-[a-zA-Z]*\s+)*[0-7]*777\s+/(\s|$)`), "making the whole file system world-writable"},
	{regexp.MustCompile(cmd + `(shutdown|reboot|halt|poweroff)\b`), "shutting down the machine"},
}

// Guard is the extension. The zero value uses DefaultRules.
type Guard struct {
	// Rules replace DefaultRules when not nil.
	Rules []Rule
	// Tool is the name of the shell tool to guard ("" = "bash").
	Tool string
}

var _ contract.Extension = (*Guard)(nil)

// New returns a Guard with the default rules.
func New() *Guard { return &Guard{} }

// Name implements contract.Extension.
func (g *Guard) Name() string { return "bashguard" }

// Setup implements contract.Extension: it registers a BeforeToolCall hook.
func (g *Guard) Setup(api contract.ExtensionAPI) error {
	api.BeforeToolCall(g.check)
	return nil
}

// Check reports the rule a command breaks, if any.
func (g *Guard) Check(command string) (Rule, bool) {
	rules := g.Rules
	if rules == nil {
		rules = DefaultRules
	}
	for _, r := range rules {
		if r.Pattern.MatchString(command) {
			return r, true
		}
	}
	return Rule{}, false
}

func (g *Guard) check(_ context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
	name := g.Tool
	if name == "" {
		name = "bash"
	}
	if call.ToolName != name {
		return contract.BeforeDecision{}, nil
	}
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(call.Args, &args); err != nil {
		return contract.BeforeDecision{}, fmt.Errorf("cannot read the command: %w", err) // fails safe: blocked
	}
	if rule, ok := g.Check(args.Command); ok {
		return contract.BeforeDecision{Block: true, Reason: fmt.Sprintf(
			"Blocked by bashguard: this command looks destructive (%s). Use a narrower command, or ask the user to run it themselves.", rule.Reason)}, nil
	}
	return contract.BeforeDecision{}, nil
}
