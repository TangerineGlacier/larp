package app

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/subagent"
)

// toolsOfFirstRequest lists the tools the first request of a run declared.
func toolsOfFirstRequest(t *testing.T, p *larptest.MockProvider) []string {
	t.Helper()
	reqs := p.Requests()
	if len(reqs) == 0 {
		t.Fatal("no request")
	}
	var out []string
	for _, m := range reqs[0].Messages {
		if sm, ok := m.(*contract.SystemMessage); ok {
			for _, ts := range sm.ToolsAdded {
				out = append(out, ts.Name)
			}
		}
	}
	return out
}

func runAndGetSubagentResult(t *testing.T, rt *Runtime) string {
	t.Helper()
	r, err := rt.Agent().PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	for _, m := range rt.Agent().Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok && tr.ToolName == subagent.ToolName {
			return tr.Content.Text()
		}
	}
	t.Fatal("no subagent result")
	return ""
}

// The subagent tool is offered when the front end passes a task runner, children run on the
// parent's model and write sessions of their own that session lists leave out, and what they cost
// is part of the parent's session.
func TestSubagentEndToEnd(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("subagent", `{"task":"look around"}`).Usage(100, 10).Build(), // the parent
		larptest.Turn().Text("the child found X").Usage(200, 20).Build(),                      // the child
		larptest.Turn().Text("all done").Usage(300, 30).Build(),                               // the parent
		// After /new: the same again, on the new agent.
		larptest.Turn().ToolCall("subagent", `{"task":"again"}`).Build(),
		larptest.Turn().Text("still here").Build(),
		larptest.Turn().Text("ok").Build(),
	)
	rt := open(t, Config{Home: home, CWD: cwd, Provider: p, PermissionMode: "off", RunTask: headless.RunTask})
	if got := runAndGetSubagentResult(t, rt); !strings.Contains(got, "the child found X") {
		t.Fatalf("result %q", got)
	}
	tools := toolsOfFirstRequest(t, p)
	for _, want := range []string{"subagent", "bg_start", "bg_output", "bg_list", "bg_kill"} {
		if !slices.Contains(tools, want) {
			t.Errorf("tools %v lack %s", tools, want)
		}
	}

	// Two sessions in the store: the parent's, and the child's naming it. Only the parent is listed.
	ctx := context.Background()
	all, err := rt.store.List(ctx, contract.ListFilter{CWD: rt.env.CWD()})
	if err != nil || len(all) != 2 {
		t.Fatalf("store: %+v %v", all, err)
	}
	listed, err := rt.Sessions(ctx)
	if err != nil || len(listed) != 1 || listed[0].ID != rt.Session().Header().ID {
		t.Fatalf("listed %+v %v", listed, err)
	}
	var child contract.SessionSummary
	for _, s := range all {
		if s.ID != listed[0].ID {
			child = s
		}
	}
	if !subagent.IsChildSession(child.Name) || child.Name != "subagent: scout: look around" || child.ParentSession == "" {
		t.Errorf("child session %+v", child)
	}

	// The cost of the child is in the parent's totals.
	if u := rt.SessionUsage(); u.InputTokens != 600 || u.OutputTokens != 60 {
		t.Errorf("usage %+v, want the child's 200 and 20 included", u)
	}

	// /new gives the new agent its own tools, and the subagent tool still works in it.
	if err := rt.NewSession(ctx); err != nil {
		t.Fatal(err)
	}
	if got := runAndGetSubagentResult(t, rt); !strings.Contains(got, "still here") {
		t.Errorf("after /new: %q", got)
	}
}

func TestNoRunTaskMeansNoSubagentTool(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	rt := open(t, Config{Provider: p, PermissionMode: "off"})
	r, err := rt.Agent().PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	tools := toolsOfFirstRequest(t, p)
	if slices.Contains(tools, "subagent") || !slices.Contains(tools, "bg_start") {
		t.Errorf("tools %v", tools)
	}
}

// --continue never picks a subagent's session, even when it is the newest.
func TestContinueSkipsSubagentSessions(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("subagent", `{"task":"look"}`).Build(),
		larptest.Turn().Text("child report").Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := open(t, Config{Home: home, CWD: cwd, Provider: p, PermissionMode: "off", RunTask: headless.RunTask})
	runAndGetSubagentResult(t, rt)
	parent := rt.Session().Header().ID
	rt.Close()

	// Make the child's file the newest one.
	future := time.Now().Add(time.Hour)
	all, _ := rt.store.List(context.Background(), contract.ListFilter{CWD: rt.env.CWD()})
	for _, s := range all {
		if s.ID != parent {
			if err := os.Chtimes(s.Path, future, future); err != nil {
				t.Fatal(err)
			}
		}
	}
	rt2 := open(t, Config{Home: home, CWD: cwd, Provider: larptest.NewMockProvider(), Continue: true})
	if got := rt2.Session().Header().ID; got != parent {
		t.Errorf("--continue opened %s, want the parent %s", got, parent)
	}
}

// The permission layer asks for a background command as it does for bash, in the app as in its
// own tests.
func TestBackgroundStartAsksLikeBash(t *testing.T) {
	var asked []string
	ap := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		asked = append(asked, req.Title)
		return contract.ApprovalResponse{Choice: contract.Deny}, nil
	})
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bg_start", `{"command":"npm run dev"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := open(t, Config{Provider: p, PermissionMode: string(permission.ModeAsk), Approver: ap})
	r, err := rt.Agent().PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	if len(asked) != 1 || asked[0] != "Run a shell command in the background?" {
		t.Errorf("asked %q", asked)
	}
}
