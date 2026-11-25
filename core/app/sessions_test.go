package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func ask(t *testing.T, rt *Runtime, text string) {
	t.Helper()
	r, err := rt.Agent().PromptText(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
}

func users(rt *Runtime) []string {
	var out []string
	for _, m := range rt.Agent().Messages() {
		if u, ok := m.(*contract.UserMessage); ok {
			out = append(out, u.Content.Text())
		}
	}
	return out
}

func TestSessionSwitching(t *testing.T) {
	ctx := context.Background()
	p := larptest.NewMockProvider(
		larptest.Turn().Text("a1").Usage(100, 10).Build(),
		larptest.Turn().Text("a2").Usage(200, 20).Build(),
		larptest.Turn().Text("a3").Build(),
	)
	rt := open(t, Config{Provider: p}) // stored sessions (JSONL)
	ask(t, rt, "q1")
	ask(t, rt, "q2")
	first := rt.Session().Header().ID
	lastSeq := rt.Agent().LastSeq()

	if u := rt.SessionUsage(); u.InputTokens != 300 || u.OutputTokens != 30 {
		t.Errorf("SessionUsage = %+v", u)
	}
	if rt.SessionName() != "" {
		t.Error("new session has a name")
	}
	if err := rt.SetSessionName(ctx, "  demo "); err != nil {
		t.Fatal(err)
	}
	if rt.SessionName() != "demo" {
		t.Errorf("SessionName = %q", rt.SessionName())
	}

	// New: empty, on the same model, sequence numbers keep increasing.
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	if rt.Session().Header().ID == first || len(users(rt)) != 0 || rt.Agent().Provider() != p {
		t.Fatalf("after NewSession: %v", users(rt))
	}
	if rt.Agent().LastSeq() < lastSeq {
		t.Errorf("seq went back: %d < %d", rt.Agent().LastSeq(), lastSeq)
	}
	list, err := rt.Sessions(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("Sessions = %d, %v", len(list), err)
	}

	// Resume the first; resuming the current one is a no-op.
	if err := rt.ResumeSession(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got := users(rt); len(got) != 2 || rt.SessionName() != "demo" {
		t.Fatalf("resumed %v, name %q", got, rt.SessionName())
	}
	if err := rt.ResumeSession(ctx, first); err != nil {
		t.Errorf("resuming the current session: %v", err)
	}
	if err := rt.ResumeSession(ctx, "nosuchsession"); err == nil {
		t.Error("unknown session resumed")
	}

	// Fork before q2: q1 stays, q2 comes back to edit, the fork names its parent's file.
	points := rt.ForkPoints()
	if len(points) != 2 || points[1].Text != "q2" {
		t.Fatalf("ForkPoints = %+v", points)
	}
	text, err := rt.Fork(ctx, points[1].EntryID)
	if err != nil {
		t.Fatal(err)
	}
	if text != "q2" || rt.Session().Header().ID == first {
		t.Fatalf("Fork = %q in %s", text, rt.Session().Header().ID)
	}
	if got := users(rt); len(got) != 1 || got[0] != "q1" {
		t.Errorf("forked context %v", got)
	}
	if rt.Session().Header().ParentSession == "" {
		t.Error("fork does not name its parent")
	}
	ask(t, rt, "q2 again") // the forked session runs
	if _, err := rt.Fork(ctx, "nosuchentry"); err == nil {
		t.Error("fork at an unknown entry")
	}
	// A non-user entry cannot be forked from.
	path, _ := rt.Session().PathTo("")
	if _, err := rt.Fork(ctx, path[len(path)-1].Base().ID); err == nil || !strings.Contains(err.Error(), "not a user message") {
		t.Errorf("fork at an assistant message: %v", err)
	}
}

func TestResumeSessionWithUnknownModel(t *testing.T) {
	ctx := context.Background()
	p := larptest.NewMockProvider()
	rt := open(t, Config{Provider: p})
	first := rt.Session().Header().ID
	saySomething(t, rt) // an empty session would be discarded by NewSession
	// The session records a model on a provider this process cannot open.
	if _, err := rt.Session().Append(ctx, &contract.ModelChangeEntry{Provider: "gone", Model: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.ResumeSession(ctx, first); err != nil {
		t.Fatal(err)
	}
	if rt.Agent().Provider() != p || !strings.Contains(rt.Notice(), "could not be opened") {
		t.Errorf("provider %v, notice %q", rt.Agent().Provider().Info(), rt.Notice())
	}
}

func TestSessionCommandsRefusedWhileRunning(t *testing.T) {
	ctx := context.Background()
	p := larptest.NewMockProvider(larptest.Turn().Delay(200 * time.Millisecond).Text("slow").Build())
	rt := open(t, Config{Provider: p, NoSession: true})
	r, err := rt.Agent().PromptText(ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.NewSession(ctx); !errors.Is(err, agent.ErrBusy) {
		t.Errorf("NewSession while running: %v", err)
	}
	if err := rt.ResumeSession(ctx, "x"); !errors.Is(err, agent.ErrBusy) {
		t.Errorf("ResumeSession while running: %v", err)
	}
	if _, err := rt.Fork(ctx, "x"); !errors.Is(err, agent.ErrBusy) {
		t.Errorf("Fork while running: %v", err)
	}
	r.Wait()
	// In memory, sessions can still be listed and switched.
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := rt.Sessions(ctx); len(list) != 2 {
		t.Errorf("memory sessions %d", len(list))
	}
}

func TestEmptySessionsAreDiscarded(t *testing.T) {
	ctx := context.Background()
	home, cwd := t.TempDir(), t.TempDir()
	p := larptest.NewMockProvider()

	// A session with a message is kept; one opened and left without a word is not.
	rt := open(t, Config{Home: home, CWD: cwd, Provider: p})
	kept := rt.Session().Header().ID
	saySomething(t, rt)
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.NewSession(ctx); err != nil { // the first new one is left empty
		t.Fatal(err)
	}
	if list, _ := rt.Sessions(ctx); len(list) != 2 {
		t.Errorf("after two /new: %+v", list)
	}
	rt.Close()
	list, err := rt.Sessions(ctx)
	if err != nil || len(list) != 1 || list[0].ID != kept {
		t.Fatalf("after Close: %+v %v", list, err)
	}

	// A named session is kept even without messages. Session times have millisecond resolution:
	// the pause makes it newer than the kept one, so --continue below has one right answer.
	time.Sleep(2 * time.Millisecond)
	rt = open(t, Config{Home: home, CWD: cwd, Provider: p})
	if err := rt.SetSessionName(ctx, "plans"); err != nil {
		t.Fatal(err)
	}
	named := rt.Session().Header().ID
	rt.Close()
	if list, _ = rt.Sessions(ctx); len(list) != 2 {
		t.Errorf("named empty session discarded: %+v", list)
	}

	// --continue skips an empty session left by a crash (it was never closed).
	rt = open(t, Config{Home: home, CWD: cwd, Provider: p})
	_ = rt // left open: its empty file stays, as after a crash
	rt2 := open(t, Config{Home: home, CWD: cwd, Provider: p, Continue: true})
	if got := rt2.Session().Header().ID; got != named {
		t.Errorf("--continue opened %s, want the named session %s", got, named)
	}
}

// TestResumeByName: --resume and /resume take a session's name or an ID prefix, not only its ID.
func TestResumeByName(t *testing.T) {
	ctx := context.Background()
	home, cwd := t.TempDir(), t.TempDir()
	rt := open(t, Config{Home: home, CWD: cwd, Provider: larptest.NewMockProvider()})
	named := rt.Session().Header().ID
	saySomething(t, rt)
	if err := rt.SetSessionName(ctx, "my-feature"); err != nil {
		t.Fatal(err)
	}
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	other := rt.Session().Header().ID
	saySomething(t, rt)
	for _, ref := range []string{named, "my-feature", "MY-FEATURE", named[:8]} {
		if id, err := rt.FindSession(ctx, ref); err != nil || id != named {
			t.Errorf("FindSession(%q) = %q, %v; want %q", ref, id, err, named)
		}
	}
	if id, err := rt.FindSession(ctx, other); err != nil || id != other {
		t.Errorf("FindSession(other) = %q, %v", id, err)
	}
	if _, err := rt.FindSession(ctx, "nope"); err == nil {
		t.Error("FindSession(nope) found a session")
	}
	rt.Close()

	// larp --resume <name>
	rt2 := open(t, Config{Home: home, CWD: cwd, Provider: larptest.NewMockProvider(), Resume: "my-feature"})
	if got := rt2.Session().Header().ID; got != named {
		t.Errorf("Resume by name opened %q, want %q", got, named)
	}
}
