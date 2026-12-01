package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// recordingApprover answers every question with choice and keeps the questions.
type recordingApprover struct {
	choice contract.ApprovalChoice
	mu     sync.Mutex
	asked  []contract.ApprovalRequest
}

func (r *recordingApprover) Approve(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, req)
	return contract.ApprovalResponse{Choice: r.choice}, nil
}

func (r *recordingApprover) questions() []contract.ApprovalRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]contract.ApprovalRequest(nil), r.asked...)
}

// TestProjectMCPServersAskTheAgentsApprover checks that a project's MCP servers are put to the
// approver the TUI attaches after Open (agent.SetApprover), not skipped because Open had none
// (CORE-120). Print mode without --approve-tty (not interactive) still asks no one.
func TestProjectMCPServersAskTheAgentsApprover(t *testing.T) {
	for _, tc := range []struct {
		name        string
		interactive bool
		want        int
	}{
		{"interactive", true, 1},
		{"print mode", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd := t.TempDir()
			if err := os.MkdirAll(filepath.Join(cwd, ".larp"), 0o755); err != nil {
				t.Fatal(err)
			}
			cfg := `{"mcpServers": {"proj": {"command": "larp-test-no-such-mcp-server"}}}`
			if err := os.WriteFile(filepath.Join(cwd, ".larp", "mcp.json"), []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
			p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
			rt := open(t, Config{Provider: p, CWD: cwd, NoSession: true, Interactive: tc.interactive})
			rec := &recordingApprover{choice: contract.Deny}
			rt.Agent().SetApprover(rec) // after Open, as the TUI does

			r, err := rt.Agent().PromptText(context.Background(), "hello")
			if err != nil {
				t.Fatal(err)
			}
			r.Wait()
			got := rec.questions()
			if len(got) != tc.want {
				t.Fatalf("asked %d questions, want %d: %+v", len(got), tc.want, got)
			}
			if tc.want > 0 && got[0].ToolName != "mcp" {
				t.Errorf("asked about %q, want the project's MCP servers", got[0].ToolName)
			}
		})
	}
}

// TestAgentApproverWithoutOne checks that a question with no approver attached is an error, which
// the MCP client turns into "not started".
func TestAgentApproverWithoutOne(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	rt := open(t, Config{Provider: p, NoSession: true, Interactive: true})
	if _, err := (agentApprover{rt}).Approve(context.Background(), contract.ApprovalRequest{}); err == nil {
		t.Error("no error without an approver")
	}
}
