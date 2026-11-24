// Package permissiongate is an example extension that asks the user before the bash tool runs a
// potentially dangerous command, as pi's examples/extensions/permission-gate.ts does. It shows
// the Ask verdict (CORE-098): a BeforeToolCall hook returns BeforeDecision.Ask, the engine puts
// the question to the host's Approver (the TUI's dialog, RPC's extension_ui_request, the
// terminal with --approve-tty), and a run with no one to ask refuses the call and tells the
// model why, so the hook needs no "is there a UI?" branch of its own.
//
// It matches command text with regular expressions, so it is a prompt for the user, not a
// security boundary; the engine's own permission layer (core/permission) reads commands through a
// parser and decides which calls ask at all. Use this as a model for a gate of your own.
//
//	agent.New(agent.Options{..., Extensions: []contract.Extension{permissiongate.New()}, Approver: approver})
package permissiongate

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Pattern is a kind of command to ask about.
type Pattern struct {
	// Regexp matches the command text.
	Regexp *regexp.Regexp
	// Why is shown to the user.
	Why string
}

// DefaultPatterns are pi's: recursive removal, sudo, and chmod or chown 777.
var DefaultPatterns = []Pattern{
	{regexp.MustCompile(`(?i)\brm\s+(-rf?|--recursive)`), "recursive removal"},
	{regexp.MustCompile(`(?i)\bsudo\b`), "runs with elevated privileges"},
	{regexp.MustCompile(`(?i)\b(chmod|chown)\b.*777`), "makes files world-writable"},
}

// Gate is the extension. The zero value uses DefaultPatterns on the "bash" tool.
type Gate struct {
	// Patterns replace DefaultPatterns when not nil.
	Patterns []Pattern
	// Tool is the name of the shell tool to gate ("" = "bash").
	Tool string
}

var _ contract.Extension = (*Gate)(nil)

// New returns a Gate with the default patterns.
func New() *Gate { return &Gate{} }

// Name implements contract.Extension.
func (*Gate) Name() string { return "permissiongate" }

// Setup implements contract.Extension.
func (g *Gate) Setup(api contract.ExtensionAPI) error {
	tool := g.Tool
	if tool == "" {
		tool = "bash"
	}
	patterns := g.Patterns
	if patterns == nil {
		patterns = DefaultPatterns
	}
	api.BeforeToolCall(func(_ context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
		if call.ToolName != tool {
			return contract.BeforeDecision{}, nil
		}
		var in struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(call.Args, &in); err != nil {
			return contract.BeforeDecision{}, nil // not a command: the tool will reject the arguments
		}
		for _, p := range patterns {
			if p.Regexp.MatchString(in.Command) {
				return contract.BeforeDecision{Ask: &contract.ApprovalRequest{
					Title:   "Dangerous command",
					Message: fmt.Sprintf("%s\n\n%s. Allow?", in.Command, p.Why),
					Tier:    "high",
					// No Rule: this gate asks every time, so "allow always" is not offered.
				}}, nil
			}
		}
		return contract.BeforeDecision{}, nil
	})
	return nil
}
