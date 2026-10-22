package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Host is what the engine gives extensions: the agent's tools, working directory,
// execution backend, and event subscription.
type Host struct {
	Tools     contract.ToolRegistry
	CWD       string
	Env       contract.ExecEnv
	Subscribe func(fn func(contract.Event)) (unsubscribe func())
}

// Failure describes a hook that returned an error or panicked. The engine reports it as an
// ErrorEvent with source "hook".
type Failure struct {
	Extension string
	Hook      string // "BeforeToolCall", "AfterToolCall", "TransformContext", "SystemPrompt"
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
	return r == nil || len(r.before)+len(r.after)+len(r.transform)+len(r.prompt) == 0
}

// BeforeDecision is the combined verdict of the BeforeToolCall hooks.
type BeforeDecision struct {
	// Args are the arguments after every ModifyArgs (the input when none changed them).
	Args json.RawMessage
	// Blocked is set when a hook blocked the call or failed; Reason is for the model.
	Blocked bool
	Reason  string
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
	}
	return out, failures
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

// SystemPrompt calls the prompt contributors in order and returns their parts. Part IDs
// that do not start with "ext:" get the prefix "ext:<extension>:". A failing contributor
// is skipped.
func (r *Runner) SystemPrompt(ctx context.Context, pc contract.PromptContext) ([]contract.SystemPart, []Failure) {
	if r == nil {
		return nil, nil
	}
	var parts []contract.SystemPart
	var failures []Failure
	for _, h := range r.prompt {
		extra, err := safePrompt(ctx, h.fn, pc)
		if err != nil {
			failures = append(failures, Failure{Extension: h.ext, Hook: "SystemPrompt", Err: err})
			continue
		}
		for _, p := range extra {
			if len(p.ID) < 4 || p.ID[:4] != "ext:" {
				p.ID = "ext:" + h.ext + ":" + p.ID
			}
			parts = append(parts, p)
		}
	}
	return parts, failures
}

func safePrompt(ctx context.Context, fn contract.PromptContributor, pc contract.PromptContext) (parts []contract.SystemPart, err error) {
	defer func() {
		if v := recover(); v != nil {
			parts, err = nil, fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(ctx, pc)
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
