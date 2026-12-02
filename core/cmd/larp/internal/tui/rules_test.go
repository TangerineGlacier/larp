package tui

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
)

func TestAlwaysScopes(t *testing.T) {
	repo, elsewhere := filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "abs", "x") // absolute on every OS
	pathArgs := func(p string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"path": p})
		return b
	}
	rules := func(req contract.ApprovalRequest) []string {
		var out []string
		for _, s := range alwaysScopes(req, repo) {
			out = append(out, s.rule)
		}
		return out
	}
	for _, c := range []struct {
		req  contract.ApprovalRequest
		want []string
	}{
		{contract.ApprovalRequest{ToolName: "bash", Rule: "bash(go test ./pkg -run X)"}, []string{"bash(go test ./pkg -run X)", "bash(go test)", "bash"}},
		{contract.ApprovalRequest{ToolName: "bash", Rule: "bash(touch a.txt)"}, []string{"bash(touch a.txt)", "bash(touch)", "bash"}},
		{contract.ApprovalRequest{ToolName: "bash", Rule: "bash(make)"}, []string{"bash(make)", "bash"}},
		{contract.ApprovalRequest{ToolName: "bash", Rule: "bash(npm run build); bash(git add -A)"}, []string{"bash(npm run build); bash(git add -A)", "bash(npm run); bash(git add)", "bash"}},
		{contract.ApprovalRequest{ToolName: "edit", Rule: "edit", Args: pathArgs("docs/a.md")}, []string{"edit(" + filepath.Join(repo, "docs") + ")", "edit"}},
		{contract.ApprovalRequest{ToolName: "write", Rule: "write", Args: pathArgs(filepath.Join(elsewhere, "y.txt"))}, []string{"write(" + elsewhere + ")", "write"}},
		{contract.ApprovalRequest{ToolName: "mcp__x", Rule: "mcp__x"}, []string{"mcp__x"}},
		{contract.ApprovalRequest{ToolName: "bash"}, nil},
	} {
		if got := rules(c.req); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: %q, want %q", c.req.ToolName, c.req.Rule, got, c.want)
		}
	}
	for in, want := range map[string]string{"go test ./x": "go test", "git -C x": "git", "npm run build": "npm run", "ls": "ls", "python3 script.py": "python3", "kubectl get pods": "kubectl get"} {
		if got := strings.Join(commandPrefix(strings.Fields(in)), " "); got != want {
			t.Errorf("commandPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAlwaysAllowAPrefixSaveAndRemove(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"go test ./pkg -run X > out.txt"}`).Build(),
		larptest.Turn().ToolCall("bash", `{"command":"go test ./other > out2.txt"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
	f := newFeeder(t, m)
	var asked []string
	submit(m, "test")
	f.pump(t, m, func(m *tuiModel) {
		asked = append(asked, m.dialogs[0].req.Rule)
		m.Update(press("a"))
		view := plain(m.View().Content)
		if !strings.Contains(view, "Always allow:") || !strings.Contains(view, "commands starting with go test …") || !strings.Contains(view, "remember it in settings.json") {
			t.Errorf("scope chooser:\n%s", view)
		}
		m.Update(press("down")) // commands starting with "go test"
		m.Update(press("s"))    // remembered for every session
		m.Update(press("enter"))
	})
	if len(asked) != 1 {
		t.Fatalf("asked %q; the second go test should be covered", asked)
	}
	st, err := settings.Load(rt.Home())
	if err != nil || !slices.Equal(st.PermissionConfig().Allow, []string{"bash(go test)"}) || !slices.Equal(rt.AllowRules(), []string{"bash(go test)"}) {
		t.Fatalf("saved %v (%v), in force %v", st.PermissionConfig().Allow, err, rt.AllowRules())
	}

	// /approvals lists it with the session's grant; enter, then y, removes it.
	submit(m, "/approvals")
	if m.picker == nil || m.picker.kind != pickRule || len(m.picker.all) != 1 || m.picker.all[0].label != "bash(go test)" {
		t.Fatalf("/approvals: %+v", m.picker)
	}
	m.Update(press("enter"))
	if m.confirm == nil {
		t.Fatal("no question before removing")
	}
	m.Update(press("y"))
	st, _ = settings.Load(rt.Home())
	if len(st.PermissionConfig().Allow) != 0 || len(rt.AllowRules()) != 0 || !strings.Contains(plain(m.transcript(110)), "Removed bash(go test)") {
		t.Errorf("after removing: saved %v, in force %v", st.PermissionConfig().Allow, rt.AllowRules())
	}
}

func TestAlwaysAllowWritesInADirectory(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"docs/a.md","content":"a"}`).Build(),
		larptest.Turn().ToolCall("write", `{"path":"docs/deep/b.md","content":"b"}`).Build(),
		larptest.Turn().ToolCall("write", `{"path":"src/c.go","content":"c"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	rt := newRuntime(t, p, permission.ModeAsk)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
	f := newFeeder(t, m)
	var asked []string
	submit(m, "write")
	f.pump(t, m, func(m *tuiModel) {
		var a struct{ Path string }
		_ = json.Unmarshal(m.dialogs[0].req.Args, &a)
		asked = append(asked, a.Path)
		if a.Path == "docs/a.md" {
			m.Update(press("a"))
			if !strings.Contains(plain(m.View().Content), "writes in ") {
				t.Errorf("no directory scope:\n%s", plain(m.View().Content))
			}
			m.Update(press("enter")) // writes in docs, for this session
			return
		}
		m.Update(press("y"))
	})
	if !slices.Equal(asked, []string{"docs/a.md", "src/c.go"}) {
		t.Errorf("asked about %q; docs/deep/b.md is under the granted directory", asked)
	}
	want := "write(" + filepath.Join(rt.Env().CWD(), "docs") + ")"
	if got := rt.SessionGrants(); !slices.Equal(got, []string{want}) {
		t.Errorf("session grants %q, want %q", got, want)
	}
	if len(rt.AllowRules()) != 0 {
		t.Error("a rule not asked to be remembered was saved")
	}
}
