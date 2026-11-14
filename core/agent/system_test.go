package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

func TestSystemBuilder(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("echo", `{"text":"a"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"b"}`).Build(),
		larptest.Turn().ToolCall("echo", `{"text":"c"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	reg, _ := tool.NewRegistry(echoTool())
	calls := 0
	var seen contract.PromptContext
	builder := func(_ context.Context, pc contract.PromptContext) ([]contract.Section, error) {
		calls++
		seen = pc
		switch calls {
		case 2:
			return nil, errors.New("disk on fire")
		case 3:
			panic("worse")
		}
		return []contract.Section{{Name: "base", Text: "built " + string(rune('0'+calls))}}, nil
	}
	a, err := New(Options{
		Provider: m, Tools: reg, CWD: "/w", System: []contract.Section{{Name: "static", Text: "unused"}},
		SystemBuilder: builder, NewID: counterIDs(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, res := run(t, a, "go")
	if res.Reason != contract.EndCompleted || calls != 4 {
		t.Fatalf("%s, builder called %d times", res.Reason, calls)
	}
	want := []string{"built 1", "built 1", "built 1", "built 4"}
	for i, req := range m.Requests() {
		if req.SystemPrompt() != want[i] {
			t.Errorf("request %d system %q, want %q", i, req.SystemPrompt(), want[i])
		}
	}
	errs := ofType[*contract.ErrorEvent](events)
	if len(errs) != 2 || errs[0].Code != "system_prompt" || errs[0].Fatal || errs[1].Code != "system_prompt" {
		t.Errorf("errors %+v", errs)
	}
	if seen.CWD != "/w" || len(seen.Tools) != 1 || seen.Model.ID != m.Info().ID {
		t.Errorf("prompt context %+v", seen)
	}
}

func TestSystemBuilderFailingFirstUsesStaticSystem(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	a, err := New(Options{
		Provider: m, System: []contract.Section{{Name: "static", Text: "fallback"}},
		SystemBuilder: func(context.Context, contract.PromptContext) ([]contract.Section, error) { return nil, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, _ := run(t, a, "go")
	if m.Requests()[0].SystemPrompt() != "fallback" {
		t.Errorf("system %q", m.Requests()[0].SystemPrompt())
	}
	if errs := ofType[*contract.ErrorEvent](events); len(errs) != 1 || errs[0].Code != "system_prompt" {
		t.Errorf("errors %+v", errs)
	}
}

// leading returns the request's leading system message.
func leading(req *contract.Request) *contract.SystemMessage {
	return contract.InitialSystemMessage(req.Messages)
}

// conv returns the request's messages without its system messages, for assertions about
// the conversation by position.
func conv(req *contract.Request) contract.Messages {
	return contract.ConversationMessages(req.Messages)
}

// reqJSON encodes a request's messages, one JSON value per message.
func reqJSON(t *testing.T, req *contract.Request) []string {
	t.Helper()
	out := make([]string, len(req.Messages))
	for i, m := range req.Messages {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(b)
	}
	return out
}

func systemMessages(msgs contract.Messages) []*contract.SystemMessage {
	var out []*contract.SystemMessage
	for _, m := range msgs {
		if sm, ok := m.(*contract.SystemMessage); ok {
			out = append(out, sm)
		}
	}
	return out
}

func sectionText(sm *contract.SystemMessage) string {
	var parts []string
	for _, s := range sm.Sections {
		if s.Remove {
			parts = append(parts, "-"+s.Name)
		} else {
			parts = append(parts, s.Name+"="+s.Text)
		}
	}
	return strings.Join(parts, "|")
}

// TestSystemMessagesDeclareThenPatch covers the contract of CORE-060: the prompt and the tools
// are declared once, in a leading system message; a change appends a patch; and the earlier
// part of every request stays byte-identical, so the provider's cached prefix survives.
func TestSystemMessagesDeclareThenPatch(t *testing.T) {
	m := larptest.NewMockProvider(
		larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(),
		larptest.Turn().Text("three").Build(), larptest.Turn().Text("four").Build(),
	)
	reg, _ := tool.NewRegistry(echoTool())
	sess := newSession(t)
	env := "env v1"
	a, err := New(Options{
		Provider: m, Tools: reg, Session: sess, NewID: counterIDs(),
		SystemBuilder: func(context.Context, contract.PromptContext) ([]contract.Section, error) {
			return []contract.Section{{Name: "base", Text: "Be brief."}, {Name: "env", Text: env}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	run(t, a, "1") // declares everything
	run(t, a, "2") // nothing changed
	env = "env v2"
	if err := reg.Add(funcTool{name: "extra", fn: nil}); err != nil {
		t.Fatal(err)
	}
	run(t, a, "3") // a section changed and a tool was added: one patch
	reg.Remove("echo")
	run(t, a, "4") // a tool was removed

	reqs := m.Requests()
	sys := func(i int) []*contract.SystemMessage { return systemMessages(reqs[i].Messages) }

	// Declared once, leading, with the sections in order and the tools.
	lead := contract.InitialSystemMessage(reqs[0].Messages)
	if lead == nil || sectionText(lead) != "base=Be brief.|env=env v1" || len(lead.ToolsAdded) != 1 || lead.ToolsAdded[0].Name != "echo" {
		t.Fatalf("leading message %+v", lead)
	}
	if len(sys(1)) != 1 {
		t.Errorf("request 2 has %d system messages although nothing changed", len(sys(1)))
	}
	// One patch for the section and the tool.
	if got := sys(2); len(got) != 2 || sectionText(got[1]) != "env=env v2" || len(got[1].ToolsAdded) != 1 || got[1].ToolsAdded[0].Name != "extra" || len(got[1].ToolsRemoved) != 0 {
		t.Fatalf("request 3 patch: %+v", got)
	}
	// A removal.
	if got := sys(3); len(got) != 3 || len(got[2].ToolsRemoved) != 1 || got[2].ToolsRemoved[0].Name != "echo" || len(got[2].Sections) != 0 {
		t.Fatalf("request 4 patch: %+v", got)
	}
	// What the model has now, by replay.
	if got := reqs[3].SystemPrompt(); got != "Be brief.\n\nenv v2" {
		t.Errorf("replayed prompt %q", got)
	}
	var names []string
	for _, ts := range reqs[3].Tools() {
		names = append(names, ts.Name)
	}
	if strings.Join(names, ",") != "extra" {
		t.Errorf("replayed tools %v", names)
	}
	// Stable prefix: every request begins with exactly the previous request's messages (the
	// previous turn's reply and the new input are added after them).
	for i := 1; i < len(reqs); i++ {
		prev, cur := reqJSON(t, reqs[i-1]), reqJSON(t, reqs[i])
		for j := range prev {
			if prev[j] != cur[j] {
				t.Fatalf("request %d changed message %d of the earlier request:\n%s\n%s", i+1, j, prev[j], cur[j])
			}
		}
	}
	// Persisted in order, ahead of the message they precede, so a resumed session knows what the
	// model saw. The patches are not message events.
	var order []string
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok {
			order = append(order, string(me.Message.Role()))
		}
	}
	want := "system user assistant user assistant system user assistant system user assistant"
	if strings.Join(order, " ") != want {
		t.Errorf("session order\n got %s\nwant %s", strings.Join(order, " "), want)
	}
	if st := a.State(); st.MessageCount != 8 {
		t.Errorf("MessageCount %d counts system messages", st.MessageCount)
	}
}

func TestNoSystemMessageWithoutPromptOrTools(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	a, _ := New(Options{Provider: m})
	defer a.Close()
	run(t, a, "hi")
	if n := len(systemMessages(m.Requests()[0].Messages)); n != 0 {
		t.Errorf("%d system messages for an agent with no prompt and no tools", n)
	}
}

func TestResumeDoesNotRedeclareAndPatchesChanges(t *testing.T) {
	store := session.NewMemory(session.Options{})
	s, _ := store.Create(context.Background(), contract.CreateOptions{CWD: "/r"})
	reg, _ := tool.NewRegistry(echoTool())
	text := "v1"
	opts := func(p contract.Provider, r contract.ToolRegistry) Options {
		return Options{Provider: p, Tools: r, NewID: counterIDs(), SystemBuilder: func(context.Context, contract.PromptContext) ([]contract.Section, error) {
			return []contract.Section{{Name: "base", Text: text}}, nil
		}}
	}
	o1 := opts(larptest.NewMockProvider(larptest.Turn().Text("a").Build()), reg)
	o1.Session = s
	a, _ := New(o1)
	run(t, a, "first")
	a.Close()

	// Resume with nothing changed: the model already has the prompt and the tools.
	second := larptest.NewMockProvider(larptest.Turn().Text("b").Build(), larptest.Turn().Text("c").Build())
	b, err := FromSession(context.Background(), s, opts(second, reg))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	run(t, b, "second")
	if n := len(systemMessages(second.Requests()[0].Messages)); n != 1 {
		t.Errorf("resumed request has %d system messages, want the one persisted", n)
	}
	// The prompt changed while the session was closed: the next request carries a patch.
	text = "v2"
	run(t, b, "third")
	got := systemMessages(second.Requests()[1].Messages)
	if len(got) != 2 || sectionText(got[1]) != "base=v2" || len(got[1].ToolsAdded) != 0 {
		t.Errorf("after the change: %+v", got)
	}
	if prompt := second.Requests()[1].SystemPrompt(); prompt != "v2" {
		t.Errorf("replayed prompt %q", prompt)
	}
}

func TestAssistantMessagesCarryTheModelsAPI(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Build(), larptest.Turn().Error(contract.ErrAuth, "no").Build())
	a := newAgent(t, m)
	_, res := run(t, a, "one")
	if res.FinalMessage.API != "mock" {
		t.Errorf("api = %q, want the model's (mock)", res.FinalMessage.API)
	}
	_, res = run(t, a, "two") // a failed message carries it too
	if res.FinalMessage.StopReason != contract.StopError || res.FinalMessage.API != "mock" {
		t.Errorf("failed message %+v", res.FinalMessage)
	}
}

// TestProviderNeverSeesCodingAgentRoles: pi's extra roles live in the conversation (and are
// returned by Messages), but the request carries them as user messages, and drops a command the
// user ran with the "!!" prefix.
func TestProviderNeverSeesCodingAgentRoles(t *testing.T) {
	zero := 0
	seed := contract.Messages{
		&contract.BashExecutionMessage{Command: "git status", Output: "clean", ExitCode: &zero, Timestamp: 1},
		&contract.BashExecutionMessage{Command: "echo secret", Output: "secret", ExitCode: &zero, ExcludeFromContext: true, Timestamp: 2},
		&contract.CustomMessage{CustomType: "note", Content: contract.Blocks{&contract.TextBlock{Text: "use tabs"}}, Display: true, Timestamp: 3},
	}
	m := larptest.NewMockProvider(larptest.Turn().Text("ok").Build())
	a, err := New(Options{Provider: m, Messages: seed})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	run(t, a, "go")
	var texts []string
	for _, msg := range m.Requests()[0].Messages {
		um, ok := msg.(*contract.UserMessage)
		if !ok {
			t.Fatalf("a provider would see %T", msg)
		}
		texts = append(texts, um.Content.Text())
	}
	if want := []string{"Ran `git status`\n```\nclean\n```", "use tabs", "go"}; strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Errorf("request messages %q, want %q", texts, want)
	}
	if got := a.Messages(); len(got) != 5 || got[0].Role() != contract.RoleBashExecution || got[2].Role() != contract.RoleCustom {
		t.Errorf("the conversation lost its roles: %d messages", len(got))
	}
}
