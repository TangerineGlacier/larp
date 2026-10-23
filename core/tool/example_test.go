package tool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

// A typed tool: arguments are validated against the schema, then decoded into P.
func ExampleNew() {
	type params struct {
		Text string `json:"text"`
	}
	shout := tool.New(contract.ToolSpec{
		Name:        "shout",
		Description: "Upper-case the text.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
	}, func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
		return tool.Text(strings.ToUpper(p.Text)), nil
	}).WithConcurrency(func(params, *contract.ToolContext) contract.Concurrency { return tool.Shared() })

	reg, _ := tool.NewRegistry(shout)
	t, _ := reg.Get("shout")
	res, _ := t.Execute(context.Background(), json.RawMessage(`{"text":"hello"}`), &contract.ToolContext{})
	fmt.Println(res.Content.Text())
	// Output: HELLO
}
