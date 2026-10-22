package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

var editSpec = contract.ToolSpec{Name: "edit", Description: "edit", InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string"},
    "count": {"type": "integer", "minimum": 1},
    "mode": {"enum": ["fast", "safe"]},
    "edits": {"type": "array", "minItems": 1, "items": {
      "type": "object",
      "properties": {"oldText": {"type": "string"}, "newText": {"type": "string"}},
      "required": ["oldText", "newText"], "additionalProperties": false}}
  },
  "required": ["path"], "additionalProperties": false}`)}

func problems(t *testing.T, args string) []string {
	t.Helper()
	err := ValidateArgs(editSpec, json.RawMessage(args))
	if err == nil {
		return nil
	}
	var ae *ArgsError
	if !errors.As(err, &ae) {
		t.Fatalf("error %T is not *ArgsError", err)
	}
	return ae.Problems
}

func TestValidateArgsAccepts(t *testing.T) {
	for _, ok := range []string{`{"path":"a"}`, `{"path":"a","count":2,"mode":"safe","edits":[{"oldText":"x","newText":"y"}]}`} {
		if p := problems(t, ok); p != nil {
			t.Errorf("%s rejected: %v", ok, p)
		}
	}
}

func TestValidateArgsProblems(t *testing.T) {
	tests := []struct{ args, want string }{
		{`{}`, "params: missing property 'path'"},
		{`{"path":5}`, "params.path: got number, want string"},
		{`{"path":"a","bogus":1}`, "params: additional properties 'bogus' not allowed"},
		{`{"path":"a","mode":"turbo"}`, "params.mode: value must be one of 'fast', 'safe'"},
		{`{"path":"a","count":0}`, "params.count: minimum: got 0, want 1"},
		{`{"path":"a","count":1.5}`, "params.count: got number, want integer"},
		{`{"path":"a","edits":[]}`, "params.edits: minItems: got 0, want 1"},
		{`{"path":"a","edits":[{"oldText":"x"}]}`, "params.edits[0]: missing property 'newText'"},
		{`{"path":"a","edits":[{"oldText":"x","newText":"y","extra":true}]}`, "params.edits[0]: additional properties 'extra' not allowed"},
		{`{"path":"a","edits":[{"oldText":1,"newText":"y"}]}`, "params.edits[0].oldText: got number, want string"},
		{`[1]`, "params: got array, want object"},
		{`{bad`, "arguments are not valid JSON"},
	}
	for _, tt := range tests {
		got := strings.Join(problems(t, tt.args), " | ")
		if !strings.Contains(got, tt.want) {
			t.Errorf("args %s: problems %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestValidateArgsListsEveryProblem(t *testing.T) {
	got := problems(t, `{"count":"x","mode":"c"}`)
	if len(got) != 3 {
		t.Errorf("want 3 problems (path missing, count type, mode enum), got %v", got)
	}
	err := ValidateArgs(editSpec, json.RawMessage(`{"count":"x"}`))
	msg := err.Error()
	if !strings.HasPrefix(msg, `Invalid arguments for tool "edit":`) || !strings.Contains(msg, "\n- params") || !strings.Contains(msg, "call it again") {
		t.Errorf("message:\n%s", msg)
	}
}

func TestValidateArgsTruncatesLongValues(t *testing.T) {
	spec := contract.ToolSpec{Name: "t", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"const":"` + strings.Repeat("v", 500) + `"}}}`)}
	err := ValidateArgs(spec, json.RawMessage(`{"x":"nope"}`))
	var ae *ArgsError
	if !errors.As(err, &ae) || len(ae.Problems) != 1 {
		t.Fatalf("err = %v", err)
	}
	msg := strings.TrimPrefix(ae.Problems[0], "params.x: ")
	if r := []rune(msg); len(r) != maxMessageRunes+1 || !strings.HasSuffix(msg, "…") {
		t.Errorf("message has %d runes, want %d + ellipsis: %q", len(r), maxMessageRunes, msg)
	}
}

func TestValidateArgsBrokenSchema(t *testing.T) {
	err := ValidateArgs(contract.ToolSpec{Name: "x", InputSchema: json.RawMessage(`{"type":"array"}`)}, json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "schema is broken") {
		t.Errorf("err = %v", err)
	}
}

func TestSchemaCompiledOnce(t *testing.T) {
	a, err := compileSchema(editSpec.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := compileSchema(editSpec.InputSchema)
	if a != b {
		t.Error("schema compiled twice")
	}
}

type editParams struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

func TestTypedTool(t *testing.T) {
	var gotPath string
	tool := New(editSpec, func(_ context.Context, p editParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		gotPath = p.Path
		return WithDetails(Text("done "+tc.ToolCallID), map[string]int{"count": p.Count}), nil
	})
	if tool.Spec().Name != "edit" {
		t.Error("spec")
	}
	if c := tool.Concurrency(json.RawMessage(`{"path":"a"}`), nil); c.Mode != contract.ConcurrencyExclusive {
		t.Errorf("default concurrency = %v", c)
	}
	res, err := tool.Execute(context.Background(), json.RawMessage(`{"path":"a.go","count":3}`), &contract.ToolContext{ToolCallID: "c9"})
	if err != nil || gotPath != "a.go" || res.Content.Text() != "done c9" || string(res.Details) != `{"count":3}` {
		t.Fatalf("Execute = %+v, %v (path %q)", res, err, gotPath)
	}
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{"path":"a","mode":"x"}`), nil); err == nil {
		t.Error("strict decode accepted a field missing from the params struct")
	}

	tool.WithConcurrency(func(p editParams, _ *contract.ToolContext) contract.Concurrency { return Keyed(p.Path) })
	if c := tool.Concurrency(json.RawMessage(`{"path":"a.go"}`), nil); c.Mode != contract.ConcurrencyKeyed || c.Keys[0] != "a.go" {
		t.Errorf("keyed concurrency = %+v", c)
	}
	if c := tool.Concurrency(json.RawMessage(`{"path":1}`), nil); c.Mode != contract.ConcurrencyExclusive {
		t.Errorf("undecodable args should be exclusive, got %+v", c)
	}
}

func TestResultHelpers(t *testing.T) {
	f := Fail("nope")
	if !f.IsError || f.Content.Text() != "nope" {
		t.Errorf("Fail = %+v", f)
	}
	bad := WithDetails(Text("x"), map[string]any{"ch": make(chan int)})
	if !strings.Contains(string(bad.Details), "detailsError") {
		t.Errorf("unencodable details = %s", bad.Details)
	}
	if Shared().Mode != contract.ConcurrencyShared || Exclusive().Mode != contract.ConcurrencyExclusive {
		t.Error("concurrency helpers")
	}
}
