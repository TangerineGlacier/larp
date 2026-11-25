package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

// typeText types s into the model key by key.
func typeText(m *tuiModel, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func shiftEnter() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift} }

func userTexts(msgs contract.Messages) []string {
	var out []string
	for _, msg := range msgs {
		if u, ok := msg.(*contract.UserMessage); ok {
			out = append(out, u.Content.Text())
		}
	}
	return out
}

func TestEditorMultilineAndHistory(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// shift+enter and ctrl+j insert new lines; enter sends the whole text.
	typeText(m, "line a")
	m.Update(shiftEnter())
	typeText(m, "line b")
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	typeText(m, "line c")
	if got := m.editor.value(); got != "line a\nline b\nline c" {
		t.Fatalf("editor value %q", got)
	}
	if !strings.Contains(plain(m.View().Content), "  line b") {
		t.Errorf("continuation lines not shown:\n%s", plain(m.View().Content))
	}
	m.Update(press("enter"))
	drainRun(t, m)
	typeText(m, "second")
	m.Update(press("enter"))
	drainRun(t, m)
	if got := userTexts(rt.Agent().Messages()); len(got) != 2 || got[0] != "line a\nline b\nline c" {
		t.Fatalf("sent %q", got)
	}

	// up and down walk the history and come back to the draft.
	typeText(m, "draft")
	for _, want := range []string{"second", "line a\nline b\nline c"} {
		m.editor.ta.MoveToBegin()
		m.Update(press("up"))
		if got := m.editor.value(); got != want {
			t.Fatalf("up: %q, want %q", got, want)
		}
	}
	m.editor.ta.MoveToBegin()
	if m.Update(press("up")); m.editor.value() != "line a\nline b\nline c" {
		t.Error("up past the oldest prompt changed the editor")
	}
	for _, want := range []string{"second", "draft"} {
		m.editor.ta.MoveToEnd()
		m.Update(press("down"))
		if got := m.editor.value(); got != want {
			t.Fatalf("down: %q, want %q", got, want)
		}
	}
}

func TestEditorCompletion(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	typeText(m, "/lo")
	if len(m.editor.menu) != 2 || m.editor.menu[0].text != "login" || m.editor.menu[1].text != "logout" {
		t.Fatalf("menu for /lo: %+v", m.editor.menu)
	}
	view := plain(m.View().Content)
	if !strings.Contains(view, "/login [provider]") || !strings.Contains(view, "tab complete") {
		t.Errorf("menu not shown:\n%s", view)
	}
	// A command with a required argument is completed, not run.
	m.Update(press("down"))
	m.Update(press("tab"))
	if m.editor.value() != "/logout " || len(m.editor.menu) != 0 {
		t.Errorf("tab on /logout: %q, menu %d", m.editor.value(), len(m.editor.menu))
	}

	// esc closes the menu and keeps the text.
	m.editor.setValue("")
	typeText(m, "/th")
	m.Update(press("esc"))
	if len(m.editor.menu) != 0 || m.editor.value() != "/th" {
		t.Errorf("esc: %q, menu %d", m.editor.value(), len(m.editor.menu))
	}

	// A command without required arguments runs when chosen with enter.
	m.editor.setValue("")
	typeText(m, "/hel")
	m.Update(press("enter"))
	if !strings.Contains(plain(m.View().Content), "Commands") || m.editor.value() != "" {
		t.Errorf("enter on /help did not run it: editor %q", m.editor.value())
	}
	// After a space the menu offers the command's arguments (TUI-024); a path opens none.
	typeText(m, "/thinking h")
	if len(m.editor.menu) == 0 || m.editor.menu[0].text != "thinking high" {
		t.Errorf("argument completion: %+v", m.editor.menu)
	}
	m.editor.setValue("")
	typeText(m, "/name some words")
	if len(m.editor.menu) != 0 {
		t.Error("menu open for a free-text argument")
	}
	m.editor.setValue("")
	typeText(m, "/usr/")
	if len(m.editor.menu) != 0 {
		t.Error("menu open for a path")
	}
}

func TestEditorFollowUp(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().Delay(150*time.Millisecond).Text("working").Build(),
		larptest.Turn().Text("did the follow-up").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	submit(m, "start")
	typeText(m, "and then this")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if m.editor.value() != "" || m.status != "follow-up queued" {
		t.Fatalf("alt+enter: editor %q, status %q", m.editor.value(), m.status)
	}
	sawQueue := false
	for m.running {
		msg := m.sub.Next()()
		if _, closed := msg.(teabridge.ClosedMsg); closed {
			t.Fatal("stream closed")
		}
		m.Update(msg)
		if strings.Contains(plain(m.bottom()), "queued: 1 follow-up") {
			sawQueue = true
		}
	}
	if !sawQueue {
		t.Error("the queued follow-up was never shown")
	}
	if got := userTexts(rt.Agent().Messages()); len(got) != 2 || got[1] != "and then this" {
		t.Errorf("follow-up not sent: %q", got)
	}
	// Idle, alt+enter is a new line.
	typeText(m, "x")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if m.editor.value() != "x\n" {
		t.Errorf("idle alt+enter: %q", m.editor.value())
	}
}

func TestSessionsNewResumeForkName(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first answer").Build(),
		larptest.Turn().Text("second answer").Build(),
	)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	submit(m, "first question")
	drainRun(t, m)
	submit(m, "second question")
	drainRun(t, m)
	first := rt.Session().Header().ID

	submit(m, "/name")
	if m.status != "usage: /name <text>" {
		t.Errorf("/name without a name: %q", m.status)
	}
	submit(m, "/name bug hunt")
	if !strings.Contains(m.header(), "bug hunt") {
		t.Errorf("header %q", plain(m.header()))
	}

	// /new: an empty transcript on a new session; the old generation's messages are dropped.
	oldGen := m.gen
	submit(m, "/new")
	if rt.Session().Header().ID == first || m.gen != oldGen+1 {
		t.Fatal("/new did not switch sessions")
	}
	if view := plain(m.View().Content); strings.Contains(view, "first question") || !strings.Contains(view, "New session.") {
		t.Errorf("transcript after /new:\n%s", view)
	}
	m.running = true
	m.Update(subMsg{gen: oldGen, msg: teabridge.ClosedMsg{}})
	if !m.running {
		t.Error("a message from the old subscription was applied")
	}
	m.running = false

	// /resume lists both sessions; choosing the named one restores its transcript.
	submit(m, "/resume")
	if m.picker == nil || m.picker.kind != pickSession || len(m.picker.all) != 2 {
		t.Fatalf("/resume picker: %+v", m.picker)
	}
	typeText(m, "bug hunt")
	m.Update(press("enter"))
	if rt.Session().Header().ID != first {
		t.Fatal("/resume did not switch back")
	}
	view := plain(m.View().Content)
	if !strings.Contains(view, "first question") || !strings.Contains(view, "second answer") {
		t.Errorf("transcript after /resume:\n%s", view)
	}
	submit(m, "/resume "+first[:6])
	if m.status != "already in this session" {
		t.Errorf("/resume <current>: %q", m.status)
	}
	// The session /new left empty is no longer offered; an unknown ID says so.
	submit(m, "/resume")
	if m.picker == nil || len(m.picker.all) != 1 || m.picker.all[0].value != first {
		t.Fatalf("/resume after leaving an empty session: %+v", m.picker)
	}
	m.Update(press("esc"))
	submit(m, "/resume zzzz")
	if !strings.HasPrefix(m.status, "no session zzzz") {
		t.Errorf("/resume <unknown>: %q", m.status)
	}

	// /fork from the second question: the new session holds only the first exchange, and the
	// question comes back in the editor.
	submit(m, "/fork")
	if m.picker == nil || m.picker.kind != pickFork || m.picker.shown[0].label != "second question" {
		t.Fatalf("/fork picker: %+v", m.picker)
	}
	m.Update(press("enter"))
	if rt.Session().Header().ID == first {
		t.Fatal("/fork did not switch")
	}
	if got := userTexts(rt.Agent().Messages()); len(got) != 1 || got[0] != "first question" {
		t.Errorf("forked context %q", got)
	}
	if m.editor.value() != "second question" {
		t.Errorf("editor after fork %q", m.editor.value())
	}
	if !strings.Contains(plain(m.View().Content), "Forked into a new session") {
		t.Error("no fork notice")
	}
}

func TestSessionsRefusedWhileRunning(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Delay(100 * time.Millisecond).Text("slow").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	submit(m, "go")
	for _, c := range []string{"/new", "/resume", "/fork"} {
		submit(m, c)
		if !strings.Contains(m.status, "once the agent is idle") {
			t.Errorf("%s while running: %q", c, m.status)
		}
	}
	drainRun(t, m)
	submit(m, "/fork")
	if m.picker == nil {
		t.Error("/fork after the run")
	}
}

func TestFooterAndThinking(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("hi").Usage(1200, 300).Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	submit(m, "hello")
	drainRun(t, m)

	foot := plain(m.footer())
	for _, want := range []string{"ctx ", "/200.0k", "1.2k in / 300 out", "thinking "} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer missing %q: %q", want, foot)
		}
	}

	submit(m, "/thinking high")
	if rt.Agent().Thinking() != contract.ThinkingHigh || m.status != "thinking high" {
		t.Errorf("/thinking high: %s, %q", rt.Agent().Thinking(), m.status)
	}
	m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if rt.Agent().Thinking() != contract.ThinkingOff {
		t.Errorf("ctrl+t after high: %s", rt.Agent().Thinking())
	}
	submit(m, "/thinking")
	if rt.Agent().Thinking() != contract.ThinkingMinimal {
		t.Errorf("/thinking cycles: %s", rt.Agent().Thinking())
	}
	submit(m, "/thinking max")
	if rt.Agent().Thinking() != contract.ThinkingHigh || !strings.Contains(m.status, "not supported") {
		t.Errorf("/thinking max: %s, %q", rt.Agent().Thinking(), m.status)
	}
	submit(m, "/thinking lots")
	if !strings.HasPrefix(m.status, "thinking levels:") {
		t.Errorf("bad level: %q", m.status)
	}

	// Retries and compaction show in the pill while the agent works.
	m.running = true
	m.apply(&contract.ProviderRetry{Attempt: 2, DelayMs: 1500, Error: contract.ProviderError{Message: "rate limited"}})
	if label, _ := m.pill(); label != "RETRY" || !strings.Contains(m.status, "retry 2 in 1.5s: rate limited") {
		t.Errorf("retry: %s %q", label, m.status)
	}
	m.apply(&contract.CompactionStart{Reason: string(contract.CompactThreshold), TokensBefore: 150000})
	if label, _ := m.pill(); label != "COMPACT" {
		t.Errorf("compaction pill %s", label)
	}
	m.apply(&contract.CompactionEnd{TokensAfter: 20000})
	if label, _ := m.pill(); label != "WORKING" || m.status != "compacted to 20.0k tokens" {
		t.Errorf("after compaction: %s %q", label, m.status)
	}
	m.running = false
}

func TestAgoAndShortID(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{10 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 50 * time.Hour: "2d ago"} {
		if got := ago(now, now.Add(-d)); got != want {
			t.Errorf("ago(%s) = %q, want %q", d, got, want)
		}
	}
	if shortID("abc") != "abc" || shortID("0123456789") != "01234567" {
		t.Error("shortID")
	}
	if plural(2, "match") != "2 matches" || plural(1, "match") != "1 match" {
		t.Error("plural")
	}
}

func TestTabCompletesWithoutRunning(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	before := rt.Agent().Thinking()
	typeText(m, "/thi")
	m.Update(press("tab"))
	if m.editor.value() != "/thinking " || rt.Agent().Thinking() != before {
		t.Errorf("tab ran or did not complete: %q, thinking %s", m.editor.value(), rt.Agent().Thinking())
	}
	typeText(m, "high")
	m.Update(press("enter"))
	if rt.Agent().Thinking() != contract.ThinkingHigh {
		t.Errorf("enter after completing: %s", rt.Agent().Thinking())
	}
	// The picker's filter shows its whole placeholder.
	submit(m, "/model")
	if !strings.Contains(plain(m.picker.view()), "type to filter") {
		t.Errorf("filter placeholder cut:\n%s", plain(m.picker.view())[:200])
	}
}

// TestStartWithTheSessionPicker: larp --resume without a session ID opens the /resume list at
// start; choosing one resumes it. With no earlier session it says so and the new one stays.
func TestStartWithTheSessionPicker(t *testing.T) {
	defer verifyNoLeaks(t)
	rt := newRuntime(t, larptest.NewMockProvider(larptest.Turn().Text("earlier answer").Build()), "")

	empty := newTUIModel(context.Background(), rt, nil)
	empty.pickSession = true
	empty.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	empty.Init()
	if empty.picker != nil || empty.status != "no earlier sessions in this directory yet" {
		t.Errorf("no sessions: picker %v, status %q", empty.picker != nil, empty.status)
	}

	submit(empty, "earlier question")
	drainRun(t, empty)
	earlier := rt.Session().Header().ID
	submit(empty, "/new")
	empty.close()

	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.pickSession = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Init()
	if m.picker == nil || m.picker.kind != pickSession || len(m.picker.all) != 1 || m.picker.all[0].value != earlier {
		t.Fatalf("picker at start: %+v", m.picker)
	}
	if view := plain(m.View().Content); !strings.Contains(view, "Resume a session") || !strings.Contains(view, "earlier question") {
		t.Errorf("view:\n%s", view)
	}
	m.Update(press("enter"))
	if rt.Session().Header().ID != earlier {
		t.Fatal("choosing the session did not resume it")
	}
	if view := plain(m.View().Content); !strings.Contains(view, "earlier answer") {
		t.Errorf("transcript after resuming:\n%s", view)
	}
}
