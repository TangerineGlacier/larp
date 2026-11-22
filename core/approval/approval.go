// Package approval asks a person before the agent runs a tool call that changes something
// (D-073). Gate is a contract.Extension: its BeforeToolCall hook classifies each call (Classify)
// and, depending on the Mode, asks an Asker, which a UI implements, and blocks the call when the
// answer is no. The mode can change at any time, also during a run.
//
//	ModeAsk    every call that can change something (write, edit, bash, unknown tools)
//	ModeRisky  only destructive calls and large changes
//	ModeOff    never ask
//
// Read-only built-ins (read, grep, find, ls) never ask. The package imports no UI library;
// Prompter turns the Asker into a channel a Bubble Tea program can wait on.
package approval

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Mode says which tool calls need approval.
type Mode string

// Modes, from most to least careful.
const (
	ModeAsk   Mode = "ask"
	ModeRisky Mode = "risky"
	ModeOff   Mode = "off"
)

// Modes lists the modes in the order a UI cycles through them.
var Modes = []Mode{ModeAsk, ModeRisky, ModeOff}

// ParseMode parses a mode name; "" is an error.
func ParseMode(s string) (Mode, error) {
	m := Mode(strings.ToLower(strings.TrimSpace(s)))
	for _, known := range Modes {
		if m == known {
			return m, nil
		}
	}
	return "", fmt.Errorf("unknown approval mode %q (ask, risky or off)", s)
}

// Next returns the mode after m in Modes, wrapping around.
func (m Mode) Next() Mode {
	for i, known := range Modes {
		if known == m {
			return Modes[(i+1)%len(Modes)]
		}
	}
	return Modes[0]
}

// Describe explains the mode in a few words, for status lines.
func (m Mode) Describe() string {
	switch m {
	case ModeAsk:
		return "ask before every change"
	case ModeRisky:
		return "ask before destructive or large changes"
	case ModeOff:
		return "never ask"
	}
	return string(m)
}

// Decision is a person's answer to a Request.
type Decision int

// Decisions.
const (
	// Deny blocks the call; the model is told the user declined it.
	Deny Decision = iota
	// Allow runs this call.
	Allow
	// AllowTool runs this call and every later call of the same tool for the gate's lifetime.
	AllowTool
)

// Answer is the reply to a Request.
type Answer struct {
	Decision Decision
	// Note, on a Deny, is passed to the model with the refusal.
	Note string
}

// Request asks whether a tool call may run.
type Request struct {
	Call contract.ToolCallInfo
	Assessment
}

// Asker asks a person about req. It returns when they answer or ctx is done (the run was aborted);
// an error blocks the call.
type Asker func(ctx context.Context, req Request) (Answer, error)

// Options configure a Gate.
type Options struct {
	// Mode is the starting mode; "" means ModeOff.
	Mode Mode
	// Ask asks a person. Nil means no one can be asked, and every call runs.
	Ask Asker
	// Env, when set, lets the classifier tell whether a write replaces an existing file.
	Env contract.ExecEnv
	// LargeLines is the size of a large change; 0 means DefaultLargeLines.
	LargeLines int
}

// Gate is the approval extension. Its methods are safe for concurrent use.
type Gate struct {
	opts Options
	mode atomic.Value // Mode

	mu      sync.Mutex
	allowed map[string]bool // tools allowed with AllowTool
	exempt  map[string]bool // tools that never ask (their own work is gated separately)
}

// New returns a gate.
func New(opts Options) *Gate {
	if opts.Mode == "" {
		opts.Mode = ModeOff
	}
	g := &Gate{opts: opts, allowed: map[string]bool{}, exempt: map[string]bool{}}
	g.mode.Store(opts.Mode)
	return g
}

// Name implements contract.Extension.
func (*Gate) Name() string { return "approval" }

// Exempt makes tools never ask. It is for tools that only start work whose own tool calls go
// through this gate (a subagent's task tool), so the person is asked about the changes and not
// twice. Unlike AllowTool answers, ResetAllowed does not forget it.
func (g *Gate) Exempt(tools ...string) {
	g.mu.Lock()
	for _, t := range tools {
		g.exempt[t] = true
	}
	g.mu.Unlock()
}

// Setup implements contract.Extension.
func (g *Gate) Setup(api contract.ExtensionAPI) error {
	if g.opts.Env == nil {
		g.opts.Env = api.Env()
	}
	api.BeforeToolCall(g.Check)
	return nil
}

// Mode returns the current mode.
func (g *Gate) Mode() Mode { return g.mode.Load().(Mode) }

// SetMode changes the mode; it applies to the next tool call, also in a running turn.
func (g *Gate) SetMode(m Mode) { g.mode.Store(m) }

// AllowedTools returns the tools allowed for the rest of the session with AllowTool.
func (g *Gate) AllowedTools() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, 0, len(g.allowed))
	for t := range g.allowed {
		out = append(out, t)
	}
	return out
}

// ResetAllowed forgets every AllowTool answer.
func (g *Gate) ResetAllowed() {
	g.mu.Lock()
	clear(g.allowed)
	g.mu.Unlock()
}

// Needs reports whether a call with this assessment needs approval in mode m.
func Needs(m Mode, a Assessment) bool {
	switch m {
	case ModeAsk:
		return a.Risk >= RiskChange
	case ModeRisky:
		return a.Risk >= RiskLarge
	}
	return false
}

// Check is the gate's BeforeToolCall hook.
func (g *Gate) Check(ctx context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
	mode := g.Mode()
	if mode == ModeOff || g.opts.Ask == nil {
		return contract.BeforeDecision{}, nil
	}
	g.mu.Lock()
	allowed := g.allowed[call.ToolName] || g.exempt[call.ToolName]
	g.mu.Unlock()
	if allowed {
		return contract.BeforeDecision{}, nil
	}
	a := Classify(ctx, g.opts.Env, call, g.opts.LargeLines)
	if !Needs(mode, a) {
		return contract.BeforeDecision{}, nil
	}
	ans, err := g.opts.Ask(ctx, Request{Call: call, Assessment: a})
	if err != nil {
		// An abort is not a hook failure: block quietly; the engine reports the abort itself.
		return contract.BeforeDecision{Block: true, Reason: "The tool call was not approved: " + err.Error()}, nil
	}
	switch ans.Decision {
	case AllowTool:
		g.mu.Lock()
		g.allowed[call.ToolName] = true
		g.mu.Unlock()
		return contract.BeforeDecision{}, nil
	case Allow:
		return contract.BeforeDecision{}, nil
	}
	reason := "The user declined this tool call. Do not retry it; stop and wait for the user's instructions."
	if note := strings.TrimSpace(ans.Note); note != "" {
		reason = "The user declined this tool call and said: " + note
	}
	return contract.BeforeDecision{Block: true, Reason: reason}, nil
}

// Prompter is an Asker backed by a channel: a UI receives each question from Requests and answers
// it with Pending.Respond. Questions arrive one at a time, because the engine prepares tool calls
// in order.
type Prompter struct {
	reqs chan *Pending
}

// NewPrompter returns a Prompter.
func NewPrompter() *Prompter { return &Prompter{reqs: make(chan *Pending)} }

// Requests delivers the questions. It is never closed.
func (p *Prompter) Requests() <-chan *Pending { return p.reqs }

// Ask implements Asker.
func (p *Prompter) Ask(ctx context.Context, req Request) (Answer, error) {
	pend := &Pending{Request: req, reply: make(chan Answer, 1), done: ctx.Done()}
	select {
	case p.reqs <- pend:
	case <-ctx.Done():
		return Answer{}, context.Cause(ctx)
	}
	select {
	case a := <-pend.reply:
		return a, nil
	case <-ctx.Done():
		return Answer{}, context.Cause(ctx)
	}
}

// Pending is a question waiting for an answer.
type Pending struct {
	Request
	reply chan Answer
	done  <-chan struct{}
}

// Respond answers the question. Only the first answer counts, and answering after the run was
// aborted does nothing.
func (p *Pending) Respond(a Answer) {
	select {
	case p.reply <- a:
	default:
	}
}

// Done is closed when the question no longer needs an answer (the run was aborted).
func (p *Pending) Done() <-chan struct{} { return p.done }

// Expired reports whether Done is closed.
func (p *Pending) Expired() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Asker returns the gate's asker; nil means no one can be asked.
func (g *Gate) Asker() Asker { return g.opts.Ask }

// Allowed reports whether tool never asks (an AllowTool answer or Exempt).
func (g *Gate) Allowed(tool string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.allowed[tool] || g.exempt[tool]
}

// Allow makes tool never ask until ResetAllowed, as an AllowTool answer does.
func (g *Gate) Allow(tool string) {
	g.mu.Lock()
	g.allowed[tool] = true
	g.mu.Unlock()
}