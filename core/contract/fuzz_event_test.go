package contract

import (
	"bytes"
	"encoding/json"
	"testing"
)

// FuzzEventRoundTrip: decoding arbitrary bytes never panics, and anything that decodes
// re-encodes to JSON that decodes to the same event.
func FuzzEventRoundTrip(f *testing.F) {
	f.Add([]byte(`{"type":"text_delta","seq":1,"ts":2,"runId":"r","messageId":"m","index":0,"delta":"hi"}`))
	f.Add([]byte(`{"type":"agent_end","reason":"completed","turns":1,"usage":{}}`))
	f.Add([]byte(`{"type":"tool_execution_end","toolCallId":"c","toolName":"x","result":{"content":[{"type":"text","text":"ok"}]}}`))
	f.Add([]byte(`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"x"}]}}`))
	f.Add([]byte(`{"type":"nope"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := UnmarshalEvent(data)
		if err != nil {
			return
		}
		out, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("decoded event does not encode: %v", err)
		}
		e2, err := UnmarshalEvent(out)
		if err != nil {
			t.Fatalf("re-encoded event does not decode: %v\n%s", err, out)
		}
		out2, _ := json.Marshal(e2)
		if !bytes.Equal(out, out2) {
			t.Fatalf("round trip changed the event:\n%s\n%s", out, out2)
		}
	})
}

// FuzzRPCOutLine: clients decode server lines with UnmarshalRPCOutLine; it must never
// panic and must yield exactly one kind of line when it succeeds.
func FuzzRPCOutLine(f *testing.F) {
	f.Add([]byte(`{"type":"ready","contractVersion":"2.0.0","capabilities":["prompt"]}`))
	f.Add([]byte(`{"type":"response","id":"1","command":"prompt","success":true,"data":{"disposition":"started","runId":"r"}}`))
	f.Add([]byte(`{"type":"turn_start","seq":1,"ts":1,"runId":"r","turn":1}`))
	f.Add([]byte(`{"type":"response","id":"9","success":false,"error":"x","code":"busy"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		line, err := UnmarshalRPCOutLine(data)
		if err != nil {
			return
		}
		n := 0
		if line.Ready != nil {
			n++
		}
		if line.Response != nil {
			n++
		}
		if line.Event != nil {
			n++
		}
		if n != 1 {
			t.Fatalf("decoded into %d kinds of line: %s", n, data)
		}
	})
}
