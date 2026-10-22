package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Typed is a contract.Tool whose arguments decode into P. The engine validates arguments
// against the schema before calling it; Typed then decodes them strictly (unknown fields
// are an error), so P should mirror the schema.
type Typed[P any] struct {
	spec contract.ToolSpec
	run  func(ctx context.Context, params P, tc *contract.ToolContext) (contract.ToolResult, error)
	conc func(params P, tc *contract.ToolContext) contract.Concurrency
}

// New builds a Typed tool. Its concurrency defaults to exclusive; see WithConcurrency.
func New[P any](spec contract.ToolSpec, run func(ctx context.Context, params P, tc *contract.ToolContext) (contract.ToolResult, error)) *Typed[P] {
	return &Typed[P]{spec: spec, run: run}
}

// WithConcurrency sets how calls are scheduled and returns t.
func (t *Typed[P]) WithConcurrency(fn func(params P, tc *contract.ToolContext) contract.Concurrency) *Typed[P] {
	t.conc = fn
	return t
}

// Spec implements contract.Tool.
func (t *Typed[P]) Spec() contract.ToolSpec { return t.spec }

// Concurrency implements contract.Tool. Undecodable arguments are scheduled exclusively.
func (t *Typed[P]) Concurrency(args json.RawMessage, tc *contract.ToolContext) contract.Concurrency {
	if t.conc == nil {
		return contract.Concurrency{Mode: contract.ConcurrencyExclusive}
	}
	p, err := Decode[P](args)
	if err != nil {
		return contract.Concurrency{Mode: contract.ConcurrencyExclusive}
	}
	return t.conc(p, tc)
}

// Execute implements contract.Tool.
func (t *Typed[P]) Execute(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
	p, err := Decode[P](args)
	if err != nil {
		return contract.ToolResult{}, fmt.Errorf("invalid arguments for %s: %w", t.spec.Name, err)
	}
	return t.run(ctx, p, tc)
}

// Decode strictly decodes JSON arguments into P (unknown fields are an error).
func Decode[P any](args json.RawMessage) (P, error) {
	var p P
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	err := dec.Decode(&p)
	return p, err
}

// Text returns a successful result with one text block.
func Text(s string) contract.ToolResult {
	return contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: s}}}
}

// Fail returns an IsError result with msg for the model.
func Fail(msg string) contract.ToolResult {
	r := Text(msg)
	r.IsError = true
	return r
}

// WithDetails returns r with details encoded as JSON. Encoding failures are reported in
// the details themselves rather than dropped silently.
func WithDetails[D any](r contract.ToolResult, details D) contract.ToolResult {
	data, err := json.Marshal(details)
	if err != nil {
		data, _ = json.Marshal(map[string]string{"detailsError": err.Error()})
	}
	r.Details = data
	return r
}

// Shared returns a shared Concurrency.
func Shared() contract.Concurrency { return contract.Concurrency{Mode: contract.ConcurrencyShared} }

// Exclusive returns an exclusive Concurrency.
func Exclusive() contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyExclusive}
}

// Keyed returns a keyed Concurrency over keys.
func Keyed(keys ...string) contract.Concurrency {
	return contract.Concurrency{Mode: contract.ConcurrencyKeyed, Keys: keys}
}
