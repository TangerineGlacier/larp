package contract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func strp(s string) *string { return &s }

func TestSessionEntriesRoundTrip(t *testing.T) {
	base := EntryBase{ID: "e2", ParentID: strp("e1"), Timestamp: 1792000000000}
	entries := []SessionEntry{
		&MessageEntry{EntryBase: EntryBase{ID: "e1", Timestamp: 1}, Message: &UserMessage{ID: "u", Timestamp: 1, Content: Blocks{&TextBlock{Text: "hi"}}}},
		&ModelChangeEntry{EntryBase: base, Provider: "anthropic", Model: "claude-x"},
		&CompactionEntry{
			EntryBase: base, Summary: &UserMessage{ID: "s", Timestamp: 2, Content: Blocks{&TextBlock{Text: "sum"}}, Origin: OriginCompactionSummary},
			FirstKeptEntryID: "e9", TokensBefore: 1000, TokensAfter: 200, Compactor: "digest", Details: json.RawMessage(`{"files":["a.go"]}`),
		},
		&BranchEntry{EntryBase: base, FromEntryID: "e7"},
		&MetadataEntry{EntryBase: base, Key: "name", Value: json.RawMessage(`"fix tests"`)},
		&CustomEntry{EntryBase: base, Namespace: "ext:guard", Data: json.RawMessage(`{"blocked":1}`)},
	}
	for _, e := range entries {
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("%T: %v", e, err)
		}
		if !strings.HasPrefix(string(data), `{"type":"`+e.EntryType()+`","id":`) {
			t.Errorf("%T: %s", e, data)
		}
		got, err := UnmarshalEntry(data)
		if err != nil {
			t.Fatalf("%T: UnmarshalEntry(%s): %v", e, data, err)
		}
		if diff := cmp.Diff(e, got); diff != "" {
			t.Errorf("%T round trip (-want +got):\n%s", e, diff)
		}
	}
	root, _ := json.Marshal(entries[0])
	if !strings.Contains(string(root), `"parentId":null`) {
		t.Errorf("root entry must encode parentId as null: %s", root)
	}
}

func TestUnknownEntryIsPreservedVerbatim(t *testing.T) {
	line := `{"type":"label","id":"e5","parentId":"e4","timestamp":9,"label":"checkpoint","extra":{"x":[1,2]}}`
	e, err := UnmarshalEntry([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := e.(*UnknownEntry)
	if !ok || u.EntryType() != "label" || u.Base().ID != "e5" || *u.Base().ParentID != "e4" || u.Base().Timestamp != 9 {
		t.Fatalf("got %#v", e)
	}
	out, err := json.Marshal(e)
	if err != nil || string(out) != line {
		t.Errorf("re-encoded as %s (%v), want verbatim", out, err)
	}
	if _, err := json.Marshal(&UnknownEntry{Kind: "x", Raw: json.RawMessage(`{bad`)}); err == nil {
		t.Error("marshalled invalid raw JSON")
	}
}

func TestSetBase(t *testing.T) {
	var e SessionEntry = &BranchEntry{}
	e.SetBase(EntryBase{ID: "x", ParentID: strp("p"), Timestamp: 3})
	if e.Base().ID != "x" || *e.Base().ParentID != "p" {
		t.Errorf("Base() = %+v", e.Base())
	}
}

func TestUnmarshalEntryErrors(t *testing.T) {
	for input, want := range map[string]string{
		`{"type":"session","version":1}`: "unexpected session header",
		`{"id":"x"}`:                     `missing "type"`,
		`{"type":"message","id":"x","message":{"role":"no"}}`: `unknown role "no"`,
		`{"type":"message","id":5}`:                           `session entry "message"`,
		`{"type":"branch","id":5}`:                            `session entry "branch"`,
		`{"type":"future","id":5}`:                            `session entry "future"`,
	} {
		_, err := UnmarshalEntry([]byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("UnmarshalEntry(%s) err = %v, want %q", input, err, want)
		}
	}
}

func TestSessionHeaderAndSummaryJSON(t *testing.T) {
	h := SessionHeader{Type: "session", Version: SessionFormatVersion, ID: "s1", CWD: "/r", CreatedAt: 5}
	data, _ := json.Marshal(h)
	if string(data) != `{"type":"session","version":1,"id":"s1","cwd":"/r","createdAt":5}` {
		t.Errorf("header = %s", data)
	}
	var back SessionHeader
	if err := json.Unmarshal(data, &back); err != nil || back != h {
		t.Errorf("header round trip: %+v %v", back, err)
	}
}

func TestRPCCommandContentBlocks(t *testing.T) {
	tests := []struct {
		content string
		want    string // text of the result, or "err:<substring>"
	}{
		{`"fix it"`, "fix it"},
		{`[{"type":"text","text":"look"},{"type":"image","mimeType":"image/png","data":"AA=="}]`, "look"},
		{``, "err:required"},
		{`""`, "err:empty"},
		{`[]`, "err:empty"},
		{`42`, "err:string or an array"},
		{`[{"type":"tool_call","id":"c","name":"x","args":{}}]`, "err:not allowed"},
	}
	for _, tt := range tests {
		cmd := RPCCommand{ID: "1", Type: RPCPrompt, Content: json.RawMessage(tt.content)}
		bs, err := cmd.ContentBlocks()
		if want, isErr := strings.CutPrefix(tt.want, "err:"); isErr {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("content %s: err = %v, want %q", tt.content, err, want)
			}
			continue
		}
		if err != nil || bs.Text() != tt.want {
			t.Errorf("content %s: got %q, %v", tt.content, bs.Text(), err)
		}
	}
}

func TestRPCOutLinesRoundTrip(t *testing.T) {
	lines := []string{
		`{"type":"ready","contractVersion":"1.0.0","capabilities":["prompt","steer"]}`,
		`{"type":"response","id":"7","command":"prompt","ok":true,"data":{"runId":"r1"}}`,
		`{"type":"response","id":"8","command":"fork","ok":false,"error":{"code":"not_found","message":"no entry e9"}}`,
		`{"type":"event","event":{"type":"turn_start","seq":4,"ts":10,"runId":"r1","turn":1}}`,
	}
	for _, line := range lines {
		out, err := UnmarshalRPCOutLine([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		var v any
		switch {
		case out.Ready != nil:
			v = out.Ready
		case out.Response != nil:
			v = out.Response
		case out.Event != nil:
			v = out.Event
			if out.Event.Event.Type() != EventTurnStart {
				t.Errorf("event type %s", out.Event.Event.Type())
			}
		}
		data, err := json.Marshal(v)
		if err != nil || string(data) != line {
			t.Errorf("re-encoded %s (%v), want %s", data, err, line)
		}
	}
	for input, want := range map[string]string{
		`{"type":"banana"}`:                   `unknown type "banana"`,
		`{"type":"event","event":{"type":1}}`: "rpc event line",
		`{"type":"ready","capabilities":5}`:   "rpc ready line",
		`{"nope":1}`:                          `missing "type"`,
		`{"type":"event","event":5}`:          "rpc event line",
	} {
		if _, err := UnmarshalRPCOutLine([]byte(input)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("UnmarshalRPCOutLine(%s) err = %v, want %q", input, err, want)
		}
	}
}

func TestTaskResultRoundTrip(t *testing.T) {
	events := allEventSamples()
	r := TaskResult{
		FinalMessage: &AssistantMessage{ID: "a", Timestamp: 1, Provider: "p", Model: "m", StopReason: StopEndTurn, Content: Blocks{&TextBlock{Text: "done"}}},
		Events:       events, Usage: Usage{InputTokens: 5}, DurationMs: 1200, ToolCallCount: 3, EndReason: EndTimeout,
		Messages: Messages{&UserMessage{ID: "u", Timestamp: 1, Content: Blocks{&TextBlock{Text: "go"}}}}, SessionID: "s", Error: "",
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back TaskResult
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(r, back); diff != "" {
		t.Errorf("TaskResult round trip (-want +got):\n%s", diff)
	}
	if err := json.Unmarshal([]byte(`{"events":[{"type":"zzz"}]}`), &back); err == nil || !strings.Contains(err.Error(), "events[0]") {
		t.Errorf("bad event err = %v", err)
	}
	if err := json.Unmarshal([]byte(`{"durationMs":"x"}`), &back); err == nil {
		t.Error("accepted bad durationMs")
	}
}
