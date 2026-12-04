# L.A.R.P. contracts

The teammate-facing surface of the core engine is the Go package
`github.com/code-larp/larp/core/contract`. This page
explains each contract and who implements which side. Go doc comments in the package are the source of truth for
field-level details. Changes follow the policy in [`SPRINT_PLAN.md` §4](internal/SPRINT_PLAN.md) and are logged in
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
| `TaskOptions`, `TaskResult`, `TaskRunner` | `headless.go` | core (`headless.RunTask`) | benchmarking, the subagent tool |
| RPC lines, `AgentState` | `rpc.go` (+ [rpc.md](rpc.md)) | core (`rpc` package) | web UI |

## Messages

The message and content-block JSON is **pi's** (contract 2.0, D-053). A conversation is a `contract.Messages` slice of
three concrete types:

| Type | JSON `role` | Content blocks allowed |
|---|---|---|
| `*UserMessage` | `user` | `text`, `image` (JSON `content` may also be a plain string) |
| `*AssistantMessage` | `assistant` | `text`, `thinking`, `toolCall` |
| `*ToolResultMessage` | `toolResult` | `text`, `image` |
| `*SystemMessage` | `system` | `text` (see [System prompt and tools](#system-prompt-and-tools)) |

**Pi's coding-agent roles** also live in the conversation and the session, but a provider never sees them: the engine
converts them to user messages (`contract.LLMMessages`, pi's `convertToLlm`) before building a request.

| Type | JSON `role` | What it is | Sent to the model as |
|---|---|---|---|
| `*CompactionSummaryMessage` | `compactionSummary` | `{summary, tokensBefore, timestamp}`: replaces the compacted messages | a user message: `CompactionSummaryPrefix` + summary + `CompactionSummarySuffix` |
| `*BranchSummaryMessage` | `branchSummary` | `{summary, fromId, timestamp}`: a branch the conversation came back from | a user message framed with `BranchSummaryPrefix`/`Suffix` |
| `*BashExecutionMessage` | `bashExecution` | a command the user ran: `{command, output, exitCode, cancelled, truncated, fullOutputPath, excludeFromContext, timestamp}` | a user message ``Ran `cmd` `` plus the output; omitted when `excludeFromContext` |
| `*CustomMessage` | `custom` | injected by an extension: `{customType, content, display, details, timestamp}` | a user message with its content |

Each has an optional larp `id`. The prefix and suffix wording is pi's.

`Block` and `Message` are **sealed** interfaces. Only the `contract` package can add variants, so a type switch over
them is exhaustive. Decoding checks the allowed block kinds per role. Use `UnmarshalMessage`/`UnmarshalBlock` for
single values. `Messages` and `Blocks` decode themselves inside larger structs.

**Field names.** JSON follows pi: `arguments`, `argumentsError`, `thinkingSignature`, `textSignature`,
`thoughtSignature`, `namespace`, `toolCallId`, `isError`, and usage as `input`, `output`, `cacheRead`, `cacheWrite`,
`cacheWrite1h`, `reasoning`, `totalTokens`, `cost{input, output, cacheRead, cacheWrite, total, totalFromProvider}`.
The Go field names kept their earlier spelling (`Args`, `ArgsError`, `Signature`, `InputTokens`, …), so the table in
[`CONTRACTS_CHANGELOG.md`](../CONTRACTS_CHANGELOG.md) maps old to new.

**Stop reasons** are pi's: `stop` (Go `StopEndTurn`), `toolUse` (`StopToolUse`), `length` (`StopMaxTokens`), `error`,
`aborted`, plus `pending` and `deferred`, which this engine only decodes.

**larp extras**, all optional and ignored by pi: message `id`, user-message `origin`, and `cacheHint` on messages and
blocks. **Core never reads `cacheHint`.** It travels from whoever sets it (the caching workstream's `TransformContext`
hook) to the provider unchanged. Messages read from pi have no `id`; the session layer assigns one.

**Always present.** An assistant message always has `api` and `usage` (with `cost`), because pi's readers require
them. A nil `Usage` or `Cost` is written as zeros and decodes back to nil.

JSON shapes are pinned by golden fixtures in `core/contract/testdata/messages/`; the `pi_*.json` ones are messages
taken from pi's own session fixtures. Example:

```json
{"role":"assistant","id":"m_03","timestamp":1792000001000,
 "content":[{"type":"text","text":"Let me look."},
            {"type":"toolCall","id":"tc_1","name":"read","arguments":{"path":"a.go"}}],
 "api":"mock","provider":"mock","model":"mock-1","stopReason":"toolUse",
 "usage":{"input":1200,"output":80,"cacheRead":1000,"cacheWrite":0,"totalTokens":2280,
          "cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}}}
```

## Writing a provider

The engine depends only on this interface:

```go
type Provider interface {
    Info() contract.ModelInfo
    Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent
}
```

`Info` reports the model's context window, max output, image/thinking support and pricing. Its JSON is pi's `Model`
(`id`, `name`, `api`, `provider`, `input`, `cost`, `reasoning`, `contextWindow`, `maxTokens`), so pi's catalog can be
embedded (CORE-082). Set `API` (pi's `api`, for example `anthropic-messages`): the engine copies it into every assistant
message, and a provider uses it to decide whether a thinking block from an earlier response can be replayed. The engine uses
`ContextWindow` and `MaxOutputTokens` for compaction, and `Pricing` to compute cost when your usage events don't
include it.

`Stream` gets a `Request`:

- **`Messages`**: the conversation, **including the system messages** that declare the system prompt and the tools.
  Read the prompt with `req.SystemPrompt()` and the tools with `req.Tools()`; see
  [System prompt and tools](#system-prompt-and-tools) for what to do with later system messages.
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
   `length` (`max_tokens` in the old vocabulary). The engine builds the `AssistantMessage` itself, so you never construct one. Breaking these rules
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
StreamDone{StopReason:"toolUse"}
// channel closed
```

The engine turns this into an `AssistantMessage` with content
`[thinking, text, toolCall(read math.go), toolCall(read math_test.go)]` and `stopReason: "toolUse"`.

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
`contract.OpenProvider("anthropic", "claude-sonnet-5-5")`. The RPC `set_model` command (`provider` and `modelId`)
resolves the model through the same registry. Registering a name twice panics.

### Testing a provider

`larptest.MockProvider` (CORE-008) is the reference implementation of these rules. Its tests show the exact
behaviour the engine expects.

## System prompt and tools

The system prompt and the tool set are **system messages in the transcript** (contract 2.0, D-054), as in pi:

- The **leading system message** declares the prompt as named `Sections` (conventionally `base`, `tools`,
  `agents:<path>`, `env`, `ext:<name>`) and the tools as `ToolsAdded`. `Content` (instruction text) is empty unless a
  caller sets it.
- When the prompt or the tools change, the engine **appends** one system message with the patch instead of rewriting
  the start of the request: a `Sections` entry replaces the section of that name (a `Remove` entry, JSON `null`,
  deletes it); `ToolsAdded` declares tools (a definition under an existing name replaces the earlier one);
  `ToolsRemoved` retires them. Nothing is appended when nothing changed, so **the earlier part of every request stays
  byte-identical** and a provider's prompt cache survives. The patch is written to the session, but it is not a message
  event.
- Replaying every system message in order gives what the model has now: `contract.CurrentSystemMessage(msgs)`,
  `contract.CurrentTools(msgs)`, `req.SystemPrompt()`, `req.Tools()`.

JSON follows pi's `SystemMessage`: `{"role":"system","content":…,"sections":{"name":"text"|null,…},"toolsAdded":[…],
"toolsRemoved":[{"name":…}],"timestamp":…}`. A tool is `{"name","description","parameters"}`. The `sections` object is
**ordered**; use `contract`'s codec, not a map. Larp extras: `sectionCacheHints` (name to `CacheHint`) and `cacheHint`
on the message, and `cacheHint` on a tool.

**Writing a provider.** Decide whether your API accepts system messages in the middle of a conversation:

- **It does** (or has a native way to add and remove tools): send the leading message's prompt and tools as your API's
  system prompt and tools, and carry each later system message at its position. `msg.UpdateText()` is a ready framing
  for the prompt part ("Updated system prompt section "env": …"). Anthropic, for example, takes `tool_addition` and
  `tool_removal` blocks.
- **It does not**: call `contract.CollapseSystemMessages(req.Messages)`. The replayed system message leads, and every
  later one is dropped, so you send one system prompt and one tool list. The cost is that any change to the prompt or
  tools invalidates the cached prefix.
- Either way, a provider whose API takes the prompt outside the message list can use
  `contract.WithoutInitialSystemMessage`, `req.SystemPrompt()` and `req.Tools()`.

**Cache hints.** A hint on a section (`Section.Cache`), on a tool (`ToolSpec.Cache`) or on the message asks for a
breakpoint after that item. The leading message is the stable prefix; patches come after it.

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
- write custom session entries (`AppendEntry`) and report decisions (`EmitDecision`, the `decision` event)
- register the decision layer's hooks: `PrepareRequest`, `FinishTurn`, `BeforeCompact`, `SessionEnd` (see
  [extensions.md](extensions.md))
- contribute system-prompt sections (`SystemPrompt`; names should start with `ext:`)

**For the caching workstream:** `TransformContext` receives a deep copy of the whole `Request` (messages, including the system
messages with their sections and tools), so you can set `Cache` hints anywhere. Your changes reach the provider but never touch agent state
or the session file. Extension `TransformContext` hooks run first, in registration order, each on a fresh copy;
`agent.Options.TransformContext` (a single hook with the same signature) runs last.

Pass extensions in `agent.Options.Extensions` (or `TaskOptions.Extensions`, `rpc.Options.Extensions`). `Setup` runs
in order inside `agent.New`; an error fails `New`. A hook that errors or panics fails safe and emits an `error` event
with `source: "hook"` that names the extension: a failing `BeforeToolCall` blocks the call, a failing
`AfterToolCall` keeps the result, a failing `TransformContext`, `PrepareRequest`, `FinishTurn` or `BeforeCompact` is skipped
(a failing `SessionEnd` is only logged). Arguments changed with `ModifyArgs` are
validated against the tool's schema again; invalid ones block the call. Hooks receive the run's context, so they see
aborts. `AfterToolCall` hooks of parallel tool calls can run at the same time. See [extensions.md](extensions.md)
for a guide.

## Sessions

A session is one JSONL file in **pi's session format, v3** (contract 2.0, D-053). Line 1 is a `SessionHeader`:
`{"type":"session","version":3,"id":…,"timestamp":"<ISO 8601>","cwd":…,"parentSession":…}`. Every later line is a
`SessionEntry` with `{type, id, parentId, timestamp}` (the timestamp is an ISO 8601 string in UTC; a number of
milliseconds is also read). Files of any other version, including pi's older v1 and v2 and larp's former v1, are refused
with an error; nothing converts them.

| Entry `type` | Purpose |
|---|---|
| `message` | A conversation message, or a system message (the declared prompt and tools, and later patches) |
| `model_change` | Switched model: `{provider, modelId}` |
| `thinking_level_change` | Changed the reasoning level: `{thinkingLevel}` |
| `usage` | Token usage that belongs to no message: `{kind, provider, model, usage, note?}` |
| `compaction` | The in-context view was compacted from here on (history stays on disk): `{summary, firstKeptEntryId, tokensBefore, details?, usage?, fromHook?, systemMessage?}` |
| `branch_summary` | A branch the conversation came back from: `{fromId, summary, details?, usage?, fromHook?}` |
| `custom` | Extension state, not in the context: `{customType, data?}` |
| `custom_message` | A message an extension injected, in the context: `{customType, content, details?, display}` |
| `context_edit` | Changes what the model sees of an earlier entry: `{targetId, replacement}` (`null` leaves it out) |
| `label` | Sets or clears a label on an entry: `{targetId, label}` |
| `session_info` | Session properties, such as `{name}` |
| `branch` | **larp only.** Continued from an earlier entry; the tree branches here. Pi ignores it. |

Larp extras on pi's entries are optional: `compaction.tokensAfter` and `compaction.compactor`, and a message's `id` and
`cacheHint`. A message read from pi has no `id`; the session gives it its entry's. Unknown entry types are preserved
verbatim, so newer files survive older readers (and pi's entries larp does not model are not lost).

Entries link through `parentId` into a tree. The leaf is the last entry appended. Branching appends a `branch` entry
whose parent is the branch point. Forking copies the path to an entry into a new file and sets the new header's
`parentSession` (the parent's file path).

**The in-context view.** `Session.Context` (a `SessionContext`: messages, model, thinking level; `BuildContext` is the
same without the level) follows the leaf path. Without a compaction it is every `message`,
`custom_message` and `branch_summary` entry, in order. With one it is, as in pi: the system message the compaction
entry snapshots (`systemMessage`, the prompt and tools replayed up to the compaction), then the summary, then the
messages from `firstKeptEntryId` on (the system messages in that range are dropped, because the snapshot holds them),
then everything after the compaction. `context_edit` entries are applied on top: the latest edit of an entry replaces
its content, or, with a `null` replacement, leaves the entry out; an edit never touches the compaction entry, and a
replacement the message's role cannot carry (an image in an assistant message) is ignored. An edit that removes or
rewrites an assistant message that has tool calls must do the same to their results, or the context is inconsistent.
The model is the later of the last `model_change` and the last assistant message on the path, and the thinking level
is the last `thinking_level_change` (`off` if none); an agent resumed from a session starts with both.

### Compatibility with pi, and known gaps

The pi-shaped goal (D-053) is that pi can open larp's sessions and larp can open pi's. What backs each direction:

- **larp reads pi's v3 files.** `core/session/testdata/pi/session_v3.jsonl` is a session shaped as pi writes one, and
  `TestLoadsPiShapedSession` checks the entries, the projected context (compaction snapshot, context edit, string
  content, custom and branch-summary messages, pi's messages getting their entry's id), the model, the thinking level
  and the listing. Appending to a pi session leaves pi's lines byte-for-byte as they were.
- **pi reads larp's files.** `scripts/pi-compat/check.mjs` opens a file with pi's own `SessionManager`, and
  `TestPiOpensLarpSessions` (build tag `picompat`) compares pi's reading of larp-written sessions, with every entry
  type and every larp extra, with larp's. CI runs it against the pinned pi commit (job `pi-compat`). **It has not been
  run yet** (it needs the CI job, or a local pi checkout: see `scripts/pi-compat/README.md`), so until it has, treat
  larp's extras (`id`, `origin`, `cacheHint`, `sectionCacheHints`, `compaction.tokensAfter`/`compactor`, the `branch`
  entry) as expected to be ignored by pi, not as verified.

Known gaps:

| Gap | Consequence |
|---|---|
| Pi v1 and v2 session files, and larp's former v1, are refused | Nothing converts them. Open them with a build of pi that migrates, then use the v3 file. |
| larp does not model every pi field: assistant `diagnostics`, `rawStopReason`, `endTurn`, `deferred`; tool-result `usage` and `nestedCalls`; model `baseUrl`, `headers`, `compat`, `thinkingLevelMap`, cost tiers | Read and ignored. larp only ever appends to a file, so pi's lines are never rewritten, but a message copied through larp (for example into a fork's in-memory context) loses them. |
| larp's `branch` entry and the larp extras above are unknown to pi | Pi should skip an unknown entry type and unknown fields; this is what `pi-compat` checks. |
| Compaction that keeps or drops individual messages (the decision-model plan, CORE-070) has no pi entry | It is stored as a pi `compaction` entry plus `context_edit` entries where that fits, so pi reconstructs an equivalent view; where it does not fit, pi may rebuild a different one. |
| A context edit of a compaction entry is ignored | Pi would drop the summary and the system snapshot for a `null` replacement. |
| Events (`message_update`) and the RPC event lines differ from pi's (D-055) | Pi's own RPC clients do not fully work against `larp-rpc`. |
| The `api` of an assistant message is set from the model (`ModelInfo.API`); a provider that leaves it empty makes pi treat the model as different when replaying thinking blocks | Set `API` in every provider. |

## Compaction

```go
type Compactor interface {
    Name() string
    Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error)
}
```

The engine calls the compactor when the context nears the model's window (or on overflow, or on request). The
compactor returns a **plan** (D-060): one `Disposition` per message of `CompactionInput.Messages` (the conversation,
not the system messages) and one summary per run:

| Disposition | Effect |
|---|---|
| `keep` | The message stays as it is. |
| `summarize` | The message goes into a summary. Each maximal run of `summarize` becomes **one** summary message at the place of the run's first message (`CompactionResult.Summaries`, in order). |
| `drop` | The message disappears. |

The plan changes the in-context view only; the session keeps the whole history. Before applying it the engine
**repairs** the plan, and only ever by keeping more (`compaction.Resolve`): a tool call and its results share one
disposition (the least destructive of them: keep, then summarize, then drop); the last message, with its tool call or
results, is kept; messages with `pinned: true` (a larp extra on user, assistant and tool-result messages) are kept; a
summary left by an earlier compaction can only be dropped with a leading summary that replaces it. When a repair
splits a summarized run, its summary stays with the first part and the rest is kept; when it joins runs, their
summaries are joined. A plan that cannot be repaired (the wrong length, an unknown disposition, the wrong number of
summaries, an empty summary, or nothing to change) is replaced by the digest compactor's plan, with a
`compaction_fallback` warning. Returning `(nil, nil)` skips compaction (a non-fatal `compaction_skipped` error). An
error, a panic or no usable plan leaves the context unchanged. `contract.PrefixPlan(n, keepFrom, summary)` builds the plan
of a compactor that summarizes the first messages and keeps the rest, which is what `compaction.Digest` and
`compaction.Summary` do.

**In the session** the plan is written as pi does: one `compaction` entry for the **leading cut** (the messages before the
first kept one, when they hold a summary), then a `context_edit` entry for every other message that is dropped
(`replacement: null`) or summarized (the first message of a run is replaced by the summary, the rest of the run is left
out). A `context_edit` with a `summary` (a larp extra; pi shows its `content` instead) projects as a compaction summary
message in the target's place, so a resume rebuilds exactly the context the agent had. Configure it with
`agent.Options.Compactor` and `agent.Options.Compaction` (nil means `compaction.Digest` with
`compaction.DefaultSettings`); `Agent.Compact` and the RPC `compact` command run it on request. `compaction.Summary` asks
the model instead and falls back to the digest; a compactor reports such a fallback in `CompactionResult.Warning` and its
model usage in `CompactionResult.Usage` (emitted as `usage` with `purpose: "compaction"`). The decision-model compactor
(D0/D2) is a `Compactor` that returns richer plans; it comes after this contract.

## Approvals

A `BeforeToolCall` hook can ask the user instead of deciding alone: it returns `BeforeDecision{Ask: &ApprovalRequest{Title,
Message, Tier, Options, Rule, Resolved}}` (CORE-098). The host answers through an `Approver`:

```go
type Approver interface {
    Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)
}
```

`agent.Options.Approver` sets it, and `Agent.SetApprover` sets or replaces it on a running agent (the interactive UI is built
after the agent). `ApproverFunc` adapts a function.

- **Choices.** `ApprovalChoice` is `allow_once`, `allow_always` (offered only when the request has a `Rule`; the response's
  `Rule` is what to remember) or `deny` (with an optional `Message` for the model). `ApprovalRequest.Offers()` lists what a
  UI should show.
- **No approver.** A headless run has none, so the ask becomes a block whose reason tells the model that the action needs
  the user's approval. `approval_resolved` has `by: "no_ui"`.
- **Order.** Asks are put to the approver one at a time, in the order of the tool calls. Calls that did not ask keep
  running, and a later call that conflicts with a waiting one (an exclusive call, or one with the same keys) waits for it.
- **Ending.** The approver must return when `ctx` is done. The engine cancels `ctx` when the run is aborted (the call is
  answered as aborted, `by: "abort"`) and when `Options.ApprovalTimeout` passes (a denial, `by: "timeout"`). An error, or a
  response with an invalid choice, is a denial (`by: "error"`).
- **Events.** `approval_request` and `approval_resolved` (see [events.md](events.md)); `ApprovalBy` names who resolved.
- **Outcome.** `ApprovalRequest.Resolved` is called once with the answer, so the hook can store a rule or log the outcome.

## Classifiers (decision layer)

```go
type Classifier interface {
    Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error)
}
```

The decision layer (PLAN D0) asks closed questions about a state and gets probabilities back, with no generated
text. The types are pi's classifier types (`pi/packages/ai/src/types.ts` at `ab74d4624`) with the same JSON, so a
decision record reads the same in both.

A `ClassifyRequest` (pi's `ClassifierContext`) has a `State` (a JSON object), optional `Images`, and `Questions`, a map
from question ID to a `Question`. There are three kinds:

| Question | `criteria` | Answer |
|---|---|---|
| `ChoiceQuestion` (`choice`) | option name to description | `ChoiceAnswer`: `choice`, `probabilities` per option, `confidence` |
| `ScoreQuestion` (`score`) | the levels, lowest first | `ScoreAnswer`: `score` (a position on the levels from 0, may be fractional), `confidence` |
| `BoolQuestion` (`bool`) | `BoolCriteria` (`true` and `false` descriptions) | `BoolAnswer`: `probability` of true |

`Question` and `Answer` are closed unions discriminated by `type` (`QuestionType`); `Questions` and `Answers` decode
themselves, and `UnmarshalQuestion` and `UnmarshalAnswer` decode one. `contract.Confidence(a)` gives one number in
[0, 1] for any answer, for comparing with a policy's confidence floor: the stated confidence for choice and score, and
`max(p, 1-p)` for bool.

A backend checks its request with `ClassifyRequest.Validate` and its answers with `ClassifyRequest.CheckAnswers` (every
question answered, with the right type and values in range). On success it returns a `ClassifyResult` (pi's
`ClassifierResult`: `api`, `provider`, `model`, `answers`, `usage`, `stopReason`, `timestamp`) whose answers pass that
check; every failure, including a cancelled `ctx`, is an error and a nil result. `ClassifierStopReason` keeps pi's
`error` and `aborted` only so stored records decode.

Larp's extras, all optional: `durationMs`; `uncalibrated`, set when the probabilities are a model's own stated numbers
rather than measured ones (the chat-model fallback), so policy can apply a stricter floor; and `sources`, which names
the `AnswerSource` (tier, API, provider, model, `uncalibrated`) for each question of a tiered classification.
`ClassifyResult.Calibrated(question)` combines the two.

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
| `Request`, `ToolSpec`, `ThinkingLevel` | provider.go | One provider call (the prompt and tools are system messages in `Messages`), a tool declaration, a reasoning level |
| `SystemMessage`, `Section`, `ToolReference` | system.go | Pi's system message: declares or patches the prompt sections and the tools |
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
| `ApprovalRequest`, `ApprovalResponse`, `ApprovalChoice`, `ApprovalBy` | approval.go | Ask the user before a tool call; the answer and who gave it |
| `DecisionMade` | event.go | The `decision` event: what a decision hook decided, acted or shadow |
| `Approver`, `ApproverFunc` | approval.go | The host interface that answers an ask |
| `AfterToolCallHook`, `ResultOverride` | extension.go | Override a tool result |
| `TransformContextHook`, `TurnInfo` | extension.go | Rewrite a provider request |
| `PrepareRequestHook`, `RequestState`, `ContextEdit` | extension.go | Change the model, thinking level, tools and messages of the next request, or edit earlier tool results for good (`ContextEdits`, written as `context_edit` entries) |
| `FinishTurnHook`, `TurnOutcome`, `TurnDecision` | extension.go | Continue, end or switch model after a turn |
| `BeforeCompactHook`, `CompactionPrep` | extension.go | Adjust or cancel a compaction |
| `SessionEndHook`, `SessionEndInfo` | extension.go | Run when an agent closes |
| `ToolExposure` | provider.go | `active` or `deferred` tools |
| `PromptContributor`, `PromptContext` | extension.go | Contribute system-prompt parts |
| `ToolCallInfo` | extension.go | Tool call identity passed to hooks |
| `Compactor`, `CompactionInput`, `CompactionResult`, `CompactionReason`, `Disposition` | compaction.go | Context compaction (a per-message plan) |
| `Session`, `SessionStore`, `SessionHeader`, `SessionSummary` | session.go | Sessions |
| `EntryTime` | session.go | A time stored as Unix milliseconds and written as an ISO 8601 string |
| `SessionContext` | session.go | The messages, model and thinking level a session yields at its leaf |
| `SessionEntry`, `EntryBase` | session.go | Entry union and shared fields |
| `MessageEntry`, `ModelChangeEntry`, `ThinkingLevelChangeEntry`, `UsageEntry`, `CompactionEntry`, `BranchSummaryEntry`, `CustomEntry`, `CustomMessageEntry`, `ContextEditEntry`, `LabelEntry`, `SessionInfoEntry`, `BranchEntry`, `UnknownEntry` | session.go | Entry variants |
| `ContextEditReplacement` | session.go | The content a `context_edit` puts in an entry's place |
| `ModelRef`, `CreateOptions`, `ListFilter` | session.go | Session helpers |
| `Classifier`, `ClassifyRequest`, `ClassifyResult`, `ClassifierStopReason` | classifier.go | The decision-layer classifier interface, its input and output (pi's classifier types) |
| `Question`, `Questions`, `QuestionType`, `ChoiceQuestion`, `ScoreQuestion`, `BoolQuestion`, `BoolCriteria` | classifier.go | Classifier question union, self-decoding map, discriminator and variants |
| `Answer`, `Answers`, `ChoiceAnswer`, `ScoreAnswer`, `BoolAnswer` | classifier.go | Classifier answer union, self-decoding map and variants |
| `AnswerSource` | classifier.go | Which backend of a tiered classifier answered a question |
| `TaskOptions`, `TaskResult`, `TaskRunner` | headless.go | `headless.RunTask` input and output; `TaskRunner` is its function type, which the subagent tool takes |
| `RPCCommand`, `RPCReady`, `RPCResponse`, `RPCEventLine`, `RPCOutLine` | rpc.go | RPC protocol lines (pi's command and response shape; events are written bare) |
| `AgentState` | rpc.go | Agent snapshot (`get_state`) |
