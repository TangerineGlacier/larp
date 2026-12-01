package contract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func strp(s string) *string { return &s }

func TestSessionEntriesRoundTrip(t *testing.T) {
	base := EntryBase{ID: "e2", ParentID: strp("e1"), Timestamp: 1792000000123}
	cost := &Usage{InputTokens: 5, OutputTokens: 1, TotalTokens: 6}
	entries := []SessionEntry{
		&MessageEntry{EntryBase: EntryBase{ID: "e1", Timestamp: 1000}, Message: &UserMessage{ID: "u", Timestamp: 1, Content: Blocks{&TextBlock{Text: "hi"}}}},
		&MessageEntry{EntryBase: base, Message: &SystemMessage{Timestamp: 3, Content: Blocks{}, Sections: []Section{{Name: "base", Text: "B"}}}},
		&ModelChangeEntry{EntryBase: base, Provider: "anthropic", Model: "claude-x"},
		&ThinkingLevelChangeEntry{EntryBase: base, ThinkingLevel: "high"},
		&UsageEntry{EntryBase: base, Kind: "cache_warm", Provider: "anthropic", Model: "claude-x", Usage: Usage{InputTokens: 5, TotalTokens: 5}, Note: "idle"},
		&CompactionEntry{
			EntryBase: base, Summary: "sum", FirstKeptEntryID: "e9", TokensBefore: 1000, TokensAfter: 200, Compactor: "digest",
			Details: json.RawMessage(`{"files":["a.go"]}`), Usage: cost, FromHook: true,
			SystemMessage: &SystemMessage{Timestamp: 4, Content: Blocks{}, ToolsAdded: []ToolSpec{{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)}}},
		},
		&BranchSummaryEntry{EntryBase: base, FromID: "e7", Summary: "branch", Details: json.RawMessage(`{}`), Usage: cost, FromHook: true},
		&CustomEntry{EntryBase: base, CustomType: "ext:guard", Data: json.RawMessage(`{"blocked":1}`)},
		&CustomMessageEntry{EntryBase: base, CustomType: "note", Content: Blocks{&TextBlock{Text: "n"}}, Details: json.RawMessage(`{"a":1}`), Display: true},
		&ContextEditEntry{EntryBase: base, TargetID: "e1", Replacement: &ContextEditReplacement{Content: Blocks{&TextBlock{Text: "[elided]"}}}},
		&ContextEditEntry{EntryBase: base, TargetID: "e1"}, // null replacement: leave the entry out
		&LabelEntry{EntryBase: base, TargetID: "e1", Label: "checkpoint"},
		&SessionInfoEntry{EntryBase: base, Name: "fix tests"},
		&BranchEntry{EntryBase: base, FromEntryID: "e7"},
	}
	// Every entry type the codec knows is exercised here.
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.EntryType()] = true
	}
	for kind := range entryKinds {
		if !seen[kind] {
			t.Errorf("entry type %q has no round-trip case", kind)
		}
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
	line := `{"type":"future_thing","id":"e5","parentId":"e4","timestamp":"2026-11-12T10:30:00.009Z","label":"checkpoint","extra":{"x":[1,2]}}`
	e, err := UnmarshalEntry([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := e.(*UnknownEntry)
	if !ok || u.EntryType() != "future_thing" || u.Base().ID != "e5" || *u.Base().ParentID != "e4" || u.Base().Timestamp.Time().Format("15:04:05.000") != "10:30:00.009" {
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
	e.SetBase(EntryBase{ID: "x", ParentID: strp("p"), Timestamp: EntryTime(3)})
	if e.Base().ID != "x" || *e.Base().ParentID != "p" {
		t.Errorf("Base() = %+v", e.Base())
	}
}

func TestUnmarshalEntryErrors(t *testing.T) {
	for input, want := range map[string]string{
		`{"type":"session","version":3}`: "unexpected session header",
		`{"id":"x"}`:                     `missing "type"`,
		`{"type":"message","id":"x","message":{"role":"no"}}`:      `unknown role "no"`,
		`{"type":"message","id":5}`:                                `session entry "message"`,
		`{"type":"branch","id":5}`:                                 `session entry "branch"`,
		`{"type":"future","id":5}`:                                 `session entry "future"`,
		`{"type":"session_info","id":"x","timestamp":"yesterday"}`: "not ISO 8601",
		`{"type":"session_info","id":"x","timestamp":true}`:        "ISO 8601 string or a number",
	} {
		_, err := UnmarshalEntry([]byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("UnmarshalEntry(%s) err = %v, want %q", input, err, want)
		}
	}
}

func TestSessionHeaderAndSummaryJSON(t *testing.T) {
	h := SessionHeader{Type: "session", Version: SessionFormatVersion, ID: "s1", CWD: "/r", Timestamp: 1792000000123}
	data, _ := json.Marshal(h)
	if string(data) != `{"type":"session","version":3,"id":"s1","timestamp":"2026-10-14T17:46:40.123Z","cwd":"/r"}` {
		t.Errorf("header = %s", data)
	}
	var back SessionHeader
	if err := json.Unmarshal(data, &back); err != nil || back != h {
		t.Errorf("header round trip: %+v %v", back, err)
	}
}

func TestRPCCommandContentBlocks(t *testing.T) {
	img := &ImageBlock{MimeType: "image/png", Data: "AA=="}
	tests := []struct {
		cmd  RPCCommand
		want string // text of the result, or "err:<substring>"
	}{
		{RPCCommand{Message: "fix it"}, "fix it"},
		{RPCCommand{Message: "look", Images: []*ImageBlock{img}}, "look"},
		{RPCCommand{Images: []*ImageBlock{img}}, ""}, // an image alone is a message
		{RPCCommand{}, "err:message is required"},
		{RPCCommand{Message: "  \n"}, "err:message is required"},
		{RPCCommand{Message: "x", Images: []*ImageBlock{{MimeType: "image/png"}}}, "err:images[0] needs data and mimeType"},
		{RPCCommand{Message: "x", Images: []*ImageBlock{nil}}, "err:images[0]"},
	}
	for _, tt := range tests {
		bs, err := tt.cmd.ContentBlocks()
		if want, isErr := strings.CutPrefix(tt.want, "err:"); isErr {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%+v: err = %v, want %q", tt.cmd, err, want)
			}
			continue
		}
		if err != nil || bs.Text() != tt.want {
			t.Errorf("%+v: got %q, %v", tt.cmd, bs.Text(), err)
		}
	}
}

// Commands decode from pi's JSON.
func TestRPCCommandJSON(t *testing.T) {
	var c RPCCommand
	in := `{"id":"1","type":"prompt","message":"hi","images":[{"type":"image","data":"AA==","mimeType":"image/png"}],"streamingBehavior":"followUp"}`
	if err := json.Unmarshal([]byte(in), &c); err != nil {
		t.Fatal(err)
	}
	if c.Message != "hi" || len(c.Images) != 1 || c.Images[0].MimeType != "image/png" || c.StreamingBehavior != StreamingFollowUp {
		t.Errorf("%+v", c)
	}
	c = RPCCommand{}
	if err := json.Unmarshal([]byte(`{"type":"set_model","provider":"p","modelId":"m"}`), &c); err != nil || c.ID != "" || c.Provider != "p" || c.ModelID != "m" {
		t.Errorf("%+v %v", c, err)
	}
}

func TestRPCOutLinesRoundTrip(t *testing.T) {
	lines := []string{
		`{"type":"ready","contractVersion":"2.1.0","capabilities":["prompt","steer"]}`,
		`{"type":"response","id":"7","command":"prompt","success":true,"data":{"disposition":"started","runId":"r1"}}`,
		`{"type":"response","command":"abort","success":true}`,
		`{"type":"response","id":"8","command":"fork","success":false,"error":"no entry e9","code":"not_found"}`,
		`{"type":"turn_start","seq":4,"ts":10,"runId":"r1","turn":1}`,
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
		case out.Event != nil: // events are written bare, as in pi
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
		`{"type":"banana"}`:                 `unknown type "banana"`,
		`{"type":"turn_start","turn":"x"}`:  "rpc event line",
		`{"type":"ready","capabilities":5}`: "rpc ready line",
		`{"nope":1}`:                        `missing "type"`,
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

// FuzzUnmarshalEntry: the entry codec never panics, and an entry it accepts re-encodes to something it
// also accepts and encodes the same way.
func FuzzUnmarshalEntry(f *testing.F) {
	for _, line := range []string{
		`{"type":"message","id":"e1","parentId":null,"timestamp":"2026-11-12T10:00:00.000Z","message":{"role":"user","content":"hi","timestamp":1}}`,
		`{"type":"message","id":"e2","parentId":"e1","timestamp":2,"message":{"role":"system","timestamp":1,"content":"","sections":{"a":"x","b":null}}}`,
		`{"type":"model_change","id":"e3","parentId":"e2","timestamp":3,"provider":"p","modelId":"m"}`,
		`{"type":"thinking_level_change","id":"e4","parentId":"e3","timestamp":4,"thinkingLevel":"high"}`,
		`{"type":"usage","id":"e5","parentId":"e4","timestamp":5,"kind":"k","provider":"p","model":"m","usage":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0,"totalTokens":3,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}}}`,
		`{"type":"compaction","id":"e6","parentId":"e5","timestamp":6,"summary":"s","firstKeptEntryId":"e1","tokensBefore":9,"systemMessage":{"role":"system","timestamp":1,"content":[]}}`,
		`{"type":"branch_summary","id":"e7","parentId":"e6","timestamp":7,"fromId":"e1","summary":"s"}`,
		`{"type":"custom","id":"e8","parentId":"e7","timestamp":8,"customType":"t","data":{"a":1}}`,
		`{"type":"custom_message","id":"e9","parentId":"e8","timestamp":9,"customType":"t","content":"c","display":true}`,
		`{"type":"context_edit","id":"e10","parentId":"e9","timestamp":10,"targetId":"e1","replacement":null}`,
		`{"type":"context_edit","id":"e11","parentId":"e10","timestamp":11,"targetId":"e1","replacement":{"content":"x"}}`,
		`{"type":"label","id":"e12","parentId":"e11","timestamp":12,"targetId":"e1","label":"l"}`,
		`{"type":"session_info","id":"e13","parentId":"e12","timestamp":13,"name":"n"}`,
		`{"type":"branch","id":"e14","parentId":"e13","timestamp":14,"fromEntryId":"e2"}`,
		`{"type":"future","id":"e15","parentId":null,"timestamp":15,"x":[1]}`,
	} {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := UnmarshalEntry(data)
		if err != nil {
			return
		}
		first, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("marshal a decoded entry: %v", err)
		}
		again, err := UnmarshalEntry(first)
		if err != nil {
			t.Fatalf("re-decode of own output failed: %v\n%s", err, first)
		}
		second, err := json.Marshal(again)
		if err != nil || string(first) != string(second) {
			t.Fatalf("encoding not stable (%v)\n1: %s\n2: %s", err, first, second)
		}
	})
}

func TestPrefixPlan(t *testing.T) {
	s := &CompactionSummaryMessage{Summary: "s"}
	res := PrefixPlan(4, 3, s)
	if res == nil || len(res.Plan) != 4 || res.Plan[0] != Summarize || res.Plan[2] != Summarize || res.Plan[3] != Keep || len(res.Summaries) != 1 || res.Summaries[0] != s {
		t.Errorf("%+v", res)
	}
	for _, c := range [][2]int{{4, 0}, {4, 4}, {4, 9}, {0, 0}} {
		if PrefixPlan(c[0], c[1], s) != nil {
			t.Errorf("PrefixPlan(%d, %d) should be nil", c[0], c[1])
		}
	}
	if PrefixPlan(4, 2, nil) != nil {
		t.Error("a plan without a summary")
	}
	if !Keep.Valid() || !Summarize.Valid() || !Drop.Valid() || Disposition("").Valid() || Disposition("erase").Valid() {
		t.Error("Disposition.Valid")
	}
}

func TestPinnedRoundTrip(t *testing.T) {
	msgs := Messages{
		&UserMessage{Content: Blocks{&TextBlock{Text: "u"}}, Pinned: true},
		&AssistantMessage{Content: Blocks{&TextBlock{Text: "a"}}, StopReason: StopEndTurn, Pinned: true},
		&ToolResultMessage{ToolCallID: "c", ToolName: "t", Content: Blocks{&TextBlock{Text: "r"}}, Pinned: true},
		&UserMessage{Content: Blocks{&TextBlock{Text: "plain"}}},
	}
	data, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"pinned":true`); n != 3 {
		t.Errorf("%d pinned fields in %s", n, data)
	}
	var back Messages
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	for i, m := range back {
		if IsPinned(m) != (i < 3) {
			t.Errorf("message %d: pinned = %v", i, IsPinned(m))
		}
	}
	if IsPinned(&CompactionSummaryMessage{}) || IsPinned(nil) {
		t.Error("only user, assistant and tool-result messages can be pinned")
	}
}
