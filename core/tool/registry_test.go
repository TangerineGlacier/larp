package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

type fakeTool struct{ spec contract.ToolSpec }

func (f fakeTool) Spec() contract.ToolSpec { return f.spec }
func (fakeTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return Exclusive()
}

func (fakeTool) Execute(context.Context, json.RawMessage, *contract.ToolContext) (contract.ToolResult, error) {
	return Text("ok"), nil
}

func tl(name, desc string) fakeTool {
	return fakeTool{contract.ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type":"object"}`)}}
}

func names(specs []contract.ToolSpec) string {
	n := make([]string, len(specs))
	for i, s := range specs {
		n[i] = s.Name
	}
	return strings.Join(n, ",")
}

func TestRegistryAddReplaceRemove(t *testing.T) {
	r, err := NewRegistry(tl("read", "r"), tl("bash", "b"), tl("ls", "l"))
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	r.OnChange(func() { changes++ })

	if err := r.Add(tl("bash", "dup")); !errors.Is(err, ErrDuplicateTool) {
		t.Errorf("duplicate Add err = %v", err)
	}
	if err := r.Replace(tl("bash", "sandboxed")); err != nil {
		t.Fatal(err)
	}
	if names(r.Specs()) != "read,bash,ls" {
		t.Errorf("Replace moved the tool: %s", names(r.Specs()))
	}
	if b, _ := r.Get("bash"); b.Spec().Description != "sandboxed" {
		t.Error("Replace did not override")
	}
	if err := r.Replace(tl("grep", "g")); err != nil || names(r.Specs()) != "read,bash,ls,grep" {
		t.Errorf("Replace of a new name should append: %v %s", err, names(r.Specs()))
	}
	if !r.Remove("ls") || r.Remove("ls") {
		t.Error("Remove should report existence once")
	}
	if _, ok := r.Get("ls"); ok {
		t.Error("removed tool still present")
	}
	if len(r.List()) != 3 || names(r.Specs()) != "read,bash,grep" {
		t.Errorf("after remove: %s", names(r.Specs()))
	}
	if changes != 3 { // replace, replace(append), remove; failed Add and second Remove don't count
		t.Errorf("OnChange fired %d times, want 3", changes)
	}
}

func TestRegistryRejectsInvalidTools(t *testing.T) {
	r, _ := NewRegistry()
	cases := map[string]contract.Tool{
		"nil":             nil,
		"bad name":        tl("9lives", "x"),
		"space in name":   tl("my tool", "x"),
		"long name":       tl(strings.Repeat("a", 65), "x"),
		"no description":  tl("ok", ""),
		"empty schema":    fakeTool{contract.ToolSpec{Name: "a", Description: "d"}},
		"not json":        fakeTool{contract.ToolSpec{Name: "a", Description: "d", InputSchema: json.RawMessage(`{`)}},
		"not object":      fakeTool{contract.ToolSpec{Name: "a", Description: "d", InputSchema: json.RawMessage(`{"type":"string"}`)}},
		"invalid keyword": fakeTool{contract.ToolSpec{Name: "a", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":"strng"}}}`)}},
	}
	for name, tool := range cases {
		if err := r.Add(tool); err == nil {
			t.Errorf("%s: Add accepted it", name)
		}
		if err := r.Replace(tool); err == nil {
			t.Errorf("%s: Replace accepted it", name)
		}
	}
	if _, err := NewRegistry(tl("a", "x"), tl("a", "y")); err == nil {
		t.Error("NewRegistry accepted duplicates")
	}
}

func TestRegistryConcurrentUse(t *testing.T) {
	r, _ := NewRegistry()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "t" + strings.Repeat("x", i)
			_ = r.Add(tl(name, "d"))
			r.Specs()
			r.Get(name)
			_ = r.Replace(tl(name, "e"))
		}()
	}
	wg.Wait()
	if len(r.List()) != 20 {
		t.Errorf("got %d tools", len(r.List()))
	}
}
