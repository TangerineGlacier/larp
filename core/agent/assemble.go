package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
)

// closeGrace is how long the assembler waits for a provider to close its channel after
// the terminal event. Events arriving in that window are protocol violations.
const closeGrace = 2 * time.Second

// assembled is the outcome of reading one provider stream.
type assembled struct {
	msg *contract.AssistantMessage
	// err is set when msg.StopReason is StopError: the provider's error, or a protocol
	// violation (Code ErrUnknown, Message prefixed "provider protocol violation").
	err *contract.ProviderError
	// lateNotice is set when the provider did not close its channel after the terminal
	// event; the result is still valid.
	lateNotice string
}

type blockState struct {
	kind      contract.BlockType
	text      []byte
	signature string
	redacted  bool
	id, name  string
	ended     bool
	call      *contract.ToolCallBlock // set at BlockEnd for tool calls
}

// assembler builds an AssistantMessage from provider events and emits delta events.
type assembler struct {
	msgID string
	info  contract.ModelInfo
	emit  func(contract.Event)

	blocks   map[int]*blockState
	model    string
	usage    contract.Usage
	hasUsage bool
	stop     contract.StopReason
	provErr  *contract.ProviderError
	protoErr string
}

// assemble reads ch until the provider finishes, ctx ends, or the provider breaks the
// protocol. It never panics on bad input. When it stops reading early it drains ch in the
// background so the provider goroutine can exit.
func assemble(ctx context.Context, ch <-chan contract.ProviderEvent, msgID string, info contract.ModelInfo,
	timestamp int64, emit func(contract.Event),
) assembled {
	a := &assembler{msgID: msgID, info: info, emit: emit, blocks: map[int]*blockState{}, model: info.ID}
	res := assembled{}
	aborted := false
	if ch == nil {
		a.protoErr = "provider returned a nil channel"
	} else {
		aborted, res.lateNotice = a.read(ctx, ch)
	}
	res.msg = a.finish(timestamp, aborted)
	if res.msg.StopReason == contract.StopError {
		if a.protoErr != "" {
			res.err = &contract.ProviderError{Message: "provider protocol violation: " + a.protoErr, Code: contract.ErrUnknown}
		} else {
			res.err = a.provErr
		}
		res.msg.ErrorMessage = res.err.Error()
	}
	return res
}

// read consumes events. It returns aborted=true if ctx ended first.
func (a *assembler) read(ctx context.Context, ch <-chan contract.ProviderEvent) (aborted bool, lateNotice string) {
	drain := func() {
		go func() {
			for range ch { // discard the rest so the producer can exit
			}
		}()
	}
	terminal := false
	var grace <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			drain()
			if terminal {
				return false, "" // the response was already complete
			}
			return true, ""
		case <-grace:
			drain()
			return false, fmt.Sprintf("provider did not close its stream within %s of the terminal event", closeGrace)
		case e, ok := <-ch:
			if !ok {
				// A provider closes its channel when ctx ends. select picks randomly among
				// ready cases, so a close can win the race against ctx.Done: classify it
				// as the abort it is, not as a protocol violation.
				if !terminal && ctx.Err() != nil {
					return true, ""
				}
				if !terminal && a.protoErr == "" {
					a.protoErr = "stream closed without a done or error event"
				}
				return false, ""
			}
			if terminal {
				a.protoErr = fmt.Sprintf("%s event after the terminal event", e.StreamEventType())
				drain()
				return false, ""
			}
			if a.handle(e) {
				terminal = true
				t := time.NewTimer(closeGrace)
				defer t.Stop()
				grace = t.C
			}
			if a.protoErr != "" {
				drain()
				return false, ""
			}
		}
	}
}

// handle applies one event and reports whether it was terminal.
func (a *assembler) handle(e contract.ProviderEvent) (terminal bool) {
	switch e := e.(type) {
	case *contract.StreamStart:
		if e.Model != "" {
			a.model = e.Model
		}
	case *contract.StreamTextDelta:
		if b := a.openBlock(e.Index, contract.BlockText); b != nil {
			b.text = append(b.text, e.Delta...)
			a.emit(&contract.TextDelta{MessageID: a.msgID, Index: e.Index, Delta: e.Delta})
		}
	case *contract.StreamThinkingDelta:
		if b := a.openBlock(e.Index, contract.BlockThinking); b != nil {
			b.text = append(b.text, e.Delta...)
			a.emit(&contract.ThinkingDelta{MessageID: a.msgID, Index: e.Index, Delta: e.Delta})
		}
	case *contract.StreamToolCallStart:
		if _, exists := a.blocks[e.Index]; exists {
			a.protoErr = fmt.Sprintf("tool_call_start for index %d, which is already open", e.Index)
			return false
		}
		if e.ID == "" || e.Name == "" {
			a.protoErr = fmt.Sprintf("tool_call_start at index %d without an id or name", e.Index)
			return false
		}
		if e.Index < 0 {
			a.protoErr = fmt.Sprintf("negative block index %d", e.Index)
			return false
		}
		a.blocks[e.Index] = &blockState{kind: contract.BlockToolCall, id: e.ID, name: e.Name}
		a.emit(&contract.ToolCallStart{MessageID: a.msgID, Index: e.Index, ToolCallID: e.ID, ToolName: e.Name})
	case *contract.StreamToolCallArgsDelta:
		b, ok := a.blocks[e.Index]
		if !ok || b.kind != contract.BlockToolCall || b.ended {
			a.protoErr = fmt.Sprintf("tool_call_args_delta for index %d, which is not an open tool call", e.Index)
			return false
		}
		b.text = append(b.text, e.Delta...)
		a.emit(&contract.ToolCallArgsDelta{MessageID: a.msgID, ToolCallID: b.id, Delta: e.Delta})
	case *contract.StreamBlockEnd:
		b, ok := a.blocks[e.Index]
		if !ok || b.ended {
			a.protoErr = fmt.Sprintf("block_end for index %d, which is not open", e.Index)
			return false
		}
		b.ended = true
		switch b.kind {
		case contract.BlockThinking:
			b.signature, b.redacted = e.Signature, e.Redacted
		case contract.BlockToolCall:
			b.call = a.finishToolCall(b, "")
			a.emit(&contract.ToolCallEnd{MessageID: a.msgID, ToolCallID: b.id, Args: b.call.Args, ArgsError: b.call.ArgsError})
		}
	case *contract.StreamUsage:
		a.usage = e.Usage.Apply(a.usage)
		a.hasUsage = true
	case *contract.StreamRetry:
		a.emit(&contract.ProviderRetry{Attempt: e.Attempt, DelayMs: e.DelayMs, Error: e.Error})
	case *contract.StreamDone:
		switch e.StopReason {
		case contract.StopEndTurn, contract.StopToolUse:
			a.stop = e.StopReason
			if i, open := a.firstOpenBlock(); open {
				a.protoErr = fmt.Sprintf("done while block %d was never closed with block_end", i)
			}
		case contract.StopMaxTokens:
			a.stop = e.StopReason // truncated output may leave blocks open
		default:
			a.protoErr = fmt.Sprintf("done with invalid stop reason %q", e.StopReason)
		}
		return true
	case *contract.StreamError:
		pe := e.Error
		if pe.Code == "" {
			pe.Code = contract.ErrUnknown
		}
		a.provErr, a.stop = &pe, contract.StopError
		return true
	default:
		a.protoErr = fmt.Sprintf("unknown event %T", e)
	}
	return false
}

// firstOpenBlock returns the lowest index of a block that has not ended.
func (a *assembler) firstOpenBlock() (int, bool) {
	first, found := 0, false
	for i, b := range a.blocks {
		if !b.ended && (!found || i < first) {
			first, found = i, true
		}
	}
	return first, found
}

// openBlock returns the block at index, creating it with kind if needed. It records a
// protocol error and returns nil if the index is misused.
func (a *assembler) openBlock(index int, kind contract.BlockType) *blockState {
	if index < 0 {
		a.protoErr = fmt.Sprintf("negative block index %d", index)
		return nil
	}
	b, ok := a.blocks[index]
	if !ok {
		b = &blockState{kind: kind}
		a.blocks[index] = b
		return b
	}
	if b.kind != kind || b.ended {
		a.protoErr = fmt.Sprintf("%s delta for index %d, which is a %s block (ended=%v)", kind, index, b.kind, b.ended)
		return nil
	}
	return b
}

// finishToolCall parses a tool call's accumulated argument text. forcedErr, when set,
// marks the call invalid regardless of its arguments (e.g. truncated output).
func (a *assembler) finishToolCall(b *blockState, forcedErr string) *contract.ToolCallBlock {
	call := &contract.ToolCallBlock{ID: b.id, Name: b.name, Args: json.RawMessage("{}")}
	if forcedErr != "" {
		call.ArgsError = forcedErr
		return call
	}
	raw := bytes.TrimSpace(b.text)
	if len(raw) == 0 {
		return call
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		reason := "not a JSON object"
		if err != nil {
			reason = err.Error()
		}
		call.ArgsError = fmt.Sprintf("invalid JSON in tool arguments (%s); received: %s", reason, preview(string(raw), 200))
		return call
	}
	var compact bytes.Buffer
	_ = json.Compact(&compact, raw) // valid JSON: cannot fail
	call.Args = compact.Bytes()
	return call
}

func (a *assembler) finish(timestamp int64, aborted bool) *contract.AssistantMessage {
	msg := &contract.AssistantMessage{
		ID: a.msgID, Timestamp: timestamp, API: a.info.API, Provider: a.info.Provider, Model: a.model, Content: contract.Blocks{},
	}
	switch {
	case aborted:
		msg.StopReason = contract.StopAborted
	case a.protoErr != "" || a.stop == "":
		msg.StopReason = contract.StopError
		if a.protoErr == "" && a.provErr == nil {
			a.protoErr = "stream ended without a stop reason"
		}
	default:
		msg.StopReason = a.stop
	}

	indices := make([]int, 0, len(a.blocks))
	for i := range a.blocks {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	for _, i := range indices {
		b := a.blocks[i]
		switch b.kind {
		case contract.BlockText:
			if len(b.text) > 0 || b.ended {
				msg.Content = append(msg.Content, &contract.TextBlock{Text: string(b.text)})
			}
		case contract.BlockThinking:
			if b.ended { // unfinished thinking has no signature and cannot be replayed
				msg.Content = append(msg.Content, &contract.ThinkingBlock{Thinking: string(b.text), Signature: b.signature, Redacted: b.redacted})
			}
		case contract.BlockToolCall:
			switch {
			case msg.StopReason == contract.StopError:
				// Failed responses carry no tool calls, so nothing needs a result.
			case b.ended:
				msg.Content = append(msg.Content, b.call)
			case msg.StopReason == contract.StopMaxTokens:
				call := a.finishToolCall(b, "the response hit the output token limit before this tool call's arguments were complete; call the tool again with complete arguments")
				a.emit(&contract.ToolCallEnd{MessageID: a.msgID, ToolCallID: call.ID, Args: call.Args, ArgsError: call.ArgsError})
				msg.Content = append(msg.Content, call)
			}
		}
	}
	if a.hasUsage {
		u := a.usage
		if u.Cost == nil && a.info.Pricing != nil {
			c := a.info.Pricing.Cost(u)
			u.Cost = &c
		}
		msg.Usage = &u
	}
	return msg
}

// preview shortens s to at most n runes, marking the cut.
func preview(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
