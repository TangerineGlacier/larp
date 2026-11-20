package rpc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

type uiExt struct {
	build func(contract.ToolCallInfo) *contract.ApprovalRequest
}

func (uiExt) Name() string { return "gate" }

func (e uiExt) Setup(api contract.ExtensionAPI) error {
	api.BeforeToolCall(func(_ context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
		return contract.BeforeDecision{Ask: e.build(c)}, nil
	})
	return nil
}

type echoParams struct {
	Text string `json:"text"`
}

func echoTool() contract.Tool {
	return tool.New(contract.ToolSpec{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)},
		func(_ context.Context, p echoParams, _ *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("echo: " + p.Text), nil
		})
}

// askServer starts a server whose model calls echo once and whose hook asks about it.
func askServer(t *testing.T, build func(contract.ToolCallInfo) *contract.ApprovalRequest, tune func(*Options)) *client {
	t.Helper()
	p := larptest.NewMockProvider(larptest.Turn().ToolCall("echo", `{"text":"hi"}`).Build(), larptest.Turn().Text("done").Build())
	opts := Options{Provider: p, Tools: []contract.Tool{echoTool()}, Extensions: []contract.Extension{uiExt{build}}}
	if tune != nil {
		tune(&opts)
	}
	return startServer(t, opts)
}

func ruleAsk(contract.ToolCallInfo) *contract.ApprovalRequest {
	return &contract.ApprovalRequest{Title: "Run echo?", Message: "it prints text", Tier: "low", Rule: "echo(*)"}
}

func (c *client) promptAndAsk() (*contract.RPCExtensionUIRequest, []contract.Event) {
	c.t.Helper()
	c.send(map[string]any{"type": "prompt", "message": "go"})
	var events []contract.Event
	for {
		l := c.next()
		switch {
		case l.UIRequest != nil:
			return l.UIRequest, events
		case l.Event != nil:
			events = append(events, l.Event.Event)
		}
	}
}

func (c *client) answer(v any) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	c.raw(string(b))
}

func toolResult(events []contract.Event) (string, bool) {
	for _, e := range events {
		if end, ok := e.(*contract.ToolExecutionEnd); ok {
			return end.Result.Content.Text(), end.Result.IsError
		}
	}
	return "", false
}

func resolved(events []contract.Event) *contract.ApprovalResolved {
	for _, e := range events {
		if r, ok := e.(*contract.ApprovalResolved); ok {
			return r
		}
	}
	return nil
}

func TestApprovalSelect(t *testing.T) {
	c := askServer(t, ruleAsk, func(o *Options) { o.ApprovalTimeout = time.Minute })
	c.next() // ready
	req, _ := c.promptAndAsk()
	if req.Type != "extension_ui_request" || req.Method != "select" || req.ID == "" {
		t.Fatalf("request %+v", req)
	}
	if strings.Join(req.Options, "|") != "Allow once|Allow always|Deny" {
		t.Errorf("options %v", req.Options)
	}
	if !strings.HasPrefix(req.Title, "Run echo?") || !strings.Contains(req.Title, "it prints text") || !strings.Contains(req.Title, `echo {"text":"hi"}`) {
		t.Errorf("title %q", req.Title)
	}
	if req.Timeout != 60000 || req.ToolName != "echo" || req.ToolCallID == "" || string(req.Args) != `{"text":"hi"}` || req.Tier != "low" || req.Rule != "echo(*)" {
		t.Errorf("request fields %+v", req)
	}
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "Allow always"})
	events := c.until(contract.EventAgentEnd)
	if text, isErr := toolResult(events); text != "echo: hi" || isErr {
		t.Errorf("tool result %q (error %v)", text, isErr)
	}
	r := resolved(events)
	if r == nil || r.Choice != contract.AllowAlways || r.By != contract.ByUser || r.Rule != "echo(*)" {
		t.Errorf("resolved %+v", r)
	}
}

func TestApprovalSelectDenyWithNoteAndEditedRule(t *testing.T) {
	c := askServer(t, ruleAsk, nil)
	c.next()
	req, _ := c.promptAndAsk()
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "Deny", "message": "use the copy"})
	events := c.until(contract.EventAgentEnd)
	text, isErr := toolResult(events)
	if !isErr || !strings.Contains(text, "The user says: use the copy") {
		t.Errorf("tool result %q (error %v)", text, isErr)
	}
	if r := resolved(events); r == nil || r.Choice != contract.Deny || r.By != contract.ByUser {
		t.Errorf("resolved %+v", r)
	}

	// An edited rule travels with allow_always. The machine id works as the value, too.
	c2 := askServer(t, ruleAsk, nil)
	c2.next()
	req, _ = c2.promptAndAsk()
	c2.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "allow_always", "rule": "echo(hi)"})
	if r := resolved(c2.until(contract.EventAgentEnd)); r == nil || r.Rule != "echo(hi)" || r.Choice != contract.AllowAlways {
		t.Errorf("resolved %+v", r)
	}
}

func TestApprovalConfirm(t *testing.T) {
	noRule := func(contract.ToolCallInfo) *contract.ApprovalRequest {
		return &contract.ApprovalRequest{Title: "Run echo?", Message: "it prints text"}
	}
	for name, c := range map[string]struct {
		answer  map[string]any
		allowed bool
	}{
		"confirmed":     {map[string]any{"confirmed": true}, true},
		"not confirmed": {map[string]any{"confirmed": false}, false},
	} {
		t.Run(name, func(t *testing.T) {
			cl := askServer(t, noRule, nil)
			cl.next()
			req, _ := cl.promptAndAsk()
			if req.Method != "confirm" || len(req.Options) != 0 || req.Title != "Run echo?" || !strings.Contains(req.Message, "it prints text") {
				t.Fatalf("request %+v", req)
			}
			c.answer["type"], c.answer["id"] = "extension_ui_response", req.ID
			cl.answer(c.answer)
			text, isErr := toolResult(cl.until(contract.EventAgentEnd))
			if c.allowed == isErr || (c.allowed && text != "echo: hi") {
				t.Errorf("result %q (error %v)", text, isErr)
			}
		})
	}
}

func TestApprovalCancelled(t *testing.T) {
	c := askServer(t, ruleAsk, nil)
	c.next()
	req, _ := c.promptAndAsk()
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "cancelled": true})
	events := c.until(contract.EventAgentEnd)
	if text, isErr := toolResult(events); !isErr || !strings.Contains(text, "denied") {
		t.Errorf("result %q (error %v)", text, isErr)
	}
	if r := resolved(events); r == nil || r.Choice != contract.Deny || r.By != contract.ByUser {
		t.Errorf("resolved %+v", r)
	}
}

func TestApprovalBadAnswersDeny(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"unknown option": {"value": "Whenever"},
		"empty answer":   {},
	} {
		t.Run(name, func(t *testing.T) {
			c := askServer(t, ruleAsk, nil)
			c.next()
			req, _ := c.promptAndAsk()
			answer["type"], answer["id"] = "extension_ui_response", req.ID
			c.answer(answer)
			events := c.until(contract.EventAgentEnd)
			if r := resolved(events); r == nil || r.Choice != contract.Deny || r.By != contract.ByError {
				t.Errorf("resolved %+v", r)
			}
			if _, isErr := toolResult(events); !isErr {
				t.Error("the call ran")
			}
		})
	}
}

func TestApprovalIgnoresAnswersToUnknownQuestions(t *testing.T) {
	c := askServer(t, ruleAsk, nil)
	c.next()
	req, _ := c.promptAndAsk()
	c.answer(map[string]any{"type": "extension_ui_response", "id": "ui_999", "value": "Allow once"}) // no such question
	c.raw(`{"type":"extension_ui_response","id":`)                                                   // not JSON: logged, not answered
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "Allow once"})
	events := c.until(contract.EventAgentEnd)
	if text, _ := toolResult(events); text != "echo: hi" {
		t.Errorf("result %q", text)
	}
	// An answer after the question was answered is ignored too, and gets no response line.
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "Deny"})
	id := c.send(map[string]any{"type": "get_state"})
	if r, _ := c.response(id); !r.Success {
		t.Errorf("get_state after stray answers: %+v", r)
	}
}

func TestApprovalClientThatNeverAnswersTimesOut(t *testing.T) {
	c := askServer(t, ruleAsk, func(o *Options) { o.ApprovalTimeout = 60 * time.Millisecond })
	c.next()
	req, _ := c.promptAndAsk()
	if req.Timeout != 60 {
		t.Errorf("timeout %d", req.Timeout)
	}
	events := c.until(contract.EventAgentEnd)
	text, isErr := toolResult(events)
	if !isErr || !strings.Contains(text, "did not answer within 60ms") {
		t.Errorf("result %q (error %v)", text, isErr)
	}
	if r := resolved(events); r == nil || r.By != contract.ByTimeout || r.Choice != contract.Deny {
		t.Errorf("resolved %+v", r)
	}
	// The late answer changes nothing.
	c.answer(map[string]any{"type": "extension_ui_response", "id": req.ID, "value": "Allow once"})
	id := c.send(map[string]any{"type": "get_state"})
	if r, _ := c.response(id); !r.Success {
		t.Errorf("get_state: %+v", r)
	}
}

func TestApprovalAbortWhileQuestionIsOpen(t *testing.T) {
	c := askServer(t, ruleAsk, nil)
	c.next()
	req, _ := c.promptAndAsk()
	_ = req
	id := c.send(map[string]any{"type": "abort"})
	var events []contract.Event
	for {
		l := c.next()
		if l.Event != nil {
			events = append(events, l.Event.Event)
			if l.Event.Event.Type() == contract.EventAgentEnd {
				break
			}
		}
		_ = id
	}
	end := events[len(events)-1].(*contract.AgentEnd)
	if end.Reason != contract.EndAborted {
		t.Errorf("run ended %s", end.Reason)
	}
	if r := resolved(events); r == nil || r.By != contract.ByAbort {
		t.Errorf("resolved %+v", r)
	}
}

func TestApprovalDefaultTimeout(t *testing.T) {
	s := &server{}
	if s.approvalTimeout() != DefaultApprovalTimeout {
		t.Errorf("default %v", s.approvalTimeout())
	}
	s.opts.ApprovalTimeout = -1
	if s.approvalTimeout() != 0 {
		t.Errorf("negative must mean no limit, got %v", s.approvalTimeout())
	}
	s.opts.ApprovalTimeout = time.Second
	if s.approvalTimeout() != time.Second {
		t.Errorf("explicit %v", s.approvalTimeout())
	}
}
