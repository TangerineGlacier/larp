package contract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// sameJSON fails unless a and b are the same JSON value. Key order is ignored: pi writes
// its keys in its own order.
func sameJSON(t testing.TB, a, b []byte) {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, a)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	if diff := cmp.Diff(y, x); diff != "" {
		t.Errorf("JSON differs (-want +got):\n%s\n got: %s\nwant: %s", diff, a, b)
	}
}

func compactJSON(t testing.TB, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		t.Fatalf("compact: %v", err)
	}
	return buf.Bytes()
}

func TestMessageGoldenFixturesRoundTrip(t *testing.T) {
	files, err := filepath.Glob("testdata/messages/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			m, err := UnmarshalMessage(data)
			if err != nil {
				t.Fatalf("UnmarshalMessage: %v", err)
			}
			got, err := json.Marshal(m)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			sameJSON(t, got, data)
		})
	}
}

func TestMessagesSliceRoundTrip(t *testing.T) {
	var all []json.RawMessage
	files, _ := filepath.Glob("testdata/messages/*.json")
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, compactJSON(t, data))
	}
	arr, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	var ms Messages
	if err := json.Unmarshal(arr, &ms); err != nil {
		t.Fatalf("Unmarshal Messages: %v", err)
	}
	if len(ms) != len(files) {
		t.Fatalf("decoded %d messages, want %d", len(ms), len(files))
	}
	got, err := json.Marshal(ms)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, arr)
}

func TestDecodedTypesAndFields(t *testing.T) {
	data, err := os.ReadFile("testdata/messages/assistant_full.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := UnmarshalMessage(data)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := m.(*AssistantMessage)
	if !ok {
		t.Fatalf("got %T, want *AssistantMessage", m)
	}
	if am.Role() != RoleAssistant || am.MessageID() != "m_03" || am.StopReason != StopToolUse {
		t.Errorf("unexpected header: %+v", am)
	}
	wantKinds := []BlockType{BlockThinking, BlockThinking, BlockText, BlockToolCall, BlockToolCall}
	for i, b := range am.Content {
		if b.BlockType() != wantKinds[i] {
			t.Errorf("content[%d] = %s, want %s", i, b.BlockType(), wantKinds[i])
		}
	}
	calls := am.ToolCalls()
	if len(calls) != 2 || calls[0].Name != "read" || calls[1].ArgsError == "" {
		t.Fatalf("ToolCalls = %+v", calls)
	}
	if string(calls[1].Args) != "{}" {
		t.Errorf("args with error = %s, want {}", calls[1].Args)
	}
	if am.Usage == nil || am.Usage.ReasoningTokens == nil || *am.Usage.ReasoningTokens != 20 || am.Usage.Cost.Total != 0.0023 || !am.Usage.Cost.TotalFromProvider {
		t.Errorf("usage = %+v", am.Usage)
	}
	if am.Content.Text() != "Let me look." {
		t.Errorf("Text() = %q", am.Content.Text())
	}
	if th := am.Content[1].(*ThinkingBlock); !th.Redacted || th.Signature != "enc-xyz" {
		t.Errorf("redacted thinking = %+v", th)
	}
	if tb := am.Content[2].(*TextBlock); tb.TextSignature == "" {
		t.Errorf("text signature lost: %+v", tb)
	}
	if calls[0].ThoughtSignature != "gsig" || calls[0].Namespace != "files" {
		t.Errorf("tool call extras lost: %+v", calls[0])
	}
	if am.API != "anthropic-messages" || am.ResponseModel == "" || am.ResponseID != "msg_01abc" ||
		am.ThinkingLevel != ThinkingMedium || am.ProviderThinkingLevel != "budget_8000" || am.DurationMs != 1840 {
		t.Errorf("assistant extras lost: %+v", am)
	}
	if u := am.Usage; u.CacheWrite1hTokens != 100 || u.TotalTokens != 2580 {
		t.Errorf("usage extras lost: %+v", u)
	}
}

func TestRolesAndIDs(t *testing.T) {
	msgs := []Message{
		&UserMessage{ID: "u"}, &AssistantMessage{ID: "a"}, &ToolResultMessage{ID: "t"},
	}
	want := []Role{RoleUser, RoleAssistant, RoleToolResult}
	for i, m := range msgs {
		if m.Role() != want[i] || m.MessageID() != []string{"u", "a", "t"}[i] {
			t.Errorf("%T: role %s id %s", m, m.Role(), m.MessageID())
		}
	}
}

func TestNilSlicesEncodeAsEmptyArrays(t *testing.T) {
	got, err := json.Marshal(&UserMessage{ID: "u", Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"role":"user","id":"u","timestamp":1,"content":[]}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
	gotMs, err := json.Marshal(Messages(nil))
	if err != nil || string(gotMs) != "[]" {
		t.Errorf("Messages(nil) = %s, %v", gotMs, err)
	}
}

func TestToolCallEmptyArgsEncodeAsObject(t *testing.T) {
	got, err := json.Marshal(&ToolCallBlock{ID: "c", Name: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"type":"toolCall","id":"c","name":"ls","arguments":{}}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
	var b ToolCallBlock
	if err := json.Unmarshal([]byte(`{"type":"toolCall","id":"c","name":"ls","arguments":null}`), &b); err != nil {
		t.Fatal(err)
	}
	if string(b.Args) != "{}" {
		t.Errorf("null args decoded as %s, want {}", b.Args)
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name, input, wantErr string
	}{
		{"not an object", `[1,2]`, "message:"},
		{"null", `null`, "not a JSON object"},
		{"missing role", `{"id":"x"}`, `missing "role"`},
		{"role not string", `{"role":5}`, `"role" field must be a string`},
		{"unknown role", `{"role":"developer","id":"x"}`, `unknown role "developer"`},
		{"unknown block type", `{"role":"user","id":"x","timestamp":1,"content":[{"type":"video"}]}`, `unknown type "video"`},
		{"block missing type", `{"role":"user","id":"x","timestamp":1,"content":[{"text":"hi"}]}`, `missing "type"`},
		{"null block", `{"role":"user","id":"x","timestamp":1,"content":[null]}`, "content block"},
		{"tool call in user msg", `{"role":"user","id":"x","timestamp":1,"content":[{"type":"toolCall","id":"c","name":"n","arguments":{}}]}`, `"toolCall" blocks are not allowed`},
		{"thinking in tool result", `{"role":"toolResult","id":"x","timestamp":1,"toolCallId":"c","toolName":"n","content":[{"type":"thinking","thinking":"t"}],"isError":false}`, `"thinking" blocks are not allowed`},
		{"image in assistant", `{"role":"assistant","id":"x","timestamp":1,"content":[{"type":"image","mimeType":"image/png","data":""}],"provider":"p","model":"m","stopReason":"stop"}`, `"image" blocks are not allowed`},
		{"args not object", `{"role":"assistant","id":"x","timestamp":1,"content":[{"type":"toolCall","id":"c","name":"n","arguments":[1]}],"provider":"p","model":"m","stopReason":"toolUse"}`, "arguments must be a JSON object"},
		{"wrong field type", `{"role":"user","id":7,"timestamp":1,"content":[]}`, "user message"},
		{"content not array", `{"role":"assistant","id":"x","timestamp":1,"content":{},"provider":"p","model":"m","stopReason":"stop"}`, "assistant message"},
		{"bad block field", `{"role":"user","id":"x","timestamp":1,"content":[{"type":"text","text":5}]}`, "cannot unmarshal number into Go struct field"},
		{"tool result bad field", `{"role":"toolResult","id":"x","timestamp":1,"toolCallId":3}`, "toolResult message"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := UnmarshalMessage([]byte(tt.input))
			if err == nil {
				t.Fatalf("decoded %s without error", tt.input)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestMessagesSliceErrors(t *testing.T) {
	var ms Messages
	if err := json.Unmarshal([]byte(`{}`), &ms); err == nil {
		t.Error("decoded an object as Messages")
	}
	err := json.Unmarshal([]byte(`[{"role":"user","id":"a","timestamp":1,"content":[]},{"role":"bogus"}]`), &ms)
	if err == nil || !strings.Contains(err.Error(), "[1]:") {
		t.Errorf("error = %v, want index [1]", err)
	}
	var bs Blocks
	if err := json.Unmarshal([]byte(`7`), &bs); err == nil {
		t.Error("decoded a number as Blocks")
	}
}

func TestUnmarshalBlockAllKinds(t *testing.T) {
	for _, b := range []Block{
		&TextBlock{Text: "t", Cache: &CacheHint{Breakpoint: true}},
		&ImageBlock{MimeType: "image/gif", Data: "R0lG"},
		&ThinkingBlock{Thinking: "hmm", Signature: "s"},
		&ToolCallBlock{ID: "1", Name: "find", Args: json.RawMessage(`{"pattern":"*.go"}`)},
	} {
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		got, err := UnmarshalBlock(data)
		if err != nil {
			t.Fatalf("UnmarshalBlock(%s): %v", data, err)
		}
		if diff := cmp.Diff(b, got); diff != "" {
			t.Errorf("%s round trip (-want +got):\n%s", b.BlockType(), diff)
		}
	}
}

func TestUsageAdd(t *testing.T) {
	r := int64(5)
	a := Usage{
		InputTokens: 10, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 1, ReasoningTokens: &r,
		Cost: &Cost{Input: 1, Output: 2, CacheRead: 0.5, CacheWrite: 0.25, Total: 3.75},
	}
	b := Usage{InputTokens: 1, OutputTokens: 1}
	sum := a.Add(b)
	if sum.InputTokens != 11 || sum.OutputTokens != 3 || sum.CacheReadTokens != 3 || sum.CacheWriteTokens != 1 {
		t.Errorf("token sums wrong: %+v", sum)
	}
	if sum.ReasoningTokens == nil || *sum.ReasoningTokens != 5 {
		t.Errorf("reasoning = %v", sum.ReasoningTokens)
	}
	if sum.Cost == nil || sum.Cost.Total != 3.75 || sum.Cost.CacheWrite != 0.25 {
		t.Errorf("cost = %+v", sum.Cost)
	}
	if sum.ReasoningTokens == a.ReasoningTokens || sum.Cost == a.Cost {
		t.Error("Add must not alias its operands' pointers")
	}
	both := b.Add(a)
	if both.ReasoningTokens == nil || *both.ReasoningTokens != 5 || both.Cost.Total != 3.75 {
		t.Errorf("reverse add = %+v", both)
	}
	none := b.Add(b)
	if none.ReasoningTokens != nil || none.Cost != nil {
		t.Errorf("zero add invented fields: %+v", none)
	}
	if a.SumTokens() != 16 {
		t.Errorf("SumTokens = %d", a.SumTokens())
	}
	withTotals := Usage{TotalTokens: 7, CacheWrite1hTokens: 2}.Add(Usage{TotalTokens: 5, CacheWrite1hTokens: 1})
	if withTotals.TotalTokens != 12 || withTotals.CacheWrite1hTokens != 3 {
		t.Errorf("Add dropped TotalTokens or CacheWrite1hTokens: %+v", withTotals)
	}
}

func FuzzMessageRoundTrip(f *testing.F) {
	files, _ := filepath.Glob("testdata/messages/*.json")
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"role":"user","content":[{"type":"text","text":"\u0000"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := UnmarshalMessage(data)
		if err != nil {
			return
		}
		first, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal decoded message: %v", err)
		}
		again, err := UnmarshalMessage(first)
		if err != nil {
			t.Fatalf("re-decode of own output failed: %v\n%s", err, first)
		}
		second, err := json.Marshal(again)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, second) {
			t.Fatalf("encoding not stable\n1: %s\n2: %s", first, second)
		}
	})
}

// FuzzFastAndSlowDecodersAgree: the single-pass decoder must accept exactly what the typed
// decoder accepts and produce the same message.
func FuzzFastAndSlowDecodersAgree(f *testing.F) {
	files, _ := filepath.Glob("testdata/messages/*.json")
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"role":"user","content":[{"type":"toolCall","id":"x"}]}`))
	f.Add([]byte(`{"role":"assistant","content":[{"type":"toolCall","arguments":[1]}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		fast, fastErr := UnmarshalMessage(data)
		slow, slowErr := unmarshalMessageSlow(data)
		if (fastErr == nil) != (slowErr == nil) {
			t.Fatalf("decoders disagree on %q: fast err %v, slow err %v", data, fastErr, slowErr)
		}
		if fastErr != nil {
			return
		}
		a, _ := json.Marshal(fast)
		b, _ := json.Marshal(slow)
		if !bytes.Equal(a, b) {
			t.Fatalf("decoders produced different messages for %q:\n%s\n%s", data, a, b)
		}
	})
}

// TestPiShapes pins the parts of pi's JSON that are easy to get wrong.
func TestPiShapes(t *testing.T) {
	t.Run("user content as a string", func(t *testing.T) {
		m, err := UnmarshalMessage([]byte(`{"role":"user","content":"hello","timestamp":5}`))
		if err != nil {
			t.Fatal(err)
		}
		um := m.(*UserMessage)
		if len(um.Content) != 1 || um.Content.Text() != "hello" || um.Timestamp != 5 || um.ID != "" {
			t.Errorf("decoded %+v", um)
		}
		got, _ := json.Marshal(um)
		if want := `{"role":"user","timestamp":5,"content":[{"type":"text","text":"hello"}]}`; string(got) != want {
			t.Errorf("encoded %s, want %s", got, want)
		}
	})
	t.Run("assistant always writes api and usage with cost", func(t *testing.T) {
		got, _ := json.Marshal(&AssistantMessage{Timestamp: 1, StopReason: StopEndTurn})
		want := `{"role":"assistant","timestamp":1,"content":[],"api":"","provider":"","model":"",` +
			`"usage":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"totalTokens":0,` +
			`"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"stop"}`
		if string(got) != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("stop reasons are pi's", func(t *testing.T) {
		for r, want := range map[StopReason]string{
			StopEndTurn: "stop", StopToolUse: "toolUse", StopMaxTokens: "length", StopAborted: "aborted",
			StopError: "error", StopPending: "pending", StopDeferred: "deferred",
		} {
			if string(r) != want {
				t.Errorf("%q, want %q", r, want)
			}
		}
	})
	t.Run("discriminators", func(t *testing.T) {
		if RoleToolResult != "toolResult" || BlockToolCall != "toolCall" {
			t.Errorf("%q %q", RoleToolResult, BlockToolCall)
		}
	})
	t.Run("messages from pi carry no id", func(t *testing.T) {
		data, err := os.ReadFile("testdata/messages/pi_assistant_tool_calls.json")
		if err != nil {
			t.Fatal(err)
		}
		m, err := UnmarshalMessage(data)
		if err != nil {
			t.Fatal(err)
		}
		am := m.(*AssistantMessage)
		if am.MessageID() != "" || am.StopReason != StopToolUse || len(am.ToolCalls()) != 2 || am.Usage.TotalTokens != 2916 {
			t.Errorf("decoded %+v", am)
		}
	})
}
