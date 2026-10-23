package larptest_test

import (
	"context"
	"fmt"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

// MockProvider scripts the model, turn by turn, and records every request.
func ExampleNewMockProvider() {
	m := larptest.NewMockProvider(
		larptest.Turn().Text("Let me look.").ToolCall("ls", `{"path":"."}`).Usage(100, 10).Build(),
		larptest.Turn().Text("Done.").Build(),
	)
	for ev := range m.Stream(context.Background(), &contract.Request{}) {
		fmt.Println(ev.StreamEventType())
	}
	fmt.Println(len(m.Requests()))
	// Output:
	// start
	// text_delta
	// text_delta
	// block_end
	// tool_call_start
	// tool_call_args_delta
	// tool_call_args_delta
	// block_end
	// usage
	// done
	// 1
}
