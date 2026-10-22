# L.A.R.P. contracts

The teammate-facing surface of the core engine is the Go package
`github.com/sreevatsansridhar/larp/core/contract` (module path pending confirmation, see DECISIONS D-002). This page
explains each contract and who implements which side. Go doc comments in the package are the source of truth for
field-level details. Changes follow the policy in [`SPRINT_PLAN.md` §4](SPRINT_PLAN.md) and are logged in
[`CONTRACTS_CHANGELOG.md`](../CONTRACTS_CHANGELOG.md).

**Compatibility rule for consumers:** ignore unknown JSON fields and unknown event/entry types. Additive changes
(new optional fields, new event types) are minor version bumps and will appear without notice beyond the changelog.

| Contract | Defined in | Implemented by | Consumed by |
|---|---|---|---|
| Messages and content blocks | `message.go` | core | everyone |
| `Provider` and stream events | `provider.go` | model selector | core |
| Provider registry | `provider.go` | model selector (registers) | binaries, RPC `set_model` |
| Event stream | `event.go` (+ [events.md](events.md)) | core | TUI, web UI, benchmarks, extensions |

## Messages

A conversation is a `contract.Messages` slice of three concrete types:

| Type | JSON `role` | Content blocks allowed |
|---|---|---|
| `*UserMessage` | `user` | `text`, `image` |
| `*AssistantMessage` | `assistant` | `text`, `thinking`, `tool_call` |
| `*ToolResultMessage` | `tool_result` | `text`, `image` |

`Block` and `Message` are **sealed** interfaces. Only the `contract` package can add variants, so a type switch over
them is exhaustive. Decoding checks the allowed block kinds per role. Use `UnmarshalMessage`/`UnmarshalBlock` for
single values. `Messages` and `Blocks` decode themselves inside larger structs.

Every block and message has an optional `Cache *CacheHint` (`"cacheHint"` in JSON). **Core never reads it.** It travels
from whoever sets it (the caching workstream's `TransformContext` hook) to the provider unchanged.

JSON shapes are pinned by golden fixtures in `core/contract/testdata/messages/`. Example:

```json
{"role":"assistant","id":"m_03","timestamp":1792000001000,
 "content":[{"type":"text","text":"Let me look."},
            {"type":"tool_call","id":"tc_1","name":"read","args":{"path":"a.go"}}],
 "provider":"mock","model":"mock-1","stopReason":"tool_use",
 "usage":{"inputTokens":1200,"outputTokens":80,"cacheReadTokens":1000,"cacheWriteTokens":0}}
```

## Writing a provider

The engine depends only on this interface:

```go
type Provider interface {
    Info() contract.ModelInfo
    Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent
}
```

`Info` reports the model's context window, max output, image/thinking support and pricing. The engine uses
`ContextWindow` and `MaxOutputTokens` for compaction, and `Pricing` to compute cost when your usage events don't
include it.

`Stream` gets a `Request`:

- **`System`**: ordered prompt parts. Concatenate their `Text` in order. Map each part's `Cache` to your API's cache
  control if you support it.
- **`Messages`**: the conversation.
- **`Tools`**: JSON Schema per tool.
- **`MaxOutputTokens`** and **`Thinking`**: per-request settings.
- **`Metadata`**: passed through untouched.

Treat `req` as read-only.

### Stream rules

1. **Exactly one terminal event, then close.** Send `*StreamDone` on success or `*StreamError` on failure, then close
   the channel.
2. **Never panic, never return a nil channel.** Report failures as `*StreamError` with a `ProviderError`. Pick the
   `Code` carefully: `context_overflow` makes the engine compact the context and retry once.
3. **Retries are your job.** On a transient failure (rate limit, overload, network), retry with backoff yourself.
   Report each attempt as `*StreamRetry` so UIs can show it. Send the terminal event only after you give up.
4. **Honour `ctx`.** When it is cancelled, stop sending and close the channel. The engine stops reading immediately
   and drains the rest in the background, so a blocked send is released. Your goroutine must still exit.
5. **Indices.** `Index` is the position of the content block in the assistant message you are producing. Each block
   gets `*Stream…Delta` events (or `*StreamToolCallStart` + `*StreamToolCallArgsDelta`) and is closed by
   `*StreamBlockEnd`. Blocks may interleave. The engine builds the `AssistantMessage` itself, so you never construct
   one.
6. **Tool arguments** are streamed as raw JSON text fragments. The engine parses the concatenation at `BlockEnd`. If
   the result is not a JSON object, the call gets `ArgsError` and the model is told its arguments were invalid. You
   don't need to validate them.
7. **Usage.** Send `*StreamUsage` whenever you learn counts. Non-nil fields overwrite earlier values. Include `Cost`
   only if your API reports cost directly.

### Example event sequence (thinking, text, two tool calls)

```
StreamStart{}
StreamThinkingDelta{Index:0, Delta:"The test fails because"}
StreamThinkingDelta{Index:0, Delta:" Add() ignores b."}
StreamBlockEnd{Index:0, Signature:"EqQBCkY…"}        // signature replays the thinking block later
StreamTextDelta{Index:1, Delta:"Let me read both files."}
StreamBlockEnd{Index:1}
StreamToolCallStart{Index:2, ID:"toolu_01", Name:"read"}
StreamToolCallStart{Index:3, ID:"toolu_02", Name:"read"}    // parallel calls may interleave
StreamToolCallArgsDelta{Index:2, Delta:`{"path":"ma`}
StreamToolCallArgsDelta{Index:3, Delta:`{"path":"math_test.go"}`}
StreamToolCallArgsDelta{Index:2, Delta:`th.go"}`}
StreamBlockEnd{Index:2}
StreamBlockEnd{Index:3}
StreamUsage{Usage:{InputTokens:1834, OutputTokens:96, CacheReadTokens:1500}}
StreamDone{StopReason:"tool_use"}
// channel closed
```

The engine turns this into an `AssistantMessage` with content
`[thinking, text, tool_call(read math.go), tool_call(read math_test.go)]` and `stopReason: "tool_use"`.

### Registering providers for binaries

Go has no dynamic imports, so providers register themselves the way `database/sql` drivers do:

```go
package anthropic

func init() {
    contract.RegisterProvider("anthropic", func(model string) (contract.Provider, error) {
        return New(model, os.Getenv("ANTHROPIC_API_KEY"))
    })
}
```

A binary enables it with a blank import (`import _ ".../providers/anthropic"`), then calls
`contract.OpenProvider("anthropic", "claude-sonnet-5-5")`. The RPC `set_model` command resolves `provider/model`
through the same registry. Registering a name twice panics.

### Testing a provider

`larptest.MockProvider` (CORE-008) is the reference implementation of these rules. Its tests show the exact
behaviour the engine expects.
