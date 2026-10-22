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
| `Tool`, `ToolRegistry`, `FileTracker` | `tool.go` | core (built-ins), extensions | core |
| `ExecEnv` | `execenv.go` | core (`execenv.Local`); later Docker/VM backends | tools |
| `Extension`, hooks | `extension.go` | extension authors (e.g. caching) | core |
| `Session`, `SessionStore`, entries | `session.go` | core (`session` package) | core, TUI/web UI via RPC |
| `Compactor` | `compaction.go` | core (defaults), anyone | core |
| `TaskOptions`, `TaskResult` | `headless.go` | core (`headless.RunTask`) | benchmarking |
| RPC lines, `AgentState` | `rpc.go` (+ [rpc.md](rpc.md)) | core (`rpc` package) | web UI |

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
   `*StreamBlockEnd`. Blocks may interleave. Every block must be closed before `*StreamDone`, except on
   `max_tokens`. The engine builds the `AssistantMessage` itself, so you never construct one. Breaking these rules
   ends the turn with a "provider protocol violation" error.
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

## Tools

```go
type Tool interface {
    Spec() contract.ToolSpec                                             // name, description, JSON Schema
    Concurrency(args json.RawMessage, tc *contract.ToolContext) contract.Concurrency
    Execute(ctx context.Context, args json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error)
}
```

- **Arguments.** `args` is already validated against `Spec().InputSchema` when `Execute` runs.
- **Errors.** Return an error, or set `IsError: true`, for failures. Both reach the model as an error result. A
  panic is recovered the same way.
- **Two audiences.** `Content` is what the model sees. `Details` is JSON for UIs (diffs, exit codes) and is never
  sent to the model.
- **System access.** Use only `tc.Env` (an `ExecEnv`) for files and processes. Report progress with `tc.Update`.
- **Concurrency.** Choose a mode per call:
  - `shared`: read-only.
  - `keyed`: serialized on the given keys, such as real file paths.
  - `exclusive`: runs alone. Use it when in doubt.
- **Overriding built-ins.** Register through `ToolRegistry`. `Replace` overrides a built-in in place, for example a
  sandboxed `bash`.

## ExecEnv

The execution backend. Every file read or write and every process launch made by a tool goes through it, so a Docker
or VM backend can be swapped in without touching tool code. Paths passed to it are absolute (from `ResolvePath`).
Errors wrap `io/fs` sentinels.

Requirements on any implementation:
- **Atomic writes.** `WriteFile{Atomic: true}` never leaves a partial file.
- **Process trees.** `Exec` kills the whole process tree when `ctx` is cancelled or `Timeout` expires.
- **Output chunks.** Chunks passed to `OnStdout`/`OnStderr` never split a UTF-8 sequence.
- **Missing files.** `Stat` returns `(nil, nil)` for a path that doesn't exist.

## Extensions

Extensions are compiled-in Go values passed to the agent. Go has no safe runtime plug-in loading.

```go
type Extension interface {
    Name() string
    Setup(api contract.ExtensionAPI) error
}
```

In `Setup` an extension can:
- add, replace or remove tools (`api.Tools()`)
- subscribe to events (`OnEvent`)
- register `BeforeToolCall` (block, or modify arguments), `AfterToolCall` (override the result) and
  `TransformContext` (rewrite the provider request) hooks
- contribute system-prompt parts (`SystemPrompt`)

**For the caching workstream:** `TransformContext` receives a deep copy of the whole `Request` (system parts,
messages, tools), so you can set `Cache` hints anywhere. Your changes reach the provider but never touch agent state
or the session file. Extension `TransformContext` hooks run first, in registration order, each on a fresh copy;
`agent.Options.TransformContext` (a single hook with the same signature) runs last.

Pass extensions in `agent.Options.Extensions` (or `TaskOptions.Extensions`, `rpc.Options.Extensions`). `Setup` runs
in order inside `agent.New`; an error fails `New`. A hook that errors or panics fails safe and emits an `error` event
with `source: "hook"` that names the extension: a failing `BeforeToolCall` blocks the call, a failing
`AfterToolCall` keeps the result, a failing `TransformContext` is skipped. Arguments changed with `ModifyArgs` are
validated against the tool's schema again; invalid ones block the call. Hooks receive the run's context, so they see
aborts. `AfterToolCall` hooks of parallel tool calls can run at the same time. See [extensions.md](extensions.md)
for a guide.

## Sessions

A session is one JSONL file. Line 1 is a `SessionHeader` (`"type":"session","version":1`), and every following line
is a `SessionEntry`:

| Entry `type` | Purpose |
|---|---|
| `message` | A conversation message |
| `model_change` | Switched provider/model |
| `compaction` | The in-context view was compacted from here on (history stays on disk) |
| `branch` | Continued from an earlier entry. The tree branches here. |
| `metadata` | Session property (`name`, labels) |
| `custom` | Extension data. Ignored by core. |

Entries link through `parentId` into a tree. The leaf is the last entry appended. Branching appends a `branch` entry
whose parent is the branch point. Forking copies the path to an entry into a new file. Entry types this version
doesn't know are preserved verbatim, so newer files survive older readers.

## Compaction

```go
type Compactor interface {
    Name() string
    Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error)
}
```

The engine calls the compactor when the context nears the model's window (or on overflow, or on request). The result
replaces `Messages[:KeepFromIndex]` with `Summary` **in the in-context view only**. `KeepFromIndex` must be in
`1..len(Messages)-1`; the engine moves it back if the kept part would start with a tool result. Returning `(nil, nil)`
skips compaction (the engine emits a non-fatal `compaction_skipped` error). An error, a panic or an unusable result
leaves the context unchanged. Configure it with `agent.Options.Compactor` and `agent.Options.Compaction` (nil means
`compaction.Digest` with `compaction.DefaultSettings`); `Agent.Compact` and the RPC `compact` command run it on
request. `compaction.Summary` asks the model instead and falls back to the digest; a compactor reports such a
fallback in `CompactionResult.Warning` and its model usage in `CompactionResult.Usage` (emitted as `usage` with
`purpose: "compaction"`).

## Headless API (benchmarking)

```go
res := headless.RunTask(ctx, contract.TaskOptions{
    Prompt: "make the tests pass", CWD: dir, Provider: p, MaxTurns: 30, Timeout: 10 * time.Minute,
})
// res.FinalMessage, res.Events, res.Usage, res.DurationMs, res.ToolCallCount, res.EndReason
```

`RunTask` never returns an error. Failures show up in `EndReason` (`completed`, `max_turns`, `aborted`, `error`,
`timeout`) and `Error`. `TaskResult` marshals to JSON and decodes back with its events intact.

The system prompt is built as in interactive use (base instructions, tool notes, the task repository's `AGENTS.md`
files, environment), except that the global `$LARP_HOME/AGENTS.md` is left out so results do not depend on the
machine. `SystemPrompt` replaces only the base instructions.

## RPC

See [rpc.md](rpc.md). Go clients decode server lines with `contract.UnmarshalRPCOutLine`.

## Type index

Every exported type in `contract`, by file. A test fails if a new exported type is not listed here (or elsewhere in
these docs).

| Type | File | Purpose |
|---|---|---|
| `CacheHint` | message.go | Opaque caching hint, carried through untouched |
| `Block`, `Blocks`, `BlockType` | message.go | Content block union, self-decoding slice, discriminator |
| `TextBlock`, `ImageBlock`, `ThinkingBlock`, `ToolCallBlock` | message.go | Content block variants |
| `Message`, `Messages`, `Role` | message.go | Message union, self-decoding slice, discriminator |
| `UserMessage`, `AssistantMessage`, `ToolResultMessage` | message.go | Message variants |
| `Origin` | message.go | Why a user message exists (prompt, steer, follow_up, compaction_summary, extension) |
| `StopReason` | message.go | Why an assistant message ended |
| `Usage`, `Cost` | message.go | Token usage and USD cost |
| `Provider`, `ProviderFactory` | provider.go | The model interface and its registry factory |
| `ModelInfo`, `ModelPricing` | provider.go | Model metadata and per-million-token prices |
| `Request`, `SystemPart`, `ToolSpec`, `ThinkingLevel` | provider.go | One provider call |
| `ProviderEvent` | provider.go | Stream event union |
| `StreamStart`, `StreamTextDelta`, `StreamThinkingDelta`, `StreamToolCallStart`, `StreamToolCallArgsDelta`, `StreamBlockEnd`, `StreamUsage`, `StreamRetry`, `StreamDone`, `StreamError` | provider.go | Stream event variants |
| `UsagePatch` | provider.go | Partial usage in `StreamUsage` |
| `ProviderError`, `ErrorCode` | provider.go | Provider failure and its classification |
| `Event`, `EventType`, `EventMeta` | event.go | Engine event union, discriminator, `seq`/`ts`/`runId` |
| `AgentStart` … `AgentEnd` | event.go | The 20 event variants (see [events.md](events.md)) |
| `EndReason`, `ErrorSource` | event.go | Why a run ended; where an error came from |
| `ToolResult`, `ToolUpdate`, `UpdateKind` | tool.go | Tool output, partial updates and their kinds |
| `Tool`, `ToolRegistry`, `ToolContext` | tool.go | The tool interface, registry, per-call context |
| `Concurrency`, `ConcurrencyMode` | tool.go | Tool-call scheduling requirement |
| `FileTracker`, `FileStatus` | tool.go | Stale-write protection |
| `ExecEnv`, `TempFile` | execenv.go | Execution backend and temp-file handle |
| `FileStat`, `FileType`, `DirEntry`, `WriteOptions` | execenv.go | Filesystem types |
| `ExecSpec`, `ExecOptions`, `ExecResult` | execenv.go | Running processes |
| `Extension`, `ExtensionAPI` | extension.go | Compiled-in extensions |
| `BeforeToolCallHook`, `BeforeDecision` | extension.go | Block or modify a tool call |
| `AfterToolCallHook`, `ResultOverride` | extension.go | Override a tool result |
| `TransformContextHook`, `TurnInfo` | extension.go | Rewrite a provider request |
| `PromptContributor`, `PromptContext` | extension.go | Contribute system-prompt parts |
| `ToolCallInfo` | extension.go | Tool call identity passed to hooks |
| `Compactor`, `CompactionInput`, `CompactionResult`, `CompactionReason` | compaction.go | Context compaction |
| `Session`, `SessionStore`, `SessionHeader`, `SessionSummary` | session.go | Sessions |
| `SessionEntry`, `EntryBase` | session.go | Entry union and shared fields |
| `MessageEntry`, `ModelChangeEntry`, `CompactionEntry`, `BranchEntry`, `MetadataEntry`, `CustomEntry`, `UnknownEntry` | session.go | Entry variants |
| `ModelRef`, `CreateOptions`, `ListFilter` | session.go | Session helpers |
| `TaskOptions`, `TaskResult` | headless.go | `headless.RunTask` input and output |
| `RPCCommand`, `RPCError`, `RPCReady`, `RPCResponse`, `RPCEventLine`, `RPCOutLine` | rpc.go | RPC protocol lines |
| `AgentState` | rpc.go | Agent snapshot (`get_state`) |
