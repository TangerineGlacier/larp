package larptest

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// mutate returns a copy of the named fixture with f applied; f gets fresh decoded events.
func mutate(t *testing.T, name string, f func([]contract.Event) []contract.Event) []contract.Event {
	t.Helper()
	return f(FixtureStream(name))
}

func indexOf(events []contract.Event, typ contract.EventType, nth int) int {
	for i, e := range events {
		if e.Type() == typ {
			if nth == 0 {
				return i
			}
			nth--
		}
	}
	return -1
}

func remove(events []contract.Event, i int) []contract.Event {
	return slices.Delete(slices.Clone(events), i, i+1)
}

// renumber rewrites Seq so tests exercise the rule they target, not the seq rule.
func renumber(events []contract.Event) []contract.Event {
	for i, e := range events {
		m := e.Meta()
		m.Seq = int64(i + 1)
		e.SetMeta(m)
	}
	return events
}

func TestCheckEventOrderDetectsViolations(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		mutate  func([]contract.Event) []contract.Event
		want    string
	}{
		{"seq not increasing", "text_reply", func(es []contract.Event) []contract.Event {
			m := es[3].Meta()
			m.Seq = 1
			es[3].SetMeta(m)
			return es
		}, "not greater than previous"},
		{"missing agent_start", "text_reply", func(es []contract.Event) []contract.Event { return renumber(es[1:]) }, "outside any run"},
		{"missing agent_end", "text_reply", func(es []contract.Event) []contract.Event { return es[:len(es)-1] }, "no agent_end"},
		{"nested agent_start", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(slices.Insert(es, 2, contract.Event(&contract.AgentStart{EventMeta: contract.EventMeta{RunID: "run_text"}})))
		}, "still open"},
		{"run reused", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(append(es, &contract.AgentStart{EventMeta: contract.EventMeta{RunID: "run_text"}},
				&contract.AgentEnd{EventMeta: contract.EventMeta{RunID: "run_text"}}))
		}, "already ended"},
		{"interleaved run", "text_reply", func(es []contract.Event) []contract.Event {
			m := es[2].Meta()
			m.RunID = "other"
			es[2].SetMeta(m)
			return es
		}, "must not interleave"},
		{"agent_end inside turn", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventTurnEnd, 0)))
		}, "missing turn_end"},
		{"wrong turn count", "text_reply", func(es []contract.Event) []contract.Event {
			es[len(es)-1].(*contract.AgentEnd).Turns = 5
			return es
		}, "5, but 1 turns ran"},
		{"turn numbering gap", "bash_streaming", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventTurnStart, 1)].(*contract.TurnStart).Turn = 3
			return es
		}, "turn 3 follows turn 1"},
		{"turn_end mismatch", "text_reply", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventTurnEnd, 0)].(*contract.TurnEnd).Turn = 2
			return es
		}, "turn_end 2 closes turn 1"},
		{"turn_start inside turn", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(slices.Insert(es, 3, contract.Event(&contract.TurnStart{EventMeta: contract.EventMeta{RunID: "run_text"}, Turn: 2})))
		}, "inside turn 1"},
		{"turn_end without start", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventTurnStart, 0)))
		}, "outside a turn"},
		{"delta for other message", "text_reply", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventTextDelta, 0)].(*contract.TextDelta).MessageID = "msg_zzz"
			return es
		}, "while \"msg_a1\" is streaming"},
		{"delta after message_end", "text_reply", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventTextDelta, 0)
			d := es[i]
			es = remove(es, i)
			return renumber(slices.Insert(es, indexOf(es, contract.EventUsage, 0), d))
		}, "outside a streaming assistant message"},
		{"tool args not object", "bash_streaming", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventToolCallEnd, 0)].(*contract.ToolCallEnd).Args = json.RawMessage(`[1]`)
			return es
		}, "not a JSON object"},
		{"retry outside streaming", "provider_error", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventProviderRetry, 0)
			r := es[i]
			es = remove(es, i)
			return renumber(slices.Insert(es, indexOf(es, contract.EventTurnEnd, 0), r))
		}, "provider_retry outside"},
		{"usage before assistant end", "text_reply", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventUsage, 0)
			u := es[i]
			es = remove(es, i)
			return renumber(slices.Insert(es, indexOf(es, contract.EventTextDelta, 0), u))
		}, "usage for turn 1"},
		{"tool result out of call order", "parallel_tools", func(es []contract.Event) []contract.Event {
			first := indexOf(es, contract.EventMessageStart, 2) // tool result for call_a
			a := slices.Clone(es[first : first+2])
			es = slices.Delete(es, first, first+2)
			at := first + 2 // after call_b's pair
			return renumber(slices.Insert(es, at, a...))
		}, "call order expects call_a"},
		{"missing execution end", "bash_streaming", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventToolExecutionEnd, 0)))
		}, "before its tool_execution_end"},
		{"execution end twice", "bash_streaming", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventToolExecutionEnd, 0)
			return renumber(slices.Insert(es, i, es[i]))
		}, "tool_execution_end for call_1 twice"},
		{"execution start twice", "bash_streaming", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventToolExecutionStart, 0)
			return renumber(slices.Insert(es, i, es[i]))
		}, "tool_execution_start for call_1 twice"},
		{"update before start", "bash_streaming", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventToolExecutionStart, 0)
			u := indexOf(es, contract.EventToolExecutionUpdate, 0)
			es[s], es[u] = es[u], es[s]
			return renumber(es)
		}, "outside its start/end"},
		{"end before start", "bash_streaming", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventToolExecutionStart, 0)))
		}, "before its start"},
		{"execution for unknown call", "bash_streaming", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventToolExecutionUpdate, 0)].(*contract.ToolExecutionUpdate).ToolCallID = "ghost"
			return es
		}, "unknown call ghost"},
		{"execution before assistant end", "bash_streaming", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventToolExecutionStart, 0)
			x := es[i]
			es = remove(es, i)
			return renumber(slices.Insert(es, indexOf(es, contract.EventToolCallEnd, 0), x))
		}, "before the assistant message finished"},
		{"missing tool result", "bash_streaming", func(es []contract.Event) []contract.Event {
			i := indexOf(es, contract.EventMessageStart, 2)
			es = slices.Delete(es, i, i+2)
			return renumber(es)
		}, "1 tool calls but 0 tool results"},
		{"turn_end wrong results", "parallel_tools", func(es []contract.Event) []contract.Event {
			te := es[indexOf(es, contract.EventTurnEnd, 0)].(*contract.TurnEnd)
			te.ToolResults = te.ToolResults[:1]
			return es
		}, "turn_end tool results"},
		{"turn_end wrong message", "text_reply", func(es []contract.Event) []contract.Event {
			es[indexOf(es, contract.EventTurnEnd, 0)].(*contract.TurnEnd).Message = &contract.AssistantMessage{ID: "other"}
			return es
		}, "does not match"},
		{"turn_end message without assistant", "provider_error", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 1)
			e := indexOf(es, contract.EventMessageEnd, 1)
			es = slices.Delete(es, s, e+1) // drop the whole assistant message incl. retries
			return renumber(es)
		}, "none finished"},
		{"second assistant message", "text_reply", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 1)
			e := indexOf(es, contract.EventMessageEnd, 1)
			dup := slices.Clone(es[s : e+1])
			return renumber(slices.Insert(es, e+1, dup...))
		}, "second assistant message"},
		{"user message after assistant", "text_reply", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 0)
			pair := slices.Clone(es[s : s+2])
			at := indexOf(es, contract.EventTurnEnd, 0)
			return renumber(slices.Insert(es, at, pair...))
		}, "after the turn's assistant message"},
		{"overlapping messages", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventMessageEnd, 0)))
		}, "while another message is open"},
		{"message_end without start", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventMessageStart, 0)))
		}, "without its message_start"},
		{"tool result before assistant done", "bash_streaming", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 2)
			pair := slices.Clone(es[s : s+2])
			es = slices.Delete(es, s, s+2)
			return renumber(slices.Insert(es, indexOf(es, contract.EventMessageStart, 1), pair...))
		}, "before the assistant message finished"},
		{"message events outside turn", "text_reply", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 0)
			pair := slices.Clone(es[s : s+2])
			es = slices.Delete(es, s, s+2)
			return renumber(slices.Insert(es, 1, pair...))
		}, "message_start outside a turn"},
		{"assistant end while not streaming", "text_reply", func(es []contract.Event) []contract.Event {
			return renumber(remove(es, indexOf(es, contract.EventMessageStart, 1)))
		}, "that is not streaming"},
		{"extra tool result", "bash_streaming", func(es []contract.Event) []contract.Event {
			s := indexOf(es, contract.EventMessageStart, 2)
			pair := slices.Clone(es[s : s+2])
			return renumber(slices.Insert(es, s+2, pair...))
		}, "extra tool result"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := mutate(t, tt.fixture, tt.mutate)
			err := CheckEventOrder(events)
			if err == nil {
				t.Fatalf("no violation reported; want %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("violations:\n%v\nwant one containing %q", err, tt.want)
			}
		})
	}
}

func TestCheckEventOrderEmptyAndMultiRun(t *testing.T) {
	if err := CheckEventOrder(nil); err != nil {
		t.Errorf("empty stream: %v", err)
	}
	// Two runs back to back with continuing seq numbers are valid.
	first := FixtureStream("text_reply")
	second := FixtureStream("provider_error")
	for i, e := range second {
		m := e.Meta()
		m.Seq = int64(len(first) + i + 1)
		e.SetMeta(m)
	}
	if err := CheckEventOrder(append(first, second...)); err != nil {
		t.Errorf("two runs: %v", err)
	}
}

// approvalStream returns the parallel_tools fixture with approval events for its first call
// inserted by build, which gets the call ID.
func approvalStream(t *testing.T, build func(id string) []contract.Event) []contract.Event {
	t.Helper()
	events := FixtureStream("parallel_tools")
	var id string
	for _, e := range events {
		if s, ok := e.(*contract.ToolExecutionStart); ok {
			id = s.ToolCallID
			break
		}
	}
	return renumber(slices.Insert(events, indexOf(events, contract.EventToolExecutionStart, 0), build(id)...))
}

func TestCheckEventOrderApprovals(t *testing.T) {
	req := func(id string) contract.Event { return &contract.ApprovalRequested{ToolCallID: id, ToolName: "x"} }
	res := func(id string) contract.Event {
		return &contract.ApprovalResolved{ToolCallID: id, ToolName: "x", Choice: contract.AllowOnce, By: contract.ByUser}
	}

	good := approvalStream(t, func(id string) []contract.Event { return []contract.Event{req(id), res(id)} })
	runID := good[0].Meta().RunID
	fix := func(events []contract.Event) []contract.Event {
		for _, e := range events {
			m := e.Meta()
			m.RunID = runID
			e.SetMeta(m)
		}
		return renumber(events)
	}
	if err := CheckEventOrder(fix(good)); err != nil {
		t.Fatalf("a request answered before the call starts is valid: %v", err)
	}
	alone := approvalStream(t, func(id string) []contract.Event { return []contract.Event{res(id)} })
	if err := CheckEventOrder(fix(alone)); err != nil {
		t.Fatalf("a lone approval_resolved (no_ui) is valid: %v", err)
	}

	for name, c := range map[string]struct {
		build func(id string) []contract.Event
		want  string
	}{
		"unresolved":      {func(id string) []contract.Event { return []contract.Event{req(id)} }, "unresolved"},
		"twice":           {func(id string) []contract.Event { return []contract.Event{req(id), req(id), res(id)} }, "twice"},
		"unknown call":    {func(string) []contract.Event { return []contract.Event{req("nope"), res("nope")} }, "unknown call"},
		"resolved at end": {nil, "after its tool_execution_start"},
	} {
		t.Run(name, func(t *testing.T) {
			var events []contract.Event
			if c.build == nil {
				events = FixtureStream("parallel_tools")
				var id string
				for _, e := range events {
					if s, ok := e.(*contract.ToolExecutionStart); ok {
						id = s.ToolCallID
						break
					}
				}
				at := indexOf(events, contract.EventToolExecutionStart, 0) + 1
				events = slices.Insert(events, at, req(id), res(id))
			} else {
				events = approvalStream(t, c.build)
			}
			err := CheckEventOrder(fix(events))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
}
