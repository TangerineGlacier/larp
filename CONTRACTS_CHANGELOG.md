# Contracts changelog

Changes to the teammate-facing contracts of the core engine: the `contract` package, the event semantics in
[`docs/events.md`](docs/events.md), the RPC protocol in [`docs/rpc.md`](docs/rpc.md), and the session file format.
`contract.ContractVersion` matches the latest entry (`2.1.0`). It is sent in every `agent_start` event and in the RPC `ready`
line.

## Policy (summary of SPRINT_PLAN §4)

| Change | Bump | Process |
|---|---|---|
| Clarification (docs only, no behaviour change) | none | PR + note in the team channel |
| Additive: new optional field, event type, RPC command, error code | minor | PR with an entry here. Consumers must ignore unknown fields and types. |
| Breaking: rename/remove, change meaning, change ordering guarantees | minor while 0.x, major after 1.0 | RFC issue labelled `contract-change`, approval from affected teammates, one-sprint deprecation window where possible (`// Deprecated:` doc comment) |

No breaking changes in the last two days of a sprint, and none after `1.0.0-rc.1` without every teammate's
agreement. Every change under `core/contract/` needs an entry here.

## 2.1.0, module path (with `core/v1.1.0`, 2026-12-04)

`ContractVersion` stays `2.1.0`: nothing under `core/contract/` changed.

### Breaking

- **Module path** (D-117): `github.com/TangerineGlacier/larp/core` is now `github.com/code-larp/larp/core`. Replace the
  prefix in every import; nothing else changes.

## 2.1.0 (2026-11-25; Phase 3, decision layer)

Additive only. `ContractVersion` is `2.1.0` since Phase 3 closed (CORE-122); the recorded streams in
`core/larptest/testdata/streams` carry it. Sprints 19 and 20 (`tool_search`, MCP, the tools, skills and errors hooks,
cache warming) changed nothing under `core/contract/`: they use deferred tools, `PrepareRequest`, `AfterToolCall`,
`TransformContext` and custom entries as they were. Their custom entries are `larp.skills_selection` (D-107) and
`larp.cache_warm` (D-108), and the tools, skills and errors hooks write `larp.decision` records like the others.

### Additions (no migration needed)

- **Subagents** (CORE-127, D-100): `ToolContext.Approver`, the `Approver` of the agent running the tool (nil when it has
  none), so a tool that starts other agents hands them the same person to ask; `TaskOptions.Approver` and
  `TaskOptions.Session` (the session a run writes to, in place of `Persist`); and `TaskRunner`, the function type of
  `headless.RunTask`. The `larp.subagent` custom session entry (`agent`, `task`, `session`, `model`, `endReason`,
  `toolCalls`, `durationMs`, `usage`, `error`) links a parent's session to a child's and carries the child's usage. Code
  that does not set or read them sees no change.

- **Replaceable compactor** (CORE-111): `CompactionPrep.Compactor`, the compactor of this compaction, which starts as the
  agent's own and which a `BeforeCompact` hook may wrap or replace. Hooks that do not touch it see no change.
  Decision records carry an optional `detail` (hook-specific JSON); the compact hook puts both plans there.

- **Context edits from hooks** (CORE-110): `RequestState.ContextEdits` and `ContextEdit` (`messageId`, `content`): a
  `PrepareRequest` hook's permanent replacement of a tool result's content, written by the agent as a `context_edit`
  session entry (pi's own entry type) and applied to its conversation and to the request. Hooks that do not set it see
  no change.

- **Cache stats** (CORE-114): `CacheStats` (`promptTokens`, `readTokens`, `writeTokens`, `hitRatio`) and
  `Usage.CacheStats()`; optional `cache` and `cumulativeCache` on the `usage` event, optional `cache` on `agent_end`
  and on `SessionStats` (`get_session_stats`). All are larp extras, absent when there are no prompt tokens, so recorded
  streams from before still round-trip. Also `CacheMiss` (optional `cacheMiss` on `usage`) and `CacheWaste` (optional
  `cacheWaste` on `agent_end` and `SessionStats`): pi's cache-miss detection (`cache-stats.ts`) ported to
  `cache.Detector` and `cache.Waste`.

- **Classifiers** (CORE-089): `Classifier`, `ClassifyRequest`, `ClassifyResult`, `ClassifierStopReason`; the question
  union `Question` (`ChoiceQuestion`, `ScoreQuestion`, `BoolQuestion` with `BoolCriteria`) and answer union `Answer`
  (`ChoiceAnswer`, `ScoreAnswer`, `BoolAnswer`), with self-decoding `Questions` and `Answers`; `UnmarshalQuestion`,
  `UnmarshalAnswer`, `Confidence`, `ClassifyRequest.Validate`, `ClassifyRequest.CheckAnswers`,
  `ClassifyResult.Calibrated`. JSON is pi's classifier JSON (`ai/src/types.ts` at `ab74d4624`). Larp extras:
  `durationMs`, `uncalibrated` and `sources` (`AnswerSource`) on the result.

- **Permissions** (CORE-101): `ExtensionAPI.CustomEntries(customType)`, the read counterpart of `AppendEntry`: the data of
  the session's custom entries of one type, so an extension can restore what it wrote when a session is resumed
  (`extension.Host.CustomEntries`); the RPC command `set_permission_mode` (`RPCSetPermissionMode`, field
  `permissionMode`: `ask`, `auto` or `off`; answers `{"mode"}`; listed in `ready.capabilities` only when the server has a
  permission layer, `rpc.Options.Permissions`); the custom session entry type `larp.permission_grant`.

- **Approvals** (CORE-098): `BeforeDecision.Ask` (`ApprovalRequest`), the host interface `Approver` (`ApproverFunc`),
  `ApprovalResponse`, `ApprovalChoice` (`allow_once`, `allow_always`, `deny`), `ApprovalBy` (`user`, `rule`, `timeout`,
  `no_ui`, `abort`, `error`), `ApprovalRequest.Offers`; events `approval_request` (`ApprovalRequested`) and
  `approval_resolved` (`ApprovalResolved`). Engine: `agent.Options.Approver`, `Options.ApprovalTimeout`,
  `Agent.SetApprover`; `extension.MergeAsks`. Behaviour: an ask with no approver blocks the call; asks are presented one
  at a time in call order while other calls keep running. Order rule 9 in `docs/events.md`; `larptest.CheckEventOrder`
  checks it.

- **Decision event and extension seams** (CORE-096): event `decision` (`DecisionMade`: `hook`, `action`, `acted`,
  `reason`, `probability`, `error`, `id`), documented in `docs/events.md`; `ExtensionAPI.AppendEntry` (pi's `appendEntry`:
  a custom session entry) and `ExtensionAPI.EmitDecision`. `ExtensionAPI` has one implementation, in `extension`, so
  adding methods breaks no one.

## 2.0.0 (pi parity; release candidate `core/v1.0.0-rc.1` once tagged)

A breaking release, approved offline by the teammates (D-056): there was no deprecation window, because the message, session and RPC shapes cannot
coexist with the old ones. The goal is PLAN.md's pi-shaped core: messages, sessions and the RPC commands follow pi at commit `ab74d4624` (D-053, D-055), with larp's own data kept as optional extras.
The events stay larp's flat stream (D-003). The Go identifiers kept their spelling wherever the meaning did not change, so most Go code compiles unchanged; what changes is the JSON
(and so the fixtures, goldens and any client that reads it). Larp v1 session files are refused (no converter, D-053).

### Migration table

| Area | Before (1.0.0) | Now (2.0.0) | Ticket |
|---|---|---|---|
| Tool call block | `{"type":"tool_call","args":…}` | `{"type":"toolCall","arguments":…}`; Go `ToolCallBlock.Args` unchanged | CORE-058 |
| Tool result role | `"tool_result"` | `"toolResult"` | CORE-058 |
| Stop reasons | `end_turn`, `tool_use`, `max_tokens` | `stop`, `toolUse`, `length` (and `aborted`, `error`; pi's `pending`/`deferred` decode) | CORE-058 |
| Usage | `input_tokens`, `output_tokens`, … and a `TotalTokens()` method | `input`, `output`, `cacheRead`, `cacheWrite`, `totalTokens` (a field; the method is `SumTokens`), `cost` always written; an all-zero usage reads as nil | CORE-058 |
| Thinking block | `signature` | `thinkingSignature`; `redacted` kept | CORE-058 |
| System prompt | `Request.System []SystemPart` beside the messages; `Options.System` | **System messages in the transcript** (`SystemMessage{content, sections, toolsAdded, toolsRemoved}`); `Request.SystemPrompt()` and `Request.Tools()` replay them; `Request.System` and `Request.Tools` are gone; `ToolSpec` JSON key `inputSchema` → `parameters` | CORE-060 |
| `Agent.Messages()` | the whole transcript | the conversation only (system messages are in the session and in every request) | CORE-060 |
| Model | `ModelInfo{ID, Provider, …}`, `pricing`, `supportsImages`, … | pi's `Model` JSON (`name`, `api`, `input`, `cost`, `reasoning`, `contextWindow`, `maxTokens`); new `ModelInfo.API`, copied to `AssistantMessage.API` | CORE-061 |
| Compaction summary message | a `UserMessage` with `origin: "compaction_summary"` | `CompactionSummaryMessage` (role `compactionSummary`); `OriginCompactionSummary` is gone; also `BranchSummaryMessage`, `BashExecutionMessage`, `CustomMessage`; a provider only sees user, assistant, toolResult and system messages (`LLMMessage`) | CORE-062 |
| Session file | larp format v1 (`metadata` entries) | **pi v3**: header `{type, version: 3, id, timestamp, cwd, parentSession}`, entries `message`, `model_change`, `thinking_level_change`, `usage`, `compaction`, `branch_summary`, `custom`, `custom_message`, `context_edit`, `label`, `session_info`; larp's `branch` stays; `metadata` → `session_info`/`label`; timestamps are ISO 8601 in the file (`EntryTime` in Go); v1/v2 refused | CORE-063 |
| Session context | `BuildContext()` | `Context()` (adds the thinking level); `context_edit`, `compaction` and the model and level on the path are applied as pi does; a fork sets `parentSession` to the parent's file path | CORE-064 |
| RPC command fields | `content`, `model: "provider/model"`, `sessionId`, `resume_session` | `message`/`images`/`streamingBehavior`, `provider` + `modelId`, `sessionPath`, `switch_session`; `id` optional | CORE-066 |
| RPC response | `{id, command, ok, data, error: {code, message}}` | `{id?, command, success, data?, error?: string, code?}`; a parse error is `command: "parse"` | CORE-066 |
| RPC event lines | `{"type":"event","event":{…}}` | the bare event: `{"type":"agent_start",…}` | CORE-066 |
| RPC `fork` | forks at an entry, answers `{sessionId}` | pi's: forks **before** a user message, answers `{text, cancelled}` (+ `sessionId`); `prompt` answers `{disposition}` (+ `runId`) | CORE-066 |
| RPC `get_state` | `{running, model, …}` | pi's `RpcSessionState` (`isStreaming`, `thinkingLevel`, `sessionFile`, `steeringMode`, …) with larp's extras | CORE-066/067/068 |
| Queue modes | all queued messages are delivered at once | pi's default: **one at a time** (`all` is a setting) | CORE-068 |
| Compaction result | `{Summary, KeepFromIndex}` | `{Plan []Disposition, Summaries}`: a per-message plan; `contract.PrefixPlan` is the old behaviour; `CompactionInput.Instructions` is new | CORE-070 |
| Extensions | 4 hooks | + `PrepareRequest`, `FinishTurn`, `BeforeCompact`, `SessionEnd`; `ToolSpec.Exposure`; the run end reason `hook`; `ExtensionAPI` has four more methods | CORE-069 |
| Module path | `github.com/sreevatsansridhar/larp/core` (placeholder) | `github.com/TangerineGlacier/larp/core` (D-067); replace the prefix in every import | CORE-072 |
| Routed requests | a `PrepareRequest` route was not recorded | a `model_change` entry before each request whose model differs from the session's (the route and the return); a session resumes on its last request's model (D-065) | review fix |
| Hidden tools | an active tool a `PrepareRequest` hook dropped was declared again every turn | it stays out until a hook adds it back; `RequestState.ActiveTools` starts without it (D-062 amendment) | review fix |
| Compaction tail | `Resolve` kept the last message | it keeps from the last message sent to the provider (`compaction.Sendable`), so an overflow retry keeps its request (D-060 amendment) | review fix |

### Additions (no migration needed)

- **RPC:** `get_available_models`, `cycle_model`, `set_thinking_level`, `cycle_thinking_level`, `get_available_thinking_levels`, `get_session_stats`, `clone`, `get_fork_messages`,
  `get_entries`, `get_tree`, `get_last_assistant_text`, `set_session_name`, `get_commands`, `clear_queue`, `set_steering_mode`, `set_follow_up_mode`, `set_auto_compaction`,
  `set_auto_retry`, `abort_retry`, `bash`, `abort_bash`; `compact{customInstructions}`; `new_session{parentSession}`. Not added: `export_html`, `extension_ui_request` (D3).
- **Engine:** `Agent.SetThinking`, `ContextUsage`, `ClearQueue`, `SetSteeringMode`/`SetFollowUpMode`, `SetAutoCompaction`, `SetAutoRetry`/`AbortRetry` (through `contract.RetryController`),
  `AddBash`, `CompactWith`; `builtin.RunUserBash`; `Options.SteeringMode`/`FollowUpMode`/`SessionEndTimeout`; `contract.ThinkingLevel` gained `minimal`, `xhigh`, `max`
  (with `SupportedThinkingLevels` and `ClampThinkingLevel`).
- **Messages:** `pinned` on user, assistant and tool-result messages (compaction keeps them).
- **Behaviour you may notice:** the contract's `ready` line and every `agent_start` carry `2.0.0`; the engine appends a system patch when the prompt or tools change; steering and follow-up
  messages are delivered one per turn boundary unless the mode is `all`; a context compacted with a plan survives a resume exactly.

### Known gaps

- Pi cannot be run in this environment, so "pi opens larp's sessions" is covered by a pinned CI job (`pi-compat`, CORE-065) that has not run yet; the reverse direction is tested against a fixture written from pi's types.
- `ModelInfo` has no per-model thinking-level map (so `xhigh`/`max` clamp to `high`), no scoped model cycling and no catalog until CORE-082; `get_commands` is empty until CORE-086.

## 1.0.0 (release candidate `core/v1.0.0-rc.1`, 2026-10-23)

The first stable version. From here on, breaking changes need a major version and every teammate's agreement
(Policy above). Compared with 0.1.0 the changes are additive, plus clarifications and three behaviour changes that
consumers may notice (RPC `compact` response, RPC `seq` continuity, failed messages not resent), all listed below.

- **RPC `compact`** is implemented. Its response is `{"runId"}` (the draft said `{"tokensBefore","tokensAfter"}`); the
  token counts arrive in `compaction_end`. The run has no turns. (CORE-042)
- **Events:** `compaction_start`/`compaction_end` are always paired and a run never ends between them; the summary
  message is not announced with `message_start`/`message_end`. `larptest.CheckEventOrder` checks the pairing.
  (CORE-042)
- **RPC `seq`** now keeps increasing on one connection when the server switches sessions (it restarted at 1). (CORE-042)
- **`CompactionResult.KeepFromIndex`** is documented as 1..len(Messages)−1, moved *back* (not forward) to avoid
  separating a tool call from its result. (CORE-042)
- **`CompactionResult.Warning`** (new, optional): reported by the engine as a non-fatal `error` event with code
  `compaction_fallback`. (CORE-043)
- **`TaskOptions.SystemPrompt`** (clarification): it replaces only the base instructions; tool notes, the task
  repository's `AGENTS.md` files and the environment part are still added. Headless runs leave out the global
  `AGENTS.md`. (CORE-044)
- **Extensions** are implemented: `TaskOptions.Extensions` is accepted (it was rejected), and the engine's
  `error` codes are documented in `events.md`. (CORE-045)
- **Provider requests** no longer include failed assistant messages (`stopReason: "error"`) or empty aborted ones. They
  remain in the history and the session. (CORE-042)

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
