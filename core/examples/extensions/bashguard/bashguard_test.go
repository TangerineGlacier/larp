package bashguard_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/examples/extensions/bashguard"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func TestCheck(t *testing.T) {
	g := bashguard.New()
	blocked := []string{
		"rm -rf /", "rm -rf /*", "rm -rf ~", "rm -rf ~/", "rm -fr *", "rm -Rf ..", "rm -rf ../", "rm -r -f .",
		"rm -f -r ./", "rm --recursive /", "rm -rf $HOME", "sudo rm -rf / --no-preserve-root", "cd x && rm -rf .",
		"rm -rf build /", "git push --force", "git push -f origin main", "git push --force-with-lease",
		"git reset --hard HEAD~1", "git clean -fdx", "git clean -d -f", "mkfs.ext4 /dev/sdb1", "sudo mkfs -t ext4 /dev/sdb",
		"dd if=/dev/zero of=/dev/sda bs=1M", "cat x > /dev/sda", ":(){ :|:& };:", "chmod -R 777 /", "sudo reboot",
		"make && shutdown -h now",
	}
	allowed := []string{
		"rm -rf build", "rm -rf ./build", "rm file.txt", "rm -rf /tmp/x", "rm -rf ~/project/build", "rm -rf node_modules",
		"rm -f *.o", "git push", "git push origin main", "git reset --soft HEAD~1", "git clean -n", "grep -r mkfs docs/",
		"echo reboot later", "git log --grep=shutdown", "dd if=a of=b", "chmod -R 755 build", "chmod 777 /tmp/x",
		"ls -rf /",
	}
	for _, c := range blocked {
		if _, ok := g.Check(c); !ok {
			t.Errorf("not blocked: %q", c)
		}
	}
	for _, c := range allowed {
		if r, ok := g.Check(c); ok {
			t.Errorf("blocked %q (%s)", c, r.Reason)
		}
	}
	custom := &bashguard.Guard{Rules: []bashguard.Rule{{Pattern: regexp.MustCompile(`curl`), Reason: "no network"}}}
	if _, ok := custom.Check("rm -rf /"); ok {
		t.Error("custom rules did not replace the defaults")
	}
	if r, ok := custom.Check("curl x"); !ok || r.Reason != "no network" {
		t.Error("custom rule not applied")
	}
}

// fakeBash records the commands it would run.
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

func TestGuardInAgent(t *testing.T) {
	var ran []string
	reg, _ := tool.NewRegistry(fakeBash(&ran))
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"rm -rf ~"}`).ToolCall("bash", `{"command":"go test ./..."}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	a, err := agent.New(agent.Options{Provider: m, Tools: reg, Extensions: []contract.Extension{bashguard.New()}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "clean up")
	if res := r.Wait(); res.Reason != contract.EndCompleted {
		t.Fatal(res.Reason)
	}
	if strings.Join(ran, ";") != "go test ./..." {
		t.Errorf("ran %q", ran)
	}
	tr := a.Messages()[2].(*contract.ToolResultMessage)
	if !tr.IsError || !strings.Contains(tr.Content.Text(), "Blocked by bashguard") || !strings.Contains(tr.Content.Text(), "home") {
		t.Errorf("result %q", tr.Content.Text())
	}
}

func TestGuardOnlyWatchesItsTool(t *testing.T) {
	var ran []string
	reg, _ := tool.NewRegistry(fakeBash(&ran))
	g := &bashguard.Guard{Tool: "sh"}
	m := larptest.NewMockProvider(larptest.Turn().ToolCall("bash", `{"command":"rm -rf /"}`).Build(), larptest.Turn().Text("x").Build())
	a, _ := agent.New(agent.Options{Provider: m, Tools: reg, Extensions: []contract.Extension{g}})
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "go")
	r.Wait()
	if len(ran) != 1 {
		t.Error("guard for another tool name blocked bash")
	}
	if g.Name() != "bashguard" {
		t.Error(g.Name())
	}
}
