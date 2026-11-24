package permissiongate_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/examples/extensions/permissiongate"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

// fakeBash records the commands it ran.
func fakeBash(ran *[]string) contract.Tool {
	type params struct {
		Command string `json:"command"`
	}
	spec := contract.ToolSpec{Name: "bash", Description: "Run a command.", InputSchema: []byte(
		`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)}
	return tool.New(spec, func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
		*ran = append(*ran, p.Command)
		return tool.Text("ok"), nil
	})
}

// run has the model call each command in one turn, with the given extension and approver, and
// returns what ran and the tool results.
func run(t *testing.T, g *permissiongate.Gate, ap contract.Approver, commands ...string) (ran []string, results []*contract.ToolResultMessage) {
	t.Helper()
	reg, err := tool.NewRegistry(fakeBash(&ran))
	if err != nil {
		t.Fatal(err)
	}
	turn := larptest.Turn()
	for _, c := range commands {
		turn = turn.ToolCall("bash", `{"command":"`+c+`"}`)
	}
	a, err := agent.New(agent.Options{
		Provider:   larptest.NewMockProvider(turn.Build(), larptest.Turn().Text("done").Build()),
		Tools:      reg,
		Extensions: []contract.Extension{g},
		Approver:   ap,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok {
			results = append(results, tr)
		}
	}
	return ran, results
}

func TestAsksAboutDangerousCommandsOnly(t *testing.T) {
	var asked []contract.ApprovalRequest
	yes := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		asked = append(asked, req)
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	ran, _ := run(t, permissiongate.New(), yes, "ls", "rm -rf build", "sudo make install", "chmod 777 x", "echo rm")
	if strings.Join(ran, ";") != "ls;rm -rf build;sudo make install;chmod 777 x;echo rm" {
		t.Errorf("ran %q", ran)
	}
	if len(asked) != 3 {
		t.Fatalf("asked %d times, want 3: %+v", len(asked), asked)
	}
	a := asked[0]
	if a.ToolName != "bash" || a.Title != "Dangerous command" || !strings.Contains(a.Message, "rm -rf build") ||
		!strings.Contains(a.Message, "recursive removal") || a.Tier != "high" {
		t.Errorf("%+v", a)
	}
	if offers := a.Offers(); len(offers) != 2 {
		t.Errorf("allow-always must not be offered without a rule: %v", offers)
	}
}

func TestDenyBlocksTheCall(t *testing.T) {
	no := contract.ApproverFunc(func(context.Context, contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		return contract.ApprovalResponse{Choice: contract.Deny, Message: "use a narrower path"}, nil
	})
	ran, results := run(t, permissiongate.New(), no, "rm -rf build", "ls")
	if strings.Join(ran, ";") != "ls" {
		t.Errorf("ran %q", ran)
	}
	if !results[0].IsError || !strings.Contains(results[0].Content.Text(), "use a narrower path") {
		t.Errorf("the model must be told why: %+v", results[0])
	}
}

func TestWithNoApproverTheCallIsRefused(t *testing.T) {
	// pi blocks in non-interactive mode itself; here the engine does it for every Ask.
	ran, results := run(t, permissiongate.New(), nil, "sudo reboot", "ls")
	if strings.Join(ran, ";") != "ls" || !results[0].IsError || !strings.Contains(results[0].Content.Text(), "no one can be asked") {
		t.Errorf("ran %q, results %+v", ran, results)
	}
}

func TestCustomPatternsAndTool(t *testing.T) {
	g := &permissiongate.Gate{Patterns: []permissiongate.Pattern{{Regexp: regexp.MustCompile(`curl`), Why: "uses the network"}}}
	ran, _ := run(t, g, nil, "rm -rf build", "curl x")
	if strings.Join(ran, ";") != "rm -rf build" {
		t.Errorf("custom patterns replace the defaults: ran %q", ran)
	}
	other := &permissiongate.Gate{Tool: "sh"}
	ran, _ = run(t, other, nil, "rm -rf build")
	if len(ran) != 1 {
		t.Error("a gate for another tool name stopped bash")
	}
	if g.Name() != "permissiongate" {
		t.Error(g.Name())
	}
}
