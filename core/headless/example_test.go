package headless_test

import (
	"context"
	"fmt"
	"os"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/headless"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

// A benchmark harness runs one task and reads the metrics.
func ExampleRunTask() {
	dir, _ := os.MkdirTemp("", "larp-example-*")
	defer os.RemoveAll(dir)
	provider := larptest.NewMockProvider( // a real provider in practice
		larptest.Turn().ToolCall("write", `{"path":"hello.txt","content":"hi\n"}`).Usage(120, 20).Build(),
		larptest.Turn().Text("Created hello.txt.").Usage(160, 8).Build(),
	)
	res := headless.RunTask(context.Background(), contract.TaskOptions{
		Prompt: "Create hello.txt", CWD: dir, Provider: provider, MaxTurns: 10,
	})
	fmt.Println(res.EndReason, res.ToolCallCount, res.Usage.InputTokens, res.FinalMessage.Content.Text())
	// Output: completed 1 280 Created hello.txt.
}
