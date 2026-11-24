package larptest

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/TangerineGlacier/larp/core/contract"
)

// CheckEventOrder verifies the event-stream guarantees documented in docs/events.md and
// returns every violation found (joined), or nil. Engine tests run it on every stream;
// UI teammates can run it on recorded streams.
//
// Guarantees checked:
//   - Seq strictly increases. Runs do not interleave.
//   - Each run starts with agent_start and ends with agent_end, exactly once.
//   - Turns are numbered 1, 2, … and every turn_start has a matching turn_end.
//   - In a turn: user messages, then at most one assistant message, then tool events.
//   - Deltas and provider_retry occur only inside the streaming assistant message and
//     refer to its ID; tool_call_end args are JSON objects.
//   - Every tool call in a finished assistant message gets exactly one
//     tool_execution_start, one tool_execution_end, and one toolResult message, with
//     tool-result messages in call order, each after its tool_execution_end.
//   - turn_end carries the turn's assistant message and tool results.
//   - approval_request comes after the assistant message and before the call's
//     tool_execution_start, and is closed by an approval_resolved before turn_end; an
//     approval_resolved may also stand alone (by "no_ui"), but never after the call started.
//   - compaction_start and compaction_end alternate, and a run does not end mid-compaction.
func CheckEventOrder(events []contract.Event) error {
	c := &orderChecker{}
	for i, e := range events {
		c.idx, c.ev = i, e
		c.check()
	}
	if c.run != nil {
		c.fail("stream ended inside run %q (no agent_end)", c.run.id)
	}
	return errors.Join(c.errs...)
}

type orderChecker struct {
	errs    []error
	idx     int
	ev      contract.Event
	lastSeq int64
	seen    bool
	ended   map[string]bool
	run     *runState
}

type runState struct {
	id         string
	inTurn     *turnState
	lastTurn   int
	compacting bool
}

type turnState struct {
	number      int
	sawAssist   bool
	assistant   *contract.AssistantMessage // final assistant message, after its message_end
	streamingID string                     // assistant message currently streaming
	openMsgID   string                     // non-assistant message between start and end
	calls       []*contract.ToolCallBlock
	execStarted map[string]bool
	execEnded   map[string]bool
	asking      map[string]bool // approval_request sent and not yet resolved
	results     []string        // tool call IDs of tool-result messages, in emission order
	resultMsgs  []string        // tool-result message IDs
}

func (c *orderChecker) fail(format string, args ...any) {
	prefix := fmt.Sprintf("event %d", c.idx)
	if c.ev != nil {
		prefix = fmt.Sprintf("event %d (seq %d, %s)", c.idx, c.ev.Meta().Seq, c.ev.Type())
	}
	c.errs = append(c.errs, fmt.Errorf(prefix+": "+format, args...))
}

func (c *orderChecker) check() {
	meta := c.ev.Meta()
	if c.seen && meta.Seq <= c.lastSeq {
		c.fail("seq %d is not greater than previous %d", meta.Seq, c.lastSeq)
	}
	c.seen, c.lastSeq = true, meta.Seq
	if c.ended == nil {
		c.ended = map[string]bool{}
	}

	if c.ev.Type() == contract.EventAgentStart {
		if c.run != nil {
			c.fail("agent_start for run %q while run %q is still open", meta.RunID, c.run.id)
		}
		if c.ended[meta.RunID] {
			c.fail("agent_start for run %q, which already ended", meta.RunID)
		}
		c.run = &runState{id: meta.RunID}
		return
	}
	if c.run == nil {
		c.fail("event outside any run (missing agent_start)")
		return
	}
	if meta.RunID != c.run.id {
		c.fail("run ID %q inside run %q (runs must not interleave)", meta.RunID, c.run.id)
	}

	t := c.run.inTurn
	switch e := c.ev.(type) {
	case *contract.AgentEnd:
		if c.run.compacting {
			c.fail("agent_end inside a compaction (missing compaction_end)")
		}
		if t != nil {
			c.fail("agent_end inside turn %d (missing turn_end)", t.number)
		}
		if e.Turns != c.run.lastTurn {
			c.fail("agent_end.turns = %d, but %d turns ran", e.Turns, c.run.lastTurn)
		}
		c.ended[c.run.id] = true
		c.run = nil
	case *contract.TurnStart:
		if t != nil {
			c.fail("turn_start %d inside turn %d", e.Turn, t.number)
		}
		if e.Turn != c.run.lastTurn+1 {
			c.fail("turn %d follows turn %d", e.Turn, c.run.lastTurn)
		}
		c.run.inTurn = &turnState{number: e.Turn, execStarted: map[string]bool{}, execEnded: map[string]bool{}}
		c.run.lastTurn = e.Turn
	case *contract.TurnEnd:
		c.checkTurnEnd(t, e)
		c.run.inTurn = nil
	case *contract.MessageStart:
		c.checkMessageStart(t, e)
	case *contract.MessageEnd:
		c.checkMessageEnd(t, e)
	case *contract.TextDelta:
		c.requireStreaming(t, e.MessageID)
	case *contract.ThinkingDelta:
		c.requireStreaming(t, e.MessageID)
	case *contract.ToolCallStart:
		c.requireStreaming(t, e.MessageID)
	case *contract.ToolCallArgsDelta:
		c.requireStreaming(t, e.MessageID)
	case *contract.ToolCallEnd:
		c.requireStreaming(t, e.MessageID)
		if !isObject(e.Args) {
			c.fail("tool_call_end %s args %s are not a JSON object", e.ToolCallID, e.Args)
		}
	case *contract.ProviderRetry:
		if t == nil || t.streamingID == "" {
			c.fail("provider_retry outside a streaming assistant message")
		}
	case *contract.UsageReport:
		if e.Purpose == "" && (t == nil || t.assistant == nil || t.number != e.Turn) {
			c.fail("usage for turn %d outside that turn's finished assistant message", e.Turn)
		}
	case *contract.ApprovalRequested:
		c.checkToolCallKnown(t, e.ToolCallID)
		if t != nil {
			if t.execStarted[e.ToolCallID] {
				c.fail("approval_request for %s after its tool_execution_start", e.ToolCallID)
			}
			if t.asking[e.ToolCallID] {
				c.fail("approval_request for %s twice", e.ToolCallID)
			}
			if t.asking == nil {
				t.asking = map[string]bool{}
			}
			t.asking[e.ToolCallID] = true
		}
	case *contract.ApprovalResolved:
		c.checkToolCallKnown(t, e.ToolCallID)
		if t != nil {
			if t.execStarted[e.ToolCallID] {
				c.fail("approval_resolved for %s after its tool_execution_start", e.ToolCallID)
			}
			delete(t.asking, e.ToolCallID)
		}
	case *contract.ToolExecutionStart:
		c.checkToolCallKnown(t, e.ToolCallID)
		if t != nil {
			if t.execStarted[e.ToolCallID] {
				c.fail("tool_execution_start for %s twice", e.ToolCallID)
			}
			t.execStarted[e.ToolCallID] = true
		}
	case *contract.ToolExecutionUpdate:
		c.checkToolCallKnown(t, e.ToolCallID)
		if t != nil && (!t.execStarted[e.ToolCallID] || t.execEnded[e.ToolCallID]) {
			c.fail("tool_execution_update for %s outside its start/end", e.ToolCallID)
		}
	case *contract.ToolExecutionEnd:
		c.checkToolCallKnown(t, e.ToolCallID)
		if t != nil {
			if !t.execStarted[e.ToolCallID] {
				c.fail("tool_execution_end for %s before its start", e.ToolCallID)
			}
			if t.execEnded[e.ToolCallID] {
				c.fail("tool_execution_end for %s twice", e.ToolCallID)
			}
			t.execEnded[e.ToolCallID] = true
		}
	case *contract.CompactionStart:
		if c.run.compacting {
			c.fail("compaction_start inside a compaction")
		}
		c.run.compacting = true
	case *contract.CompactionEnd:
		if !c.run.compacting {
			c.fail("compaction_end without compaction_start")
		}
		c.run.compacting = false
	case *contract.ErrorEvent, *contract.QueueUpdate:
		// Allowed anywhere inside a run.
	}
}

func (c *orderChecker) requireStreaming(t *turnState, id string) {
	if t == nil || t.streamingID == "" {
		c.fail("delta outside a streaming assistant message")
		return
	}
	if id != t.streamingID {
		c.fail("delta for message %q while %q is streaming", id, t.streamingID)
	}
}

func (c *orderChecker) checkMessageStart(t *turnState, e *contract.MessageStart) {
	if t == nil {
		c.fail("message_start outside a turn")
		return
	}
	if t.streamingID != "" || t.openMsgID != "" {
		c.fail("message_start %s while another message is open", e.Message.MessageID())
	}
	switch m := e.Message.(type) {
	case *contract.UserMessage:
		if t.sawAssist {
			c.fail("user message %s after the turn's assistant message", m.ID)
		}
		t.openMsgID = m.ID
	case *contract.AssistantMessage:
		if t.sawAssist {
			c.fail("second assistant message %s in turn %d", m.ID, t.number)
		}
		t.sawAssist, t.streamingID = true, m.ID
	case *contract.ToolResultMessage:
		if t.assistant == nil {
			c.fail("tool result %s before the assistant message finished", m.ID)
		}
		t.openMsgID = m.ID
	}
}

func (c *orderChecker) checkMessageEnd(t *turnState, e *contract.MessageEnd) {
	if t == nil {
		c.fail("message_end outside a turn")
		return
	}
	id := e.Message.MessageID()
	switch m := e.Message.(type) {
	case *contract.AssistantMessage:
		if t.streamingID != id {
			c.fail("message_end for assistant %s that is not streaming (streaming %q)", id, t.streamingID)
		}
		t.streamingID, t.assistant = "", m
		t.calls = m.ToolCalls()
	case *contract.ToolResultMessage:
		if t.openMsgID != id {
			c.fail("message_end for %s without its message_start", id)
		}
		t.openMsgID = ""
		next := len(t.results)
		switch {
		case next >= len(t.calls):
			c.fail("extra tool result %s for call %s", id, m.ToolCallID)
		case t.calls[next].ID != m.ToolCallID:
			c.fail("tool result for %s, but call order expects %s", m.ToolCallID, t.calls[next].ID)
		case !t.execEnded[m.ToolCallID]:
			c.fail("tool result for %s before its tool_execution_end", m.ToolCallID)
		}
		t.results = append(t.results, m.ToolCallID)
		t.resultMsgs = append(t.resultMsgs, id)
	default:
		if t.openMsgID != id {
			c.fail("message_end for %s without its message_start", id)
		}
		t.openMsgID = ""
	}
}

func (c *orderChecker) checkToolCallKnown(t *turnState, id string) {
	if t == nil || t.assistant == nil {
		c.fail("tool execution event for %s before the assistant message finished", id)
		return
	}
	if !slices.ContainsFunc(t.calls, func(b *contract.ToolCallBlock) bool { return b.ID == id }) {
		c.fail("tool execution event for unknown call %s", id)
	}
}

func (c *orderChecker) checkTurnEnd(t *turnState, e *contract.TurnEnd) {
	if t == nil {
		c.fail("turn_end %d without turn_start", e.Turn)
		return
	}
	if e.Turn != t.number {
		c.fail("turn_end %d closes turn %d", e.Turn, t.number)
	}
	if t.streamingID != "" || t.openMsgID != "" {
		c.fail("turn_end while a message is open")
	}
	for id := range t.asking {
		c.fail("turn_end with the approval request for %s unresolved", id)
	}
	switch {
	case t.assistant == nil && e.Message != nil:
		c.fail("turn_end carries assistant %s, but none finished in the turn", e.Message.ID)
	case t.assistant != nil && (e.Message == nil || e.Message.ID != t.assistant.ID):
		c.fail("turn_end message does not match the turn's assistant message %s", t.assistant.ID)
	}
	for _, call := range t.calls {
		if !t.execStarted[call.ID] || !t.execEnded[call.ID] {
			c.fail("tool call %s has no complete tool_execution_start/end", call.ID)
		}
	}
	if len(t.results) != len(t.calls) {
		c.fail("%d tool calls but %d tool results in turn %d", len(t.calls), len(t.results), t.number)
	}
	got := make([]string, 0, len(e.ToolResults))
	for _, r := range e.ToolResults {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, t.resultMsgs) {
		c.fail("turn_end tool results %v, emitted %v", got, t.resultMsgs)
	}
}

func isObject(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal(raw, &obj) == nil && obj != nil
}
