package compaction_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
)

// Digest replaces older messages with a deterministic summary and keeps the recent ones.
// The agent does this itself (agent.Options.Compaction); calling it directly shows the
// result.
func ExampleDigest() {
	var msgs contract.Messages
	for i := range 6 {
		msgs = append(msgs, &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{
			Text: fmt.Sprintf("request %d: %s", i, strings.Repeat("x", 4000)),
		}}})
	}
	d := &compaction.Digest{KeepRecentTokens: 1500}
	res, _ := d.Compact(context.Background(), contract.CompactionInput{Messages: msgs})
	summary := res.Summary.Content.Text()
	fmt.Println("kept from message", res.KeepFromIndex)
	fmt.Println(strings.SplitN(summary, "\n", 2)[0])
	// Output:
	// kept from message 4
	// [Earlier conversation compacted: 4 messages were replaced by this summary to save context. The full history is still in the session file.]
}
