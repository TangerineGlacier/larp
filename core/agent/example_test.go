package agent_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/examples/extensions/bashguard"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// The smallest complete use: a provider, a prompt, the final answer.
func ExampleNew() {
	provider := larptest.NewMockProvider(larptest.Turn().Text("Hello!").Build()) // a real provider in practice
	a, err := agent.New(agent.Options{Provider: provider})
	if err != nil {
		panic(err)
	}
	defer a.Close()
	run, _ := a.PromptText(context.Background(), "Say hello.")
	res := run.Wait()
	fmt.Println(res.Reason, res.FinalMessage.Content.Text())
	// Output: completed Hello!
}

// A UI renders a run from its events (see docs/events.md).
func ExampleRun_Events() {
	provider := larptest.NewMockProvider(larptest.Turn().Text("Hi there").Chunk(3).Build())
	a, _ := agent.New(agent.Options{Provider: provider})
	defer a.Close()
	run, _ := a.PromptText(context.Background(), "hi")
	for ev := range run.Events() {
		switch e := ev.(type) {
		case *contract.TextDelta:
			fmt.Printf("delta %q\n", e.Delta)
		case *contract.AgentEnd:
			fmt.Println("end:", e.Reason)
		}
	}
	// Output:
	// delta "Hi "
	// delta "the"
	// delta "re"
	// end: completed
}

// audit is the first extension in docs/extensions.md.
type audit struct{ log *slog.Logger }

func (audit) Name() string { return "audit" }

func (a audit) Setup(api contract.ExtensionAPI) error {
	api.AfterToolCall(func(ctx context.Context, call contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
		a.log.Info("tool ran", "tool", call.ToolName, "error", res.IsError)
		return nil, nil // nil: keep the result as it is
	})
	return nil
}

// Extensions are passed to the agent (docs/extensions.md).
func ExampleOptions_extensions() {
	echo := tool.New(contract.ToolSpec{Name: "bash", Description: "Pretend shell.", InputSchema: []byte(`{"type":"object"}`)},
		func(context.Context, struct{}, *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text("ran"), nil
		})
	reg, _ := tool.NewRegistry(echo)
	m := larptest.NewMockProvider(
		larptest.Turn().ToolCall("bash", `{"command":"rm -rf ~"}`).Build(),
		larptest.Turn().Text("done").Build(),
	)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	a, _ := agent.New(agent.Options{Provider: m, Tools: reg, Extensions: []contract.Extension{audit{logger}, bashguard.New()}})
	defer a.Close()
	r, _ := a.PromptText(context.Background(), "clean up")
	r.Wait()
	// a.Messages() holds the blocked result; m.Requests() holds what the provider received.
	result := a.Messages()[2].(*contract.ToolResultMessage)
	fmt.Println(result.IsError)
	// Output: true
}
