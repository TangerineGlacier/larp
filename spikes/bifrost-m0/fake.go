package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// fakeServer imitates Anthropic's streaming Messages API closely enough for the spike: a reply with
// a signed thinking block and a tool call, a final answer once a tool result arrives, and a slow
// stream that notices when the client goes away.
type fakeServer struct {
	*httptest.Server
	mu           sync.Mutex
	lastThinking replayedThinking
	disconnected chan struct{}
	once         sync.Once
}

type replayedThinking struct{ thinking, signature string }

const (
	fakeThinking  = "The user wants the weather in Singapore; I should call get_weather."
	fakeSignature = "EqQBCkYIBxgCKkBzaWduYXR1cmUtZm9yLXRoZS1zcGlrZQ=="
)

func newFake() *fakeServer {
	f := &fakeServer{disconnected: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	return f
}

func (f *fakeServer) replayed() replayedThinking {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastThinking
}

type anthropicRequest struct {
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
}

func (f *fakeServer) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req anthropicRequest
	if err := json.Unmarshal(body, &req); err != nil || !strings.HasSuffix(r.URL.Path, "/messages") {
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"bad request"}}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	send := func(typ, data string) bool {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, data); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	start := `{"type":"message_start","message":{"id":"msg_fake","type":"message","role":"assistant","content":[],"model":"claude-fake","usage":{"input_tokens":120,"output_tokens":1}}}`

	// A tool result in the request: record the replayed thinking and answer.
	for _, m := range req.Messages {
		if m.Role != "assistant" {
			continue
		}
		var blocks []map[string]any
		_ = json.Unmarshal(m.Content, &blocks)
		for _, b := range blocks {
			if b["type"] == "thinking" {
				f.mu.Lock()
				f.lastThinking = replayedThinking{fmt.Sprint(b["thinking"]), fmt.Sprint(b["signature"])}
				f.mu.Unlock()
			}
		}
	}
	last := req.Messages[len(req.Messages)-1]
	if strings.Contains(string(last.Content), "tool_result") {
		send("message_start", start)
		send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"It is 31°C and humid in Singapore, "}}`)
		send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"with thunderstorms after 3pm."}}`)
		send("content_block_stop", `{"type":"content_block_stop","index":0}`)
		send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":18}}`)
		send("message_stop", `{"type":"message_stop"}`)
		return
	}

	// The counting prompt: a slow stream until the client disconnects.
	if strings.Contains(string(last.Content), "Count from 1") {
		send("message_start", start)
		send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		for i := 1; i <= 400; i++ {
			if !send("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"%d\n"}}`, i)) {
				break
			}
			select {
			case <-r.Context().Done():
				f.once.Do(func() { close(f.disconnected) })
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		send("content_block_stop", `{"type":"content_block_stop","index":0}`)
		send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":800}}`)
		send("message_stop", `{"type":"message_stop"}`)
		return
	}

	// First turn: signed thinking, then a tool call with streamed arguments.
	send("message_start", start)
	send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`)
	half := len(fakeThinking) / 2
	send("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":%q}}`, fakeThinking[:half]))
	send("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":%q}}`, fakeThinking[half:]))
	send("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":%q}}`, fakeSignature))
	send("content_block_stop", `{"type":"content_block_stop","index":0}`)
	send("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_fake1","name":"get_weather","input":{}}}`)
	send("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\": "}}`)
	send("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Singapore\"}"}}`)
	send("content_block_stop", `{"type":"content_block_stop","index":1}`)
	send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":64}}`)
	send("message_stop", `{"type":"message_stop"}`)
}
