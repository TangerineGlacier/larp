package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func stubBlocks(s string) contract.Blocks { return contract.Blocks{&contract.TextBlock{Text: s}} }

func toolResultText(msgs contract.Messages, callID string) string {
	for _, m := range msgs {
		if tr, ok := m.(*contract.ToolResultMessage); ok && tr.ToolCallID == callID {
			return tr.Content.Text()
		}
	}
	return "<none>"
}

// CORE-110: a PrepareRequest hook's ContextEdits shorten a tool result for good: this request, every
// later one, the agent's conversation and the session (as a context_edit entry, so a resumed session
// and pi see the same view) all carry the replacement, and the original stays in the session file.
func TestContextEditsArePermanent(t *testing.T) {
	s := newSession(t)
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCallID("c1", "echo", `{"text":"first"}`).Build(),
		larptest.Turn().Text("one").Build(),
		larptest.Turn().Text("two").Build(),
	)
	var target string
	a := hookAgent(t, m, func(o *Options) { o.Session = s }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			for _, msg := range st.Messages {
				if tr, ok := msg.(*contract.ToolResultMessage); ok && tr.ToolCallID == "c1" && st.Turn == 2 {
					target = tr.MessageID()
					st.ContextEdits = append(st.ContextEdits, contract.ContextEdit{MessageID: target, Content: stubBlocks("[evicted echo]")})
				}
			}
			return nil
		})
	}))
	run(t, a, "go")
	run(t, a, "again")

	reqs := m.Requests()
	if got := toolResultText(reqs[0].Messages, "c1"); got != "<none>" {
		t.Errorf("request 1 has the result already: %q", got)
	}
	for i, req := range reqs[1:] {
		if got := toolResultText(req.Messages, "c1"); got != "[evicted echo]" {
			t.Errorf("request %d sent %q", i+2, got)
		}
	}
	if got := toolResultText(a.Messages(), "c1"); got != "[evicted echo]" {
		t.Errorf("the conversation holds %q", got)
	}
	// The session: one context_edit entry aiming at the tool result's entry, the original untouched,
	// and the context a resume builds shows the stub.
	var edit *contract.ContextEditEntry
	var original string
	for _, e := range s.Entries() {
		switch e := e.(type) {
		case *contract.ContextEditEntry:
			if edit != nil {
				t.Error("more than one context edit")
			}
			edit = e
		case *contract.MessageEntry:
			if tr, ok := e.Message.(*contract.ToolResultMessage); ok && tr.ToolCallID == "c1" {
				original = tr.Content.Text()
			}
		}
	}
	if edit == nil || edit.Replacement == nil || edit.Replacement.Content.Text() != "[evicted echo]" {
		t.Fatalf("context edit %+v", edit)
	}
	if !strings.Contains(original, "echo: first") {
		t.Errorf("the original was changed: %q", original)
	}
	rebuilt, _, err := s.BuildContext()
	if err != nil {
		t.Fatal(err)
	}
	if got := toolResultText(rebuilt, "c1"); got != "[evicted echo]" {
		t.Errorf("a resume rebuilds %q", got)
	}
}

// Edits the engine cannot apply are reported and skipped; the others in the same request still apply.
func TestContextEditsThatCannotApplyAreSkipped(t *testing.T) {
	pinned := &contract.ToolResultMessage{ID: "tr_p", ToolCallID: "cp", ToolName: "echo", Content: stubBlocks("keep me"), Pinned: true}
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	seed := contract.Messages{
		&contract.UserMessage{ID: "u0", Content: stubBlocks("earlier")},
		&contract.AssistantMessage{ID: "a0", Content: contract.Blocks{&contract.ToolCallBlock{ID: "cp", Name: "echo", Args: []byte(`{"text":"p"}`)}}, StopReason: contract.StopToolUse},
		pinned,
		&contract.ToolResultMessage{ID: "tr_x", ToolCallID: "cx", ToolName: "echo", Content: stubBlocks("long output")},
	}
	a := hookAgent(t, m, func(o *Options) { o.Messages = seed }, nil, oneExt(func(api contract.ExtensionAPI) {
		api.PrepareRequest(func(_ context.Context, st *contract.RequestState) error {
			st.ContextEdits = []contract.ContextEdit{
				{MessageID: "tr_p", Content: stubBlocks("x")},                                                 // pinned
				{MessageID: "nope", Content: stubBlocks("x")},                                                 // unknown
				{MessageID: "u0", Content: stubBlocks("x")},                                                   // not a tool result
				{MessageID: "tr_x", Content: nil},                                                             // empty
				{MessageID: "tr_x", Content: contract.Blocks{&contract.ToolCallBlock{ID: "z", Name: "echo"}}}, // wrong blocks
				{MessageID: "tr_x", Content: stubBlocks("short")},                                             // fine
				{MessageID: "tr_x", Content: stubBlocks("shorter")},                                           // twice
			}
			return nil
		})
	}))
	events, _ := run(t, a, "go")
	var problems int
	for _, e := range events {
		if ev, ok := e.(*contract.ErrorEvent); ok && ev.Code == "prepare_request" && strings.Contains(ev.Message, "context edit") {
			problems++
		}
	}
	if problems != 6 {
		t.Errorf("%d problems reported, want 6", problems)
	}
	req := m.Requests()[0].Messages
	if toolResultText(req, "cp") != "keep me" || toolResultText(req, "cx") != "short" {
		t.Errorf("request: pinned %q, edited %q", toolResultText(req, "cp"), toolResultText(req, "cx"))
	}
}
