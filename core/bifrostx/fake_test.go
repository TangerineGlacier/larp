package bifrostx_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// sse is one server-sent event of Anthropic's Messages API.
type sse struct{ event, data string }

// fakeAnthropic imitates Anthropic's streaming Messages API: each request is answered by the
// script function, and every request body is recorded.
type fakeAnthropic struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []map[string]any
	script func(n int, body map[string]any) (status int, events []sse)
	// gone is closed when a client drops a slow stream.
	gone chan struct{}
	once sync.Once
}

func newFakeAnthropic(t *testing.T, script func(n int, body map[string]any) (int, []sse)) *fakeAnthropic {
	t.Helper()
	f := &fakeAnthropic{script: script, gone: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeAnthropic) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.bodies...)
}

func (f *fakeAnthropic) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	n := len(f.bodies)
	f.mu.Unlock()

	status, events := f.script(n, body)
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, events[0].data)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	for _, e := range events {
		if e.event == "slow" { // a long stream that stops when the client goes away
			for i := 0; ; i++ {
				if _, err := fmt.Fprintf(w, "event: content_block_delta\ndata: %s\n\n", textDelta(0, fmt.Sprintf("%d\n", i))); err != nil {
					break
				}
				fl.Flush()
				select {
				case <-r.Context().Done():
					f.once.Do(func() { close(f.gone) })
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
			return
		}
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.event, e.data)
		fl.Flush()
	}
}

// Event builders.

func messageStart(input int) sse {
	return sse{"message_start", fmt.Sprintf(`{"type":"message_start","message":{"id":"msg_fake","type":"message","role":"assistant","content":[],"model":"claude-fake","usage":{"input_tokens":%d,"output_tokens":1}}}`, input)}
}

func blockStart(i int, block string) sse {
	return sse{"content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, i, block)}
}

func delta(i int, d string) sse {
	return sse{"content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":%s}`, i, d)}
}

func textDelta(i int, text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, i, b)
}

func blockStop(i int) sse {
	return sse{"content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i)}
}

func messageEnd(stop string, output int, usageExtra string) []sse {
	return []sse{
		{"message_delta", fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":%d%s}}`, stop, output, usageExtra)},
		{"message_stop", `{"type":"message_stop"}`},
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// textReply is a whole reply of one text block.
func textReply(text string) []sse {
	ev := []sse{messageStart(100), blockStart(0, `{"type":"text","text":""}`), {"content_block_delta", textDelta(0, text)}, blockStop(0)}
	return append(ev, messageEnd("end_turn", 10, "")...)
}

// thinkingToolReply is signed thinking followed by a tool call.
func thinkingToolReply(thinking, signature, toolID, tool, args string) []sse {
	half := len(args) / 2
	ev := []sse{
		messageStart(120),
		blockStart(0, `{"type":"thinking","thinking":""}`),
		delta(0, `{"type":"thinking_delta","thinking":`+jsonString(thinking)+`}`),
		delta(0, `{"type":"signature_delta","signature":`+jsonString(signature)+`}`),
		blockStop(0),
		blockStart(1, fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":{}}`, toolID, tool)),
		delta(1, `{"type":"input_json_delta","partial_json":`+jsonString(args[:half])+`}`),
		delta(1, `{"type":"input_json_delta","partial_json":`+jsonString(args[half:])+`}`),
		blockStop(1),
	}
	return append(ev, messageEnd("tool_use", 64, "")...)
}

// messagesOf returns the request's messages.
func messagesOf(body map[string]any) []map[string]any {
	var out []map[string]any
	if ms, ok := body["messages"].([]any); ok {
		for _, m := range ms {
			if mm, ok := m.(map[string]any); ok {
				out = append(out, mm)
			}
		}
	}
	return out
}

// blocksOf returns a message's content blocks (a string content becomes one text block).
func blocksOf(m map[string]any) []map[string]any {
	switch c := m["content"].(type) {
	case string:
		return []map[string]any{{"type": "text", "text": c}}
	case []any:
		var out []map[string]any
		for _, b := range c {
			if bm, ok := b.(map[string]any); ok {
				out = append(out, bm)
			}
		}
		return out
	}
	return nil
}

func systemText(body map[string]any) string {
	switch s := body["system"].(type) {
	case string:
		return s
	case []any:
		var parts []string
		for _, b := range s {
			if bm, ok := b.(map[string]any); ok {
				parts = append(parts, fmt.Sprint(bm["text"]))
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
