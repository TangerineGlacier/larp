package subagent_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/subagent"
)

// The integration tests run real children (headless.RunTask) under the real permission layer, with
// scripted models: the parent's call of the subagent tool, the child's calls, and the person's
// answers.

type person struct {
	mu     sync.Mutex
	asked  []contract.ApprovalRequest
	choice contract.ApprovalChoice
}

func (p *person) Approve(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, req)
	return contract.ApprovalResponse{Choice: p.choice}, nil
}

func (p *person) titles() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, r := range p.asked {
		out = append(out, r.Title)
	}
	return out
}

// world is a parent agent with the permission layer and the subagent tool, children on a scripted
// model, and a person.
type world struct {
	*harness
	layer  *permission.Layer
	person *person
	child  *larptest.MockProvider
	store  contract.SessionStore
}

func newWorld(t *testing.T, mode permission.Mode, childTurns []larptest.TurnScript, parentArgs string) *world {
	t.Helper()
	w := &world{person: &person{choice: contract.AllowOnce}, store: session.NewMemory(session.Options{})}
	var err error
	if w.layer, err = permission.New(permission.Options{Config: permission.Config{Mode: mode}}); err != nil {
		t.Fatal(err)
	}
	w.child = larptest.NewMockProvider(childTurns...)
	opts := subagent.Options{
		Run:      headless.RunTask,
		Provider: func() contract.Provider { return w.child },
		Inherit: func(p subagent.Parent) []contract.Extension {
			return []contract.Extension{w.layer.ForChild(p.CustomEntries(permission.GrantEntryType), permission.UserMessages(p.Messages))}
		},
		NewSession: func(ctx context.Context, cwd, name string) (contract.Session, error) {
			s, err := w.store.Create(ctx, contract.CreateOptions{CWD: cwd, ParentSession: "the-parent"})
			if err != nil {
				return nil, err
			}
			_, err = s.Append(ctx, &contract.SessionInfoEntry{Name: name})
			return s, err
		},
	}
	w.harness = newHarness(t, setup{opts: opts, approver: w.person, extensions: []contract.Extension{w.layer}}, call(parentArgs))
	return w
}

func writeTurn(path string) larptest.TurnScript {
	return larptest.Turn().ToolCall("write", `{"path":"`+path+`","content":"hi\n"}`).Build()
}

func (w *world) exists(name string) bool {
	_, err := os.Stat(filepath.Join(w.dir, name))
	return err == nil
}

func TestAChildThatWritesAsksThePersonThroughTheParentsLayer(t *testing.T) {
	w := newWorld(t, permission.ModeAsk, []larptest.TurnScript{writeTurn("a.txt"), larptest.Turn().Text("wrote a.txt").Build()},
		`{"agent":"worker","task":"write a.txt"}`)
	agentFile(t, filepath.Join(w.home, "agents"), "worker", "name: worker\ndescription: Does the work", "Work.")
	text, isErr := w.run()
	if isErr || !strings.Contains(text, "wrote a.txt") {
		t.Fatalf("%q %v", text, isErr)
	}
	// One question, from the child's write, marked with whose it is; the subagent call itself did
	// not ask.
	if got := w.person.titles(); len(got) != 1 || got[0] != "Subagent worker: Allow the write tool?" {
		t.Fatalf("questions %q", got)
	}
	if !w.exists("a.txt") {
		t.Error("the allowed write did not happen")
	}
	// The child's session holds its conversation and names the parent; it is linked from the
	// parent's.
	kids := w.children()
	if len(kids) != 1 || kids[0].Session == "" || kids[0].ToolCalls != 1 {
		t.Fatalf("entries %+v", kids)
	}
	cs, err := w.store.Open(context.Background(), kids[0].Session)
	if err != nil {
		t.Fatal(err)
	}
	if cs.Header().ParentSession != "the-parent" {
		t.Errorf("parent session %q", cs.Header().ParentSession)
	}
	msgs, _, _ := cs.BuildContext()
	if len(msgs) < 3 {
		t.Errorf("the child's session holds %d messages", len(msgs))
	}
}

func TestADeniedWriteIsReportedBackNotDone(t *testing.T) {
	w := newWorld(t, permission.ModeAsk, []larptest.TurnScript{writeTurn("a.txt"), larptest.Turn().Text("the write was declined").Build()},
		`{"agent":"worker","task":"write a.txt"}`)
	w.person.choice = contract.Deny
	agentFile(t, filepath.Join(w.home, "agents"), "worker", "name: worker\ndescription: Does the work", "Work.")
	text, isErr := w.run()
	if isErr || !strings.Contains(text, "declined") {
		t.Fatalf("%q %v", text, isErr)
	}
	if w.exists("a.txt") {
		t.Error("a denied write happened")
	}
}

func TestTheParentsModeAppliesToChildren(t *testing.T) {
	// Off mode: nothing is asked.
	w := newWorld(t, permission.ModeOff, []larptest.TurnScript{writeTurn("a.txt"), larptest.Turn().Text("done").Build()},
		`{"agent":"worker","task":"write a.txt"}`)
	agentFile(t, filepath.Join(w.home, "agents"), "worker", "name: worker\ndescription: Does the work", "Work.")
	w.run()
	if got := w.person.titles(); len(got) != 0 || !w.exists("a.txt") {
		t.Errorf("off mode: questions %q, written %v", got, w.exists("a.txt"))
	}
}

func TestAChildCannotDoWhatItsAgentHasNoToolFor(t *testing.T) {
	// The scout is read-only: its attempt to write finds no such tool, and no question is asked.
	w := newWorld(t, permission.ModeAsk, []larptest.TurnScript{writeTurn("a.txt"), larptest.Turn().Text("I could not write").Build()},
		`{"task":"write a.txt"}`)
	text, isErr := w.run()
	if isErr || !strings.Contains(text, "I could not write") {
		t.Fatalf("%q %v", text, isErr)
	}
	if got := w.person.titles(); len(got) != 0 {
		t.Errorf("questions %q", got)
	}
	if w.exists("a.txt") {
		t.Error("a read-only agent wrote a file")
	}
}

func TestHardDenyRulesBindChildren(t *testing.T) {
	// A destructive command is refused in every mode, in a child as in the parent.
	w := newWorld(t, permission.ModeOff, []larptest.TurnScript{
		larptest.Turn().ToolCall("bash", `{"command":"rm -rf /"}`).Build(),
		larptest.Turn().Text("it was blocked").Build(),
	}, `{"agent":"worker","task":"clean up"}`)
	agentFile(t, filepath.Join(w.home, "agents"), "worker", "name: worker\ndescription: Does the work\ntools: bash", "Work.")
	if text, isErr := w.run(); isErr || !strings.Contains(text, "it was blocked") {
		t.Fatalf("%q %v", text, isErr)
	}
	for _, m := range w.child.Requests()[1].Messages {
		if tr, ok := m.(*contract.ToolResultMessage); ok && !strings.Contains(tr.Content.Text(), "every permission mode") {
			t.Errorf("the child's bash was not blocked by the hard deny rules: %q", tr.Content.Text())
		}
	}
}

func TestChildrenCannotStartChildren(t *testing.T) {
	// A child that calls the subagent tool finds no such tool: one level only.
	w := newWorld(t, permission.ModeAsk, []larptest.TurnScript{
		larptest.Turn().ToolCall("subagent", `{"task":"again"}`).Build(),
		larptest.Turn().Text("could not delegate").Build(),
	}, `{"task":"delegate it"}`)
	text, isErr := w.run()
	if isErr || !strings.Contains(text, "could not delegate") || len(w.child.Requests()) != 2 {
		t.Fatalf("%q %v, %d requests", text, isErr, len(w.child.Requests()))
	}
	if len(w.children()) != 1 {
		t.Errorf("%d children recorded, want 1", len(w.children()))
	}
}
