package permission_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

// recordingBash is a bash tool that records the commands it ran.
func recordingBash(ran *[]string) contract.Tool {
	type params struct {
		Command string `json:"command"`
	}
	spec := contract.ToolSpec{Name: "bash", Description: "Run a command.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)}
	return tool.New(spec, func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
		*ran = append(*ran, p.Command)
		return tool.Text("ran " + p.Command), nil
	})
}

func runAgent(t *testing.T, a *agent.Agent, prompt string) {
	t.Helper()
	r, err := a.PromptText(context.Background(), prompt)
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
}

func TestInAnAgentAllowAlwaysSurvivesResume(t *testing.T) {
	dir := t.TempDir()
	store := session.NewMemory(session.Options{})
	sess, err := store.Create(context.Background(), contract.CreateOptions{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	layer, err := permission.New(permission.Options{Config: permission.Config{Mode: permission.ModeAsk}})
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	reg, err := tool.NewRegistry(recordingBash(&ran))
	if err != nil {
		t.Fatal(err)
	}
	script := func() contract.Provider {
		return larptest.NewMockProvider(
			larptest.Turn().ToolCall("bash", `{"command":"make test"}`).ToolCall("bash", `{"command":"rm -rf ~"}`).Build(),
			larptest.Turn().Text("done").Build())
	}

	// First run: the user answers "allow always". The hard deny rule is not asked about at all.
	var asked []contract.ApprovalRequest
	approver := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		asked = append(asked, req)
		return contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: req.Rule}, nil
	})
	opts := agent.Options{Provider: script(), Tools: reg, Session: sess, CWD: dir, Extensions: []contract.Extension{layer}, Approver: approver}
	a, err := agent.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	runAgent(t, a, "go")
	a.Close()
	if len(asked) != 1 || asked[0].Rule != "bash(make test)" || len(ran) != 1 || ran[0] != "make test" {
		t.Fatalf("asked %d times (%+v), ran %q", len(asked), asked, ran)
	}
	var tr *contract.ToolResultMessage
	for _, m := range a.Messages() {
		if r, ok := m.(*contract.ToolResultMessage); ok && strings.Contains(r.Content.Text(), "Blocked") {
			tr = r
		}
	}
	if tr == nil || !tr.IsError || !strings.Contains(tr.Content.Text(), "home directory") {
		t.Errorf("the hard deny result: %+v", tr)
	}
	var grants int
	for _, e := range sess.Entries() {
		if c, ok := e.(*contract.CustomEntry); ok && c.CustomType == permission.GrantEntryType {
			grants++
		}
	}
	if grants != 1 {
		t.Fatalf("%d grant entries in the session", grants)
	}

	// Resume the session in a new agent with an approver that must not be called: the grant came back.
	ran = nil
	opts.Provider = script()
	opts.Approver = contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		t.Errorf("asked again after resume: %+v", req)
		return contract.ApprovalResponse{Choice: contract.Deny}, nil
	})
	b, err := agent.FromSession(context.Background(), sess, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	runAgent(t, b, "again")
	if len(ran) != 1 || ran[0] != "make test" {
		t.Errorf("ran %q after resume", ran)
	}

	// A different command still asks, with no approver at all: it is refused and the model is told.
	ran = nil
	var refused atomic.Bool
	opts.Provider = larptest.NewMockProvider(larptest.Turn().ToolCall("bash", `{"command":"make deploy"}`).Build(), larptest.Turn().Text("ok").Build())
	opts.Approver = nil
	c, err := agent.FromSession(context.Background(), sess, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	runAgent(t, c, "deploy")
	for _, m := range c.Messages() {
		if r, ok := m.(*contract.ToolResultMessage); ok && strings.Contains(r.Content.Text(), "no one can be asked") {
			refused.Store(true)
		}
	}
	if len(ran) != 0 || !refused.Load() {
		t.Errorf("ran %q, refused=%v", ran, refused.Load())
	}
}
