package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Host is what the engine gives extensions: the agent's tools, working directory,
// execution backend, and event subscription.
type Host struct {
	Tools     contract.ToolRegistry
	CWD       string
	Env       contract.ExecEnv
	Subscribe func(fn func(contract.Event)) (unsubscribe func())
	// AppendEntry appends a custom entry to the session; nil means the agent has none.
	AppendEntry func(ctx context.Context, customType string, data json.RawMessage) error
	// CustomEntries returns the data of the session's custom entries of a type; nil means the
	// agent has no session.
	CustomEntries func(customType string) []json.RawMessage
	// EmitDecision emits a decision event in the active run; nil drops it.
	EmitDecision func(d *contract.DecisionMade)
}

// Failure describes a hook that returned an error or panicked. The engine reports it as an
// ErrorEvent with source "hook".
type Failure struct {
	Extension string
	Hook      string // "BeforeToolCall", "AfterToolCall", "TransformContext", "SystemPrompt", "PrepareRequest", "FinishTurn", "BeforeCompact", "SessionEnd"
	Err       error
}

// Message is a user-facing description of the failure and its fail-safe consequence.
func (f Failure) Message() string {
	var effect string
	switch f.Hook {
	case "BeforeToolCall":
		effect = "the tool call was blocked"
	case "AfterToolCall":
		effect = "the result was left unchanged"
	case "TransformContext":
		effect = "its transformation was skipped"
	case "PrepareRequest":
		effect = "its changes to the request were dropped"
	case "FinishTurn":
		effect = "its decision was ignored"
	case "BeforeCompact":
		effect = "its changes to the compaction were dropped"
	case "SessionEnd":
		effect = "the session closed anyway"
	default:
		effect = "its contribution was skipped"
	}
	return fmt.Sprintf("Extension %q: %s hook failed (%v); %s.", f.Extension, f.Hook, f.Err, effect)
}

type named[T any] struct {
	ext string
	fn  T
}

// Runner holds the hooks registered by extensions and runs them in registration order
// with fail-safe isolation. Its methods are safe for concurrent use once Setup returned.
type Runner struct {
	before    []named[contract.BeforeToolCallHook]
	after     []named[contract.AfterToolCallHook]
	transform []named[contract.TransformContextHook]
	prompt    []named[contract.PromptContributor]
	prepare   []named[contract.PrepareRequestHook]
	finish    []named[contract.FinishTurnHook]
	compact   []named[contract.BeforeCompactHook]
	end       []named[contract.SessionEndHook]
}

// Setup calls each extension's Setup in order. The first error (or panic) fails the whole
// setup, naming the extension. Hooks registered after Setup returns are ignored.
func Setup(exts []contract.Extension, host Host) (*Runner, error) {
	r := &Runner{}
	seen := map[string]bool{}
	for _, ext := range exts {
		if ext == nil {
			return nil, errors.New("extension is nil")
		}
		name := ext.Name()
		if name == "" {
			return nil, errors.New("extension has an empty name")
		}
		if seen[name] {
			return nil, fmt.Errorf("extension %q is registered twice", name)
		}
		seen[name] = true
		a := &api{runner: r, name: name, host: host}
		err := safeSetup(ext, a)
		a.closed.Store(true)
		if err != nil {
			return nil, fmt.Errorf("extension %q: setup: %w", name, err)
		}
	}
	return r, nil
}

func safeSetup(ext contract.Extension, a *api) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return ext.Setup(a)
}

// Empty reports whether no hooks or contributors were registered.
func (r *Runner) Empty() bool {
	return r == nil || len(r.before)+len(r.after)+len(r.transform)+len(r.prompt)+len(r.prepare)+len(r.finish)+len(r.compact)+len(r.end) == 0
}

// BeforeDecision is the combined verdict of the BeforeToolCall hooks.
type BeforeDecision struct {
	// Args are the arguments after every ModifyArgs (the input when none changed them).
	Args json.RawMessage
	// Blocked is set when a hook blocked the call or failed; Reason is for the model.
	Blocked bool
	Reason  string
	// Ask is set when no hook blocked and at least one hook asked the user: the asks merged
	// into one request (see MergeAsks). The engine puts it to the Approver.
	Ask *contract.ApprovalRequest
}

// Validator checks modified arguments against the tool's schema.
type Validator func(args json.RawMessage) error

// BeforeToolCall runs the BeforeToolCall hooks in order. The first Block wins; a failing
// hook blocks the call. ModifyArgs results chain: each later hook sees them, and each is
// checked with validate (invalid arguments block the call).
func (r *Runner) BeforeToolCall(ctx context.Context, call contract.ToolCallInfo, validate Validator) (BeforeDecision, []Failure) {
	out := BeforeDecision{Args: call.Args}
	if r == nil {
		return out, nil
	}
	var failures []Failure
	var asks []*contract.ApprovalRequest
	for _, h := range r.before {
		call.Args = out.Args
		dec, err := safeBefore(ctx, h.fn, call)
		if err != nil {
			f := Failure{Extension: h.ext, Hook: "BeforeToolCall", Err: err}
			return BeforeDecision{Args: out.Args, Blocked: true, Reason: "Blocked: " + f.Message()}, append(failures, f)
		}
		if dec.Block {
			reason := dec.Reason
			if reason == "" {
				reason = fmt.Sprintf("Blocked by extension %q.", h.ext)
			}
			return BeforeDecision{Args: out.Args, Blocked: true, Reason: reason}, failures
		}
		if dec.ModifyArgs != nil {
			if err := validate(dec.ModifyArgs); err != nil {
				f := Failure{Extension: h.ext, Hook: "BeforeToolCall", Err: fmt.Errorf("modified arguments are invalid: %w", err)}
				return BeforeDecision{Args: out.Args, Blocked: true, Reason: "Blocked: " + f.Message()}, append(failures, f)
			}
			out.Args = append(json.RawMessage(nil), dec.ModifyArgs...)
		}
		if dec.Ask != nil {
			asks = append(asks, dec.Ask)
		}
	}
	out.Ask = MergeAsks(asks)
	return out, failures
}

// tierRank orders the conventional risk tiers; other tiers rank below them.
func tierRank(tier string) int {
	switch tier {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	}
	return 0
}

// MergeAsks combines the approval requests several hooks made for one call into a single
// request: the first title, every distinct message (one per line), the highest risk tier,
// the choices every request offers, the first rule, and a Resolved that calls each request's
// own. It returns nil for no requests and the request itself for one.
func MergeAsks(asks []*contract.ApprovalRequest) *contract.ApprovalRequest {
	switch len(asks) {
	case 0:
		return nil
	case 1:
		return asks[0]
	}
	out := &contract.ApprovalRequest{}
	var messages []string
	offers := asks[0].Offers()
	for _, a := range asks {
		if out.Title == "" {
			out.Title = a.Title
		}
		if a.Message != "" && !slices.Contains(messages, a.Message) {
			messages = append(messages, a.Message)
		}
		if out.Tier == "" || tierRank(a.Tier) > tierRank(out.Tier) {
			if a.Tier != "" {
				out.Tier = a.Tier
			}
		}
		if out.Rule == "" {
			out.Rule = a.Rule
		}
		offers = slices.DeleteFunc(offers, func(c contract.ApprovalChoice) bool { return !slices.Contains(a.Offers(), c) })
	}
	out.Message = strings.Join(messages, "\n")
	out.Options = offers
	out.Resolved = func(resp contract.ApprovalResponse, by contract.ApprovalBy) {
		for _, a := range asks {
			if a.Resolved != nil {
				safeResolved(a.Resolved, resp, by)
			}
		}
	}
	return out
}

// safeResolved calls an ApprovalRequest.Resolved callback, ignoring a panic in it.
func safeResolved(fn func(contract.ApprovalResponse, contract.ApprovalBy), resp contract.ApprovalResponse, by contract.ApprovalBy) {
	defer func() { _ = recover() }()
	fn(resp, by)
}

func safeBefore(ctx context.Context, fn contract.BeforeToolCallHook, call contract.ToolCallInfo) (dec contract.BeforeDecision, err error) {
	defer func() {
		if v := recover(); v != nil {
			dec, err = contract.BeforeDecision{}, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, call)
}

// AfterToolCall runs the AfterToolCall hooks in order. Each override replaces only the
// fields it sets, and the next hook sees the result. A failing hook, or an override with
// unsupported content or invalid details, leaves the result as it was before that hook.
func (r *Runner) AfterToolCall(ctx context.Context, call contract.ToolCallInfo, res contract.ToolResult) (contract.ToolResult, []Failure) {
	if r == nil {
		return res, nil
	}
	var failures []Failure
	for _, h := range r.after {
		ov, err := safeAfter(ctx, h.fn, call, res)
		if err == nil && ov != nil {
			err = checkOverride(ov)
		}
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "AfterToolCall", Err: err})
			continue
		}
		if ov == nil {
			continue
		}
		if ov.Content != nil {
			res.Content = ov.Content
		}
		if ov.Details != nil {
			res.Details = ov.Details
		}
		if ov.IsError != nil {
			res.IsError = *ov.IsError
		}
	}
	return res, failures
}

func checkOverride(ov *contract.ResultOverride) error {
	for i, b := range ov.Content {
		switch b.(type) {
		case *contract.TextBlock, *contract.ImageBlock:
		default:
			return fmt.Errorf("override content block %d is %s; only text and image are allowed", i, b.BlockType())
		}
	}
	if ov.Details != nil && !json.Valid(ov.Details) {
		return errors.New("override details are not valid JSON")
	}
	return nil
}

func safeAfter(ctx context.Context, fn contract.AfterToolCallHook, call contract.ToolCallInfo, res contract.ToolResult) (ov *contract.ResultOverride, err error) {
	defer func() {
		if v := recover(); v != nil {
			ov, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, call, res)
}

// TransformContext runs the TransformContext hooks in order. Each receives a deep copy of
// the previous hook's output; a failing hook (or one returning nil) is skipped.
func (r *Runner) TransformContext(ctx context.Context, req *contract.Request, info contract.TurnInfo) (*contract.Request, []Failure) {
	if r == nil {
		return req, nil
	}
	var failures []Failure
	for _, h := range r.transform {
		clone, err := req.Clone()
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "TransformContext", Err: fmt.Errorf("cannot copy the request: %w", err)})
			continue
		}
		out, err := safeTransform(ctx, h.fn, clone, info)
		if err == nil && out == nil {
			err = errors.New("returned a nil request")
		}
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "TransformContext", Err: err})
			continue
		}
		req = out
	}
	return req, failures
}

func safeTransform(ctx context.Context, fn contract.TransformContextHook, req *contract.Request, info contract.TurnInfo) (out *contract.Request, err error) {
	defer func() {
		if v := recover(); v != nil {
			out, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, req, info)
}

// SystemPrompt calls the prompt contributors in order and returns their sections. Section
// names that do not start with "ext:" get the prefix "ext:<extension>:". A failing
// contributor is skipped.
func (r *Runner) SystemPrompt(ctx context.Context, pc contract.PromptContext) ([]contract.Section, []Failure) {
	if r == nil {
		return nil, nil
	}
	var parts []contract.Section
	var failures []Failure
	for _, h := range r.prompt {
		extra, err := safePrompt(ctx, h.fn, pc)
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "SystemPrompt", Err: err})
			continue
		}
		for _, p := range extra {
			if len(p.Name) < 4 || p.Name[:4] != "ext:" {
				p.Name = "ext:" + h.ext + ":" + p.Name
			}
			parts = append(parts, p)
		}
	}
	return parts, failures
}

func safePrompt(ctx context.Context, fn contract.PromptContributor, pc contract.PromptContext) (parts []contract.Section, err error) {
	defer func() {
		if v := recover(); v != nil {
			parts, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, pc)
}

// HasPrepareRequest reports whether a PrepareRequest hook is registered, so the engine can skip
// the copying that running one needs.
func (r *Runner) HasPrepareRequest() bool { return r != nil && len(r.prepare) > 0 }

// HasFinishTurn reports whether a FinishTurn hook is registered.
func (r *Runner) HasFinishTurn() bool { return r != nil && len(r.finish) > 0 }

// HasBeforeCompact reports whether a BeforeCompact hook is registered.
func (r *Runner) HasBeforeCompact() bool { return r != nil && len(r.compact) > 0 }

// HasSessionEnd reports whether a SessionEnd hook is registered.
func (r *Runner) HasSessionEnd() bool { return r != nil && len(r.end) > 0 }

// PrepareRequest runs the PrepareRequest hooks in order on state. Each hook works on a copy: when
// it fails, the copy is dropped and state keeps what the earlier hooks made of it.
func (r *Runner) PrepareRequest(ctx context.Context, state *contract.RequestState) (*contract.RequestState, []Failure) {
	if r == nil {
		return state, nil
	}
	var failures []Failure
	for _, h := range r.prepare {
		work, err := state.Clone()
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "PrepareRequest", Err: fmt.Errorf("cannot copy the request state: %w", err)})
			continue
		}
		if err := safePrepare(ctx, h.fn, work); err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "PrepareRequest", Err: err})
			continue
		}
		state = work
	}
	return state, failures
}

func safePrepare(ctx context.Context, fn contract.PrepareRequestHook, st *contract.RequestState) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, st)
}

// FinishTurn runs the FinishTurn hooks in order and combines their decisions: the first End
// wins (and stops the chain), Continue is set if any hook asked for it, Inject texts join in
// order, and the last SwitchModel wins. A failing hook is skipped.
func (r *Runner) FinishTurn(ctx context.Context, out *contract.TurnOutcome) (contract.TurnDecision, []Failure) {
	var dec contract.TurnDecision
	if r == nil {
		return dec, nil
	}
	var failures []Failure
	for _, h := range r.finish {
		d, err := safeFinish(ctx, h.fn, out)
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "FinishTurn", Err: err})
			continue
		}
		if d.End {
			dec.End, dec.Reason = true, d.Reason
			return dec, failures
		}
		dec.Continue = dec.Continue || d.Continue
		dec.Inject = append(dec.Inject, d.Inject...)
		if d.SwitchModel != nil {
			dec.SwitchModel = d.SwitchModel
		}
	}
	return dec, failures
}

func safeFinish(ctx context.Context, fn contract.FinishTurnHook, out *contract.TurnOutcome) (d contract.TurnDecision, err error) {
	defer func() {
		if v := recover(); v != nil {
			d, err = contract.TurnDecision{}, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, out)
}

// BeforeCompact runs the BeforeCompact hooks in order on prep. Each works on a copy that is
// dropped when the hook fails.
func (r *Runner) BeforeCompact(ctx context.Context, prep *contract.CompactionPrep) []Failure {
	if r == nil {
		return nil
	}
	var failures []Failure
	for _, h := range r.compact {
		work := *prep
		if err := safeCompact(ctx, h.fn, &work); err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "BeforeCompact", Err: err})
			continue
		}
		*prep = work
	}
	return failures
}

func safeCompact(ctx context.Context, fn contract.BeforeCompactHook, prep *contract.CompactionPrep) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, prep)
}

// SessionEnd runs the SessionEnd hooks in order; a failing hook does not stop the others.
func (r *Runner) SessionEnd(ctx context.Context, info *contract.SessionEndInfo) []Failure {
	if r == nil {
		return nil
	}
	var failures []Failure
	for _, h := range r.end {
		if err := safeEnd(ctx, h.fn, info); err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "SessionEnd", Err: err})
		}
	}
	return failures
}

func safeEnd(ctx context.Context, fn contract.SessionEndHook, info *contract.SessionEndInfo) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, info)
}

// api is the contract.ExtensionAPI given to one extension's Setup.
type api struct {
	runner *Runner
	name   string
	host   Host
	closed atomic.Bool // registrations after Setup returned are ignored
}

var _ contract.ExtensionAPI = (*api)(nil)

// Tools implements contract.ExtensionAPI.
func (a *api) Tools() contract.ToolRegistry { return a.host.Tools }

// CWD implements contract.ExtensionAPI.
func (a *api) CWD() string { return a.host.CWD }

// Env implements contract.ExtensionAPI.
func (a *api) Env() contract.ExecEnv { return a.host.Env }

// OnEvent implements contract.ExtensionAPI.
func (a *api) OnEvent(fn func(contract.Event)) (unsubscribe func()) {
	if fn == nil || a.host.Subscribe == nil {
		return func() {}
	}
	return a.host.Subscribe(fn)
}

// AppendEntry implements contract.ExtensionAPI.
func (a *api) AppendEntry(ctx context.Context, customType string, data json.RawMessage) error {
	if a.host.AppendEntry == nil {
		return nil
	}
	return a.host.AppendEntry(ctx, customType, data)
}

// CustomEntries implements contract.ExtensionAPI.
func (a *api) CustomEntries(customType string) []json.RawMessage {
	if a.host.CustomEntries == nil {
		return nil
	}
	return a.host.CustomEntries(customType)
}

// EmitDecision implements contract.ExtensionAPI.
func (a *api) EmitDecision(d *contract.DecisionMade) {
	if d != nil && a.host.EmitDecision != nil {
		a.host.EmitDecision(d)
	}
}

// BeforeToolCall implements contract.ExtensionAPI.
func (a *api) BeforeToolCall(hook contract.BeforeToolCallHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.before = append(a.runner.before, named[contract.BeforeToolCallHook]{a.name, hook})
	}
}

// AfterToolCall implements contract.ExtensionAPI.
func (a *api) AfterToolCall(hook contract.AfterToolCallHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.after = append(a.runner.after, named[contract.AfterToolCallHook]{a.name, hook})
	}
}

// TransformContext implements contract.ExtensionAPI.
func (a *api) TransformContext(hook contract.TransformContextHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.transform = append(a.runner.transform, named[contract.TransformContextHook]{a.name, hook})
	}
}

// SystemPrompt implements contract.ExtensionAPI.
func (a *api) SystemPrompt(contributor contract.PromptContributor) {
	if contributor != nil && !a.closed.Load() {
		a.runner.prompt = append(a.runner.prompt, named[contract.PromptContributor]{a.name, contributor})
	}
}

// PrepareRequest implements contract.ExtensionAPI.
func (a *api) PrepareRequest(hook contract.PrepareRequestHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.prepare = append(a.runner.prepare, named[contract.PrepareRequestHook]{a.name, hook})
	}
}

// FinishTurn implements contract.ExtensionAPI.
func (a *api) FinishTurn(hook contract.FinishTurnHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.finish = append(a.runner.finish, named[contract.FinishTurnHook]{a.name, hook})
	}
}

// BeforeCompact implements contract.ExtensionAPI.
func (a *api) BeforeCompact(hook contract.BeforeCompactHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.compact = append(a.runner.compact, named[contract.BeforeCompactHook]{a.name, hook})
	}
}

// SessionEnd implements contract.ExtensionAPI.
func (a *api) SessionEnd(hook contract.SessionEndHook) {
	if hook != nil && !a.closed.Load() {
		a.runner.end = append(a.runner.end, named[contract.SessionEndHook]{a.name, hook})
	}
}
