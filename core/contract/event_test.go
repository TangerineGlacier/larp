package contract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func allEventSamples() []Event {
	meta := EventMeta{Seq: 7, TS: 1792000000000, RunID: "run_1"}
	am := &AssistantMessage{ID: "a1", Timestamp: 1, Content: Blocks{&TextBlock{Text: "hi"}}, Provider: "p", Model: "m", StopReason: StopEndTurn}
	tr := &ToolResultMessage{ID: "t1", Timestamp: 2, ToolCallID: "c1", ToolName: "ls", Content: Blocks{&TextBlock{Text: "a\n"}}}
	u := Usage{InputTokens: 10, OutputTokens: 2}
	return []Event{
		&AgentStart{EventMeta: meta, ContractVersion: ContractVersion, Model: ModelInfo{ID: "m", Provider: "p", ContextWindow: 1000, MaxOutputTokens: 100}, SessionID: "s"},
		&TurnStart{EventMeta: meta, Turn: 1},
		&MessageStart{EventMeta: meta, Message: &UserMessage{ID: "u1", Timestamp: 1, Content: Blocks{&TextBlock{Text: "q"}}, Origin: OriginPrompt}},
		&TextDelta{EventMeta: meta, MessageID: "a1", Index: 0, Delta: "h"},
		&ThinkingDelta{EventMeta: meta, MessageID: "a1", Index: 1, Delta: "t"},
		&ToolCallStart{EventMeta: meta, MessageID: "a1", Index: 2, ToolCallID: "c1", ToolName: "ls"},
		&ToolCallArgsDelta{EventMeta: meta, MessageID: "a1", ToolCallID: "c1", Delta: `{"pa`},
		&ToolCallEnd{EventMeta: meta, MessageID: "a1", ToolCallID: "c1", Args: json.RawMessage(`{"path":"."}`), ArgsError: ""},
		&MessageEnd{EventMeta: meta, Message: am},
		&ToolExecutionStart{EventMeta: meta, ToolCallID: "c1", ToolName: "ls", Args: json.RawMessage(`{"path":"."}`)},
		&ToolExecutionUpdate{EventMeta: meta, ToolCallID: "c1", ToolName: "ls", Update: ToolUpdate{Kind: UpdateProgress, Message: "half"}},
		&ToolExecutionEnd{EventMeta: meta, ToolCallID: "c1", ToolName: "ls", Result: ToolResult{Content: Blocks{&TextBlock{Text: "a"}}, Details: json.RawMessage(`{"n":1}`)}, DurationMs: 3},
		&UsageReport{EventMeta: meta, Turn: 1, Usage: u, Cumulative: u, Purpose: "compaction"},
		&TurnEnd{EventMeta: meta, Turn: 1, Message: am, ToolResults: []*ToolResultMessage{tr}},
		&DecisionMade{EventMeta: meta, ID: "d-1a2b", Hook: "route", Action: "route:frontier", Acted: true, Reason: "test failure ignored", Probability: 0.82},
		&ApprovalRequested{EventMeta: meta, ToolCallID: "c1", ToolName: "bash", Args: json.RawMessage(`{"command":"rm -rf build"}`), Title: "Run a shell command?", Message: "deletes a directory", Tier: "high", Options: []ApprovalChoice{AllowOnce, AllowAlways, Deny}, Rule: "Bash(rm -rf build)", TimeoutMs: 60000},
		&ApprovalResolved{EventMeta: meta, ToolCallID: "c1", ToolName: "bash", Choice: AllowAlways, By: ByUser, Rule: "Bash(rm -rf build)"},
		&ProviderRetry{EventMeta: meta, Attempt: 1, DelayMs: 500, Error: ProviderError{Message: "x", Code: ErrOverloaded, Retryable: true}},
		&QueueUpdate{EventMeta: meta, Steering: 2, FollowUp: 1},
		&CompactionStart{EventMeta: meta, Reason: "threshold", TokensBefore: 180000},
		&CompactionEnd{EventMeta: meta, TokensAfter: 40000, SummaryMessageID: "u9", Aborted: false},
		&ErrorEvent{EventMeta: meta, Message: "boom", Source: SourceTool, Code: "E1", Fatal: false},
		&AgentEnd{EventMeta: meta, Reason: EndCompleted, Turns: 1, Usage: u, FinalMessage: am},
	}
}

func TestEveryEventTypeRoundTrips(t *testing.T) {
	samples := allEventSamples()
	if len(samples) != len(eventFactories) {
		t.Fatalf("%d samples for %d event types; add the new type to allEventSamples", len(samples), len(eventFactories))
	}
	seen := map[EventType]bool{}
	for _, e := range samples {
		seen[e.Type()] = true
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("%T: %v", e, err)
		}
		if !strings.HasPrefix(string(data), `{"type":"`+string(e.Type())+`","seq":7,"ts":1792000000000,"runId":"run_1"`) {
			t.Errorf("%T: type and meta must lead the object: %s", e, data)
		}
		got, err := UnmarshalEvent(data)
		if err != nil {
			t.Fatalf("%T: UnmarshalEvent(%s): %v", e, data, err)
		}
		if diff := cmp.Diff(e, got); diff != "" {
			t.Errorf("%T round trip (-want +got):\n%s", e, diff)
		}
		again, _ := json.Marshal(got)
		if string(again) != string(data) {
			t.Errorf("%T: second encoding differs\n1: %s\n2: %s", e, data, again)
		}
	}
	for typ, newEvent := range eventFactories {
		if !seen[typ] {
			t.Errorf("no sample for %s", typ)
		}
		if newEvent().Type() != typ {
			t.Errorf("factory for %s builds %s", typ, newEvent().Type())
		}
	}
}

func TestEventTypeConstantsAllHaveFactories(t *testing.T) {
	for _, typ := range []EventType{
		EventAgentStart, EventTurnStart, EventMessageStart, EventTextDelta, EventThinkingDelta,
		EventToolCallStart, EventToolCallArgsDelta, EventToolCallEnd, EventMessageEnd, EventToolExecutionStart,
		EventDecision, EventApprovalRequest, EventApprovalResolved, EventToolExecutionUpdate, EventToolExecutionEnd, EventUsage, EventTurnEnd, EventProviderRetry,
		EventQueueUpdate, EventCompactionStart, EventCompactionEnd, EventError, EventAgentEnd,
	} {
		if _, ok := eventFactories[typ]; !ok {
			t.Errorf("%s has no factory", typ)
		}
	}
}

func TestSetMeta(t *testing.T) {
	var e Event = &TurnStart{Turn: 1}
	e.SetMeta(EventMeta{Seq: 3, TS: 4, RunID: "r"})
	if e.Meta() != (EventMeta{Seq: 3, TS: 4, RunID: "r"}) {
		t.Errorf("Meta() = %+v", e.Meta())
	}
}

func TestUnmarshalEventErrors(t *testing.T) {
	for input, want := range map[string]string{
		`{"type":"nope"}`:                    `unknown type "nope"`,
		`{"seq":1}`:                          `missing "type"`,
		`{"type":"turn_start","turn":"one"}`: `event "turn_start"`,
		`{"type":"message_start","message":{"role":"robot"}}`:                                                      `unknown role "robot"`,
		`{"type":"message_end","message":null}`:                                                                    "message",
		`{"type":"message_end","seq":"x","message":{}}`:                                                            `event "message_end"`,
		`{"type":"message_start","seq":"x"}`:                                                                       `event "message_start"`,
		`{"type":"turn_end","message":{"role":"assistant","content":[{"type":"image","mimeType":"a","data":""}]}}`: "not allowed",
	} {
		_, err := UnmarshalEvent([]byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("UnmarshalEvent(%s) error = %v, want %q", input, err, want)
		}
	}
}
