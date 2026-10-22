package cachebreak

import (
	"context"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func TestMarksTheLastBlockOfAnyKind(t *testing.T) {
	b := &Breakpoints{Messages: true}
	blocks := []contract.Block{
		&contract.ImageBlock{MimeType: "image/png", Data: "AA=="},
		&contract.ThinkingBlock{Thinking: "t"},
		&contract.ToolCallBlock{ID: "c", Name: "x"},
	}
	msgs := []contract.Message{
		&contract.UserMessage{Content: contract.Blocks{blocks[0]}},
		&contract.AssistantMessage{Content: contract.Blocks{blocks[1]}},
		&contract.AssistantMessage{Content: contract.Blocks{blocks[2]}},
		&contract.ToolResultMessage{}, // no blocks: nothing to mark
	}
	for i, m := range msgs {
		req := &contract.Request{Messages: contract.Messages{m}}
		if _, err := b.transform(context.Background(), req, contract.TurnInfo{}); err != nil {
			t.Fatal(err)
		}
		if i < len(blocks) {
			var h *contract.CacheHint
			switch blk := blocks[i].(type) {
			case *contract.ImageBlock:
				h = blk.Cache
			case *contract.ThinkingBlock:
				h = blk.Cache
			case *contract.ToolCallBlock:
				h = blk.Cache
			}
			if h == nil || !h.Breakpoint {
				t.Errorf("block %d not marked", i)
			}
		}
	}
}
