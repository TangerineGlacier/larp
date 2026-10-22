# Contracts changelog

Changes to the teammate-facing contracts of the core engine: the `contract` package, the event semantics in
[`docs/events.md`](docs/events.md), the RPC protocol in [`docs/rpc.md`](docs/rpc.md), and the session file format.
`contract.ContractVersion` matches the latest entry. It is sent in every `agent_start` event and in the RPC `ready`
line.

## Policy (summary of SPRINT_PLAN §4)

| Change | Bump | Process |
|---|---|---|
| Clarification (docs only, no behaviour change) | none | PR + note in the team channel |
| Additive: new optional field, event type, RPC command, error code | minor | PR with an entry here. Consumers must ignore unknown fields and types. |
| Breaking: rename/remove, change meaning, change ordering guarantees | minor while 0.x, major after 1.0 | RFC issue labelled `contract-change`, approval from affected teammates, one-sprint deprecation window where possible (`// Deprecated:` doc comment) |

No breaking changes in the last two days of a sprint, and none after `1.0.0-rc.1` without every teammate's
agreement. Every change under `core/contract/` needs an entry here.

## 0.1.0 (Sprint 0 freeze)

First frozen version.

- **Messages:** sealed `Message` (user, assistant, tool_result) and `Block` (text, image, thinking, tool_call)
  unions with `role`/`type` JSON discriminators. Allowed block kinds are checked per role. `CacheHint` is available
  on every block and message.
- **Provider:** channel-based `Stream(ctx, *Request) <-chan ProviderEvent` with ten `Stream*` events. Exactly one
  terminal event. `ProviderError` codes. `ModelInfo` with context window, max output, image/thinking support and
  pricing. A `database/sql`-style provider registry.
- **Events:** 20 event types with `seq`/`ts`/`runId`, plus the ordering guarantees in `docs/events.md` (checked by
  `larptest.CheckEventOrder`). Fixture streams are in `larptest`.
- **Tools:** `Tool`, `ToolRegistry`, `ToolContext`, `Concurrency` (shared/keyed/exclusive), `FileTracker` (SHA-256
  digests).
- **ExecEnv:** files (including `OpenFile` and streaming `CreateTemp`) and process execution with process-tree kill.
- **Extensions:** compiled-in `Extension` with `BeforeToolCall`, `AfterToolCall`, `TransformContext`, event
  listeners and prompt contributors.
- **Sessions:** JSONL format version 1. `SessionEntry` union (message, model_change, compaction, branch, metadata,
  custom), with unknown entries preserved.
- **Compaction:** `Compactor` interface.
- **Headless:** `TaskOptions`/`TaskResult`, with JSON round trip including events.
- **RPC:** JSON-lines protocol draft (commands, `ready`/`response`/`event` lines, error codes, `AgentState`).

**Pending before the `core/v0.1.0` tag:**
- Confirm the module path (DECISIONS D-002).
- Sign-off from:
  - model selector (`Provider`)
  - TUI and web UI (`events.md`, `rpc.md`)
  - caching (`CacheHint`, `TransformContextHook`)
  - benchmarking (`TaskOptions`/`TaskResult`)
