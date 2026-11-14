package contract

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func spec(name, desc string) ToolSpec {
	return ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func sys(ts int64, sections []Section, added []ToolSpec, removed ...string) *SystemMessage {
	m := &SystemMessage{Timestamp: ts, Sections: sections, ToolsAdded: added}
	for _, n := range removed {
		m.ToolsRemoved = append(m.ToolsRemoved, ToolReference{Name: n})
	}
	return m
}

func sec(name, text string) Section { return Section{Name: name, Text: text} }

func TestSystemMessageDecodesAndKeepsSectionOrder(t *testing.T) {
	data, err := os.ReadFile("testdata/messages/system_leading.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := UnmarshalMessage(data)
	if err != nil {
		t.Fatal(err)
	}
	sm, ok := m.(*SystemMessage)
	if !ok || sm.Role() != RoleSystem {
		t.Fatalf("got %T", m)
	}
	var names []string
	for _, s := range sm.Sections {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, "|"); got != "base|agents:/repo/AGENTS.md|env" {
		t.Errorf("section order = %s", got)
	}
	if sm.Sections[2].Cache == nil || !sm.Sections[2].Cache.Breakpoint || sm.Sections[0].Cache != nil {
		t.Errorf("section hints = %+v", sm.Sections)
	}
	if len(sm.ToolsAdded) != 2 || sm.ToolsAdded[1].Cache == nil || sm.ToolsAdded[0].Cache != nil {
		t.Errorf("tools = %+v", sm.ToolsAdded)
	}
	// Order survives encoding, too (encoding/json maps would sort the keys).
	out, _ := json.Marshal(sm)
	i, j, k := strings.Index(string(out), `"base"`), strings.Index(string(out), `"agents:`), strings.Index(string(out), `"env":"Env`)
	if i >= j || j >= k {
		t.Errorf("encoded sections out of order: %s", out)
	}
}

func TestSystemMessageFromPi(t *testing.T) {
	// How pi's coding agent writes one: empty content, named sections, tools, timestamp last.
	data := `{"role":"system","content":"","sections":{"preamble":"You are an expert.","project_context":"<project_context>\nrules\n</project_context>"},` +
		`"toolsAdded":[{"name":"read","description":"Read","parameters":{"type":"object"}}],"timestamp":1765233665000}`
	m, err := UnmarshalMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	sm := m.(*SystemMessage)
	if len(sm.Content) != 0 || len(sm.Sections) != 2 || sm.Sections[0].Name != "preamble" || sm.Timestamp != 1765233665000 {
		t.Errorf("decoded %+v", sm)
	}
	if got := sm.Text(); got != "You are an expert.\n\n<project_context>\nrules\n</project_context>" {
		t.Errorf("Text() = %q", got)
	}
	if tools := CurrentTools(Messages{sm}); len(tools) != 1 || tools[0].Name != "read" || string(tools[0].InputSchema) != `{"type":"object"}` {
		t.Errorf("tools = %+v", tools)
	}
}

func TestSectionObjectCodec(t *testing.T) {
	var so sectionObject
	if err := json.Unmarshal([]byte(`{"b":"2","a":null,"b":"3","c":"x"}`), &so); err != nil {
		t.Fatal(err)
	}
	want := sectionObject{{Name: "b", Text: "3"}, {Name: "a", Remove: true}, {Name: "c", Text: "x"}}
	if diff := cmp.Diff(want, so); diff != "" {
		t.Errorf("repeated key keeps its first position and last value (-want +got):\n%s", diff)
	}
	for _, bad := range []string{`[1]`, `{"a":5}`, `{"a":{}}`, `"x"`} {
		var x sectionObject
		if err := json.Unmarshal([]byte(bad), &x); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	var null sectionObject
	if err := json.Unmarshal([]byte(`null`), &null); err != nil || null != nil {
		t.Errorf("null: %v %v", null, err)
	}
}

func TestSystemMessageRejectsNonTextContent(t *testing.T) {
	_, err := UnmarshalMessage([]byte(`{"role":"system","timestamp":1,"content":[{"type":"image","data":"x","mimeType":"image/png"}]}`))
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("err = %v", err)
	}
}

func TestCurrentToolsReplay(t *testing.T) {
	msgs := Messages{
		sys(1, nil, []ToolSpec{spec("read", "v1"), spec("bash", "v1"), spec("ls", "v1")}),
		&UserMessage{Content: Blocks{&TextBlock{Text: "hi"}}},
		sys(2, nil, []ToolSpec{spec("read", "v2")}, "bash"), // redefine read in place, drop bash
		sys(3, nil, []ToolSpec{spec("bash", "v3")}),         // bash comes back, at the end
	}
	var got []string
	for _, tl := range CurrentTools(msgs) {
		got = append(got, tl.Name+":"+tl.Description)
	}
	if want := "read:v2 ls:v1 bash:v3"; strings.Join(got, " ") != want {
		t.Errorf("tools = %v, want %s", got, want)
	}
	if CurrentTools(nil) == nil || len(CurrentTools(nil)) != 0 {
		t.Error("no system messages: want an empty, non-nil list")
	}
	req := &Request{Messages: msgs}
	if len(req.Tools()) != 3 {
		t.Errorf("Request.Tools = %d", len(req.Tools()))
	}
}

func TestCurrentSystemMessageReplay(t *testing.T) {
	first := sys(10, []Section{sec("base", "Be brief."), sec("env", "day 1"), sec("agents:a", "rules")}, []ToolSpec{spec("read", "r")})
	first.Content = Blocks{&TextBlock{Text: "Top."}}
	second := sys(20, []Section{sec("env", "day 2"), {Name: "agents:a", Remove: true}, sec("ext:x", "extra")}, nil)
	second.Content = Blocks{&TextBlock{Text: "More."}}
	cur := CurrentSystemMessage(Messages{first, &UserMessage{}, second})
	if cur == nil || cur.Timestamp != 10 {
		t.Fatalf("cur = %+v", cur)
	}
	if got := cur.Text(); got != "Top.\n\nMore.\n\nBe brief.\n\nday 2\n\nextra" {
		t.Errorf("Text() = %q", got)
	}
	var names []string
	for _, s := range cur.Sections {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "base,env,ext:x" { // env keeps its place; agents:a is gone
		t.Errorf("sections = %v", names)
	}
	if len(cur.ToolsAdded) != 1 {
		t.Errorf("tools = %+v", cur.ToolsAdded)
	}
	if (&Request{Messages: Messages{first, second}}).SystemPrompt() != cur.Text() {
		t.Error("Request.SystemPrompt differs from CurrentSystemMessage().Text()")
	}
	if CurrentSystemMessage(Messages{&UserMessage{}}) != nil || (&Request{}).SystemPrompt() != "" {
		t.Error("no system message must give nil and an empty prompt")
	}
	// Tools alone are enough for a replayed message, as in pi.
	if m := CurrentSystemMessage(Messages{sys(5, nil, []ToolSpec{spec("a", "")})}); m == nil || m.Timestamp != 5 {
		t.Errorf("tools-only = %+v", m)
	}
}

func TestUpdateText(t *testing.T) {
	m := sys(1, []Section{sec("env", "day 2"), {Name: "gone", Remove: true}}, nil)
	m.Content = Blocks{&TextBlock{Text: "Heads up."}}
	want := "Heads up.\n\nUpdated system prompt section \"env\":\n\nday 2\n\nRemoved system prompt section \"gone\"."
	if got := m.UpdateText(); got != want {
		t.Errorf("UpdateText() = %q", got)
	}
}

func TestInitialAndCollapse(t *testing.T) {
	lead := sys(1, []Section{sec("base", "B")}, []ToolSpec{spec("read", "")})
	upd := sys(2, []Section{sec("base", "B2")}, nil)
	user := &UserMessage{Content: Blocks{&TextBlock{Text: "u"}}}
	msgs := Messages{lead, user, upd, user}
	if InitialSystemMessage(msgs) != lead || InitialSystemMessage(Messages{user, lead}) != nil || InitialSystemMessage(nil) != nil {
		t.Error("InitialSystemMessage")
	}
	if got := WithoutInitialSystemMessage(msgs); len(got) != 3 || got[0] != Message(user) {
		t.Errorf("WithoutInitialSystemMessage = %d messages", len(got))
	}
	if got := WithoutInitialSystemMessage(Messages{user}); len(got) != 1 {
		t.Error("nothing to drop")
	}
	collapsed := CollapseSystemMessages(msgs)
	if len(collapsed) != 3 {
		t.Fatalf("collapsed = %d messages", len(collapsed))
	}
	head, ok := collapsed[0].(*SystemMessage)
	if !ok || head.Text() != "B2" || len(head.ToolsAdded) != 1 || collapsed[1] != Message(user) {
		t.Errorf("collapsed head = %+v", collapsed[0])
	}
	if conv := ConversationMessages(msgs); len(conv) != 2 {
		t.Errorf("ConversationMessages = %d", len(conv))
	}
	if len(CollapseSystemMessages(Messages{user})) != 1 {
		t.Error("no system message: collapse is the identity")
	}
}

func TestSectionPatch(t *testing.T) {
	have := []Section{sec("base", "B"), sec("env", "e1"), sec("old", "o")}
	desired := []Section{sec("base", "B"), sec("env", "e2"), sec("new", "n"), sec("env", "e3")} // env repeated: last wins
	patch := SectionPatch(have, desired)
	want := []Section{sec("env", "e3"), sec("new", "n"), {Name: "old", Remove: true}}
	if diff := cmp.Diff(want, patch); diff != "" {
		t.Errorf("patch (-want +got):\n%s", diff)
	}
	if p := SectionPatch(have, have); p != nil {
		t.Errorf("unchanged prompt gave a patch: %+v", p)
	}
	if p := SectionPatch(nil, desired); len(p) != 3 {
		t.Errorf("first declaration = %+v", p)
	}
}

func TestToolChanges(t *testing.T) {
	prev := []ToolSpec{spec("read", "r"), spec("bash", "b"), spec("old", "o")}
	cur := []ToolSpec{spec("read", "r"), {Name: "bash", Description: "b2", InputSchema: json.RawMessage(`{"type":"object"}`), Cache: &CacheHint{Breakpoint: true}}, spec("new", "n")}
	added, removed := ToolChanges(prev, cur)
	var a, r []string
	for _, x := range added {
		a = append(a, x.Name)
		if x.Cache != nil {
			t.Errorf("%s: cache hints are not part of a declaration", x.Name)
		}
	}
	for _, x := range removed {
		r = append(r, x.Name)
	}
	if strings.Join(a, ",") != "bash,new" || strings.Join(r, ",") != "bash,old" { // a changed tool is a removal plus an addition
		t.Errorf("added %v removed %v", a, r)
	}
	if a, r := ToolChanges(prev, prev); a != nil || r != nil {
		t.Errorf("unchanged tools gave %v %v", a, r)
	}
	// Whitespace in a schema is not a change.
	x := ToolSpec{Name: "t", InputSchema: json.RawMessage(`{ "type": "object" }`)}
	y := ToolSpec{Name: "t", InputSchema: json.RawMessage(`{"type":"object"}`)}
	if !SameToolDeclaration(x, y) {
		t.Error("schemas differing only in whitespace must match")
	}
	if !SameToolDeclaration(ToolSpec{Name: "t", InputSchema: json.RawMessage(`{bad`)}, ToolSpec{Name: "t", InputSchema: json.RawMessage(`{bad`)}) {
		t.Error("identical invalid schemas must match")
	}
}
