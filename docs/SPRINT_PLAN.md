# L.A.R.P. core engine: sprint plan

Owner: core engine (`packages/core`) · Sprint length: 1 week · Team: one developer + Claude · Status: **Draft for Phase 0 review**

Companion docs: [`ARCHITECTURE.md`](ARCHITECTURE.md) · tickets in [`tickets/`](tickets/) (one GitHub-issue-ready file per ticket).

## 1. Overview

8 sprints (0–7), 55 tickets, **185 points** in total (171 must-have). Planned velocity: **23 points/sprint** (see §7).

| Sprint | Name | Goal (short) | Points | Must / Should / Nice |
|---|---|---|---|---|
| 0 | Setup and contracts | Contracts frozen at 0.1.0; CI green on 3 OSes | 27 | 27 / 0 / 0 |
| 1 | Agent loop | Multi-turn loop + event stream on MockProvider | 22 | 22 / 0 / 0 |
| 2 | Execution environment, file tools, and parallel execution | Real file I/O, stale-write safety, parallel tools | 24 | 24 / 0 / 0 |
| 3 | Bash, abort, and steering | Shell commands, abort anywhere, steering | 21 | 21 / 0 / 0 |
| 4 | Edit, search, and the headless API | Agent fixes a bug end to end; `runTask` ships | 25 | 25 / 0 / 0 |
| 5 | Sessions and RPC | Resume/branch/fork; engine drivable over RPC | 21 | 21 / 0 / 0 |
| 6 | Context: compaction, system prompt, extensions | Auto-compaction, AGENTS.md prompt, extension hooks | 20 | 15 / 5 / 0 |
| 7 | Hardening and release candidate | `1.0.0-rc.1` tagged; coverage and docs complete | 25 | 16 / 3 / 6 |

## 2. Sprints

### Sprint 0: Setup and contracts

**Sprint goal:** The monorepo builds and passes CI on three OSes, and every teammate-facing contract is frozen at `@larp/core@0.1.0`, with a working `MockProvider` and recorded event fixtures.

**Committed points:** 27 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-001](tickets/CORE-001.md) | Monorepo scaffold: npm workspaces, packages/core, strict TS, ESM build | 2 | Must-have | none |
| [CORE-002](tickets/CORE-002.md) | Tooling: Biome, Vitest, coverage thresholds, `npm run check` | 2 | Must-have | CORE-001 |
| [CORE-003](tickets/CORE-003.md) | CI: GitHub Actions on Linux, macOS, Windows | 2 | Must-have | CORE-002 |
| [CORE-004](tickets/CORE-004.md) | Contracts: JSON types, messages, content blocks, Usage, CacheHint | 3 | Must-have | CORE-001 |
| [CORE-005](tickets/CORE-005.md) | Contracts: ModelProvider, ModelInfo, ProviderRequest, ProviderEvent | 3 | Must-have | CORE-004 |
| [CORE-006](tickets/CORE-006.md) | Contracts: AgentEvent union + docs/events.md | 3 | Must-have | CORE-004 |
| [CORE-007](tickets/CORE-007.md) | Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC | 5 | Must-have | CORE-004, CORE-005 |
| [CORE-008](tickets/CORE-008.md) | MockProvider: scripted responses, tool calls, errors, delays, abort | 5 | Must-have | CORE-005 |
| [CORE-009](tickets/CORE-009.md) | Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, v0.1.0 | 2 | Must-have | CORE-004, CORE-005, CORE-006, CORE-007, CORE-008 |

#### Tickets

##### CORE-001: Monorepo scaffold: npm workspaces, packages/core, strict TS, ESM build

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** none

Create the npm-workspaces root and the `@larp/core` package. TypeScript in strict mode, ESM, `NodeNext` module resolution, `erasableSyntaxOnly` (so examples run under Node's built-in type stripping), build to `dist/` with declarations. Set up the `exports` map for `.`, `./contracts` and `./testing`.

**Acceptance criteria**

- [ ] Root `package.json` has `"workspaces": ["packages/*"]`, `"type": "module"`, `engines.node >= 22.18`
- [ ] `tsconfig.base.json` has `strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`, `verbatimModuleSyntax`, `erasableSyntaxOnly`
- [ ] `npm run build` emits `packages/core/dist/**/*.js` and `.d.ts`
- [ ] `exports` resolves `@larp/core`, `@larp/core/contracts`, `@larp/core/testing` from a scratch consumer package
- [ ] `.gitignore`, `.nvmrc` (22), `.editorconfig` committed

##### CORE-002: Tooling: Biome, Vitest, coverage thresholds, `npm run check`

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** CORE-001

Add Biome for lint + format, Vitest with v8 coverage, and the scripts every later ticket relies on. Add a Biome rule set that bans `any` and enforces the layering rule (no `node:fs`/`node:child_process` under `src/tools/`, nothing imported into `src/contracts/`).

**Acceptance criteria**

- [ ] `npm run check` runs `biome check` + `tsc --noEmit` across the workspace and fails on any error
- [ ] `npm test` runs Vitest; `npm run test:coverage` enforces thresholds (90% lines/branches for `src/tools/**` and `src/agent/**`, 80% global); thresholds start disabled per-dir until code exists, tracked in config comments
- [ ] `noExplicitAny` is an error; a test file with `any` fails `npm run check`
- [ ] Restricted-import rule: importing `node:fs` from `src/tools/x.ts` fails lint (verified by a fixture)
- [ ] README section "Developing" lists the scripts

##### CORE-003: CI: GitHub Actions on Linux, macOS, Windows

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** CORE-002

One workflow running install, `npm run check`, `npm test` and coverage on ubuntu-latest, macos-latest and windows-latest with Node 22. Install ripgrep on one leg only, so both the `rg` and JS-fallback paths are exercised in CI.

**Acceptance criteria**

- [ ] `.github/workflows/ci.yml` runs on push and pull_request
- [ ] Matrix: {ubuntu, macos, windows} × Node 22; all green on an empty test suite plus one smoke test
- [ ] ripgrep present on ubuntu, absent on macos leg (documented in workflow comments); Windows leg uses default runner image
- [ ] Coverage report uploaded as an artifact from the ubuntu leg
- [ ] `git config core.autocrlf false` on Windows so CRLF fixtures are byte-exact

##### CORE-004: Contracts: JSON types, messages, content blocks, Usage, CacheHint

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-001

Define the provider-neutral message format in `src/contracts/json.ts` and `messages.ts` exactly as in ARCHITECTURE §3.1, with TSDoc on every field. This is the lingua franca for all six workstreams.

**Acceptance criteria**

- [ ] `JsonValue`, `JsonObject`, `CacheHint`, `TextBlock`, `ImageBlock`, `ThinkingBlock`, `ToolCallBlock`, `UserMessage`, `AssistantMessage`, `ToolResultMessage`, `Message`, `StopReason`, `Usage`, `Cost` exported
- [ ] Every block and message accepts optional `cacheHint`; TSDoc states core never interprets it
- [ ] Type test: each message type is assignable to `JsonValue` (compile-time JSON-safety check)
- [ ] Fixture `test/fixtures/messages/*.json` covers every block type and round-trips through `JSON.parse(JSON.stringify())` unchanged
- [ ] `src/contracts/**` imports nothing outside `src/contracts/` (enforced by CORE-002 rule)

##### CORE-005: Contracts: ModelProvider, ModelInfo, ProviderRequest, ProviderEvent

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004

Define the provider interface the model-selector teammate implements (ARCHITECTURE §3.2), including the stream event protocol, error codes, retry events and model metadata (context window, max output, image/thinking support, pricing).

**Acceptance criteria**

- [ ] `ModelProvider`, `ModelInfo`, `ModelPricing`, `ToolSpec`, `SystemPromptPart`, `ThinkingLevel`, `ProviderRequest`, `ProviderEvent`, `ProviderError`, `ModelResolver` exported with TSDoc
- [ ] TSDoc on `stream()` states the contract: never throw, exactly one terminal `done`|`error`, honour `signal`, `index` semantics
- [ ] `docs/contracts.md` has a "Writing a provider" section with an annotated event sequence for text + 2 tool calls
- [ ] Model-selector teammate has reviewed and approved the shape (link to review comment in PR)

##### CORE-006: Contracts: AgentEvent union + docs/events.md

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004

Define every engine event (ARCHITECTURE §3.3) with the shared `{seq, ts, runId}` base, ordering guarantees, and ship recorded fixture streams so UI teammates can build before the loop exists.

**Acceptance criteria**

- [ ] `AgentEvent` discriminated union with all event types from ARCHITECTURE §3.3; `AgentEventType` and `EventOf<T>` helper types exported
- [ ] `docs/events.md` documents every event: when it fires, fields, an example JSON payload, and the ordering guarantees (§3.3 list)
- [ ] `test/fixtures/events/` contains hand-written JSONL streams: simple text reply, parallel tools, bash streaming, abort mid-tool, provider error; exported via `@larp/core/testing` as `fixtureStreams`
- [ ] Type test: `AgentEvent` assignable to `JsonValue`
- [ ] TUI and web-UI teammates have reviewed `events.md` (blocking for freeze)

##### CORE-007: Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC

**Sprint:** 0 · **Points:** 5 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004, CORE-005

Define the remaining interfaces (ARCHITECTURE §3.4–3.10) as types only: `ToolDefinition`, `ToolResult`, `ToolContext`, `ToolUpdate`, `ToolConcurrency`, `ExecEnv`, `Extension`/`ExtensionApi` and hook signatures, `Session`/`SessionStore`/`SessionEntry`, `Compactor`, `RunTaskOptions`/`TaskResult`, and the RPC line protocol.

**Acceptance criteria**

- [ ] All listed types exported from `@larp/core/contracts` with TSDoc on every member
- [ ] `CONTRACT_VERSION = "0.1.0"` exported
- [ ] `docs/rpc.md` drafted with every command/response and an example session transcript
- [ ] Benchmark teammate approved `RunTaskOptions`/`TaskResult`; web-UI teammate approved RPC; caching teammate approved `transformContext` signature + `CacheHint`
- [ ] No runtime code in `src/contracts/` except `CONTRACT_VERSION`

##### CORE-008: MockProvider: scripted responses, tool calls, errors, delays, abort

**Sprint:** 0 · **Points:** 5 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-005

A `ModelProvider` that replays scripted turns. Used by every engine test and by teammates building UIs without API keys. Builders keep scripts short: `mock.turn().text("hi").toolCall("read", {path})`.

**Acceptance criteria**

- [ ] `new MockProvider({ info?, script })` where script is an array of turns or a function `(request, callIndex) => turn`
- [ ] Text is chunked into configurable delta sizes; tool-call args streamed as JSON fragments; thinking blocks with signature supported
- [ ] Can emit `usage`, `retry`, `error` (any code), `max_tokens` stop, malformed args JSON, and a provider that throws (to test core's defensiveness)
- [ ] `delayMs` per event and `pauseAt(eventType, n)` returning a promise resolved when reached (for abort tests)
- [ ] Honours `signal`: stops emitting promptly and ends without `done`
- [ ] `mock.requests` records every `ProviderRequest` received (deep-cloned) so tests can assert on cache hints and context
- [ ] Scripts load from JSON (`MockProvider.fromFile`) for the `larp-rpc --mock` mode
- [ ] 100% line coverage on MockProvider itself

##### CORE-009: Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, v0.1.0

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `docs` · **Depends on:** CORE-004, CORE-005, CORE-006, CORE-007, CORE-008

Publish the frozen contracts. Write `docs/contracts.md` (one section per interface, with who owns which side), start `CONTRACTS_CHANGELOG.md`, record Sprint 0 decisions, tag `core-v0.1.0`.

**Acceptance criteria**

- [ ] `docs/contracts.md` covers every export of `@larp/core/contracts` and links to events.md and rpc.md
- [ ] `CONTRACTS_CHANGELOG.md` has the 0.1.0 entry and the change policy (SPRINT_PLAN §4)
- [ ] `DECISIONS.md` lists every dependency with justification and every Pi deviation
- [ ] Git tag `core-v0.1.0`; announcement posted to the team channel with links

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Model selector | **Needs from me:** a draft `ModelProvider`/`ProviderEvent` by day 2. **I need:** a review of `provider.ts` by day 4. **Blocking for freeze.** |
| TUI | **Needs from me:** `events.md` + fixture event streams. **I need:** a review of `events.md` by day 4. **Blocking for freeze.** |
| Web UI | **Needs from me:** `events.md`, `rpc.md` draft. **I need:** a review of the RPC command list by day 4. **Blocking for freeze.** |
| Caching | **Needs from me:** the `CacheHint` shape and `transformContext` signature. **I need:** confirmation that the hint fields are enough by day 4. **Blocking for freeze.** |
| Benchmarking | **Needs from me:** `RunTaskOptions`/`TaskResult`. **I need:** the list of metrics they want (to avoid a post-freeze change). Not blocking. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] CI green on ubuntu, macOS, Windows
- [ ] Contract type tests and JSON round-trip fixture tests pass; MockProvider at 100% line coverage
- [ ] `docs/contracts.md`, `docs/events.md`, `docs/rpc.md` (draft), `CONTRACTS_CHANGELOG.md`, `DECISIONS.md` committed
- [ ] All five teammates have signed off on their contract (PR approvals)
- [ ] Tag `core-v0.1.0`
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Reviews arrive late and the freeze slips, which blocks five people | Send drafts on day 2. Hold a 30-min contract review meeting on day 3. Anything still unresolved by day 5 ships as written and goes through the change policy. |
| The contract is over-designed for needs nobody has yet | Only the spec's requirements plus fields a teammate asked for. Everything else waits until someone needs it (additive minor bump). |
| Windows CI quirks (CRLF checkout, path length) eat time | Set `autocrlf false` on day 1. Keep the Windows leg green from the first commit. |

#### Demo

```bash
npm ci && npm run check && npm test
node -e "import('@larp/core/testing').then(m => console.log(Object.keys(m.fixtureStreams)))"
git tag --list 'core-v*'
```

---

### Sprint 1: Agent loop

**Sprint goal:** An `Agent` driven by `MockProvider` completes a multi-turn conversation with tool calls, emits the full typed event stream through both `subscribe` and `events()`, and is shown by `examples/minimal.ts`.

**Committed points:** 22 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-010](tickets/CORE-010.md) | EventBus: subscribe/unsubscribe + async iterators, seq/ts stamping | 3 | Must-have | CORE-006 |
| [CORE-011](tickets/CORE-011.md) | ToolRegistry: add, replace, remove, list, toSpecs | 2 | Must-have | CORE-007 |
| [CORE-012](tickets/CORE-012.md) | Tool argument validation (ajv) with model-readable errors | 3 | Must-have | CORE-011 |
| [CORE-013](tickets/CORE-013.md) | Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost | 5 | Must-have | CORE-008, CORE-010 |
| [CORE-014](tickets/CORE-014.md) | Agent loop: multi-turn tool execution, error→tool result, max turns | 5 | Must-have | CORE-012, CORE-013 |
| [CORE-015](tickets/CORE-015.md) | Agent public API: prompt/continue, state snapshot, transformContext option | 3 | Must-have | CORE-014 |
| [CORE-016](tickets/CORE-016.md) | examples/minimal.ts: engine + MockProvider printing events | 1 | Must-have | CORE-015 |

#### Tickets

##### CORE-010: EventBus: subscribe/unsubscribe + async iterators, seq/ts stamping

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `events` · **Depends on:** CORE-006

The single emitter behind all event consumption. Stamps `seq`, `ts`, `runId`. Provides callback subscription and async iterators (global and per-run) with unbounded per-consumer buffers.

**Acceptance criteria**

- [ ] `subscribe(fn)` returns an idempotent unsubscribe; listeners are called synchronously in subscription order
- [ ] A throwing listener does not stop delivery to others; it is reported once per listener as an `error` event (`source: engine`, non-fatal) without recursion
- [ ] `events()` iterator yields all events emitted after creation; `return()` detaches it; ends on `dispose()`
- [ ] `runEvents(runId)` iterator ends after that run's `agent_end`
- [ ] `seq` strictly increasing across runs; `ts` from an injectable clock (for deterministic golden tests)
- [ ] Dev-mode assertion (`LARP_DEV=1`): every emitted event JSON round-trips unchanged

##### CORE-011: ToolRegistry: add, replace, remove, list, toSpecs

**Sprint:** 1 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-007

The pluggable tool registry described in ARCHITECTURE §3.4. Built-ins register through the same public API.

**Acceptance criteria**

- [ ] `add` throws `DuplicateToolError` on name clash; `replace` overrides (including built-ins); `remove` returns boolean
- [ ] Tool name validated against `/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/`; schema must be an object schema
- [ ] `toSpecs()` returns `ToolSpec[]` in registration order (stable for caching); replacing keeps the original position
- [ ] `onChange` callback lets the agent know to rebuild the system prompt

##### CORE-012: Tool argument validation (ajv) with model-readable errors

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-011

Validate tool-call args against each tool's JSON Schema before `beforeToolCall` and execution. Errors must tell the model exactly what to fix.

**Acceptance criteria**

- [ ] Validators compiled once per schema and cached (WeakMap keyed by schema object)
- [ ] Error text lists each problem as `params.<path>: expected <type>, got <value-preview>`; unknown properties named; missing required named
- [ ] `argsError` from a malformed JSON stream short-circuits with `Invalid JSON in tool arguments: <detail>`
- [ ] No type coercion; defaults from schema are NOT applied silently (documented in DECISIONS)
- [ ] Tests: missing required, wrong type, extra property, nested array item error, enum mismatch, huge value preview truncated at 200 chars

##### CORE-013: Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost

**Sprint:** 1 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-008, CORE-010

Consume a provider stream and build the assistant message incrementally, emitting `message_start`, `text_delta`, `thinking_delta`, `tool_call_start`, `tool_call_args_delta`, `tool_call_end`, `message_end`, `provider_retry` and `usage`. Compute cost from `ModelInfo.pricing` when the provider omits it.

**Acceptance criteria**

- [ ] Interleaved block indices handled; blocks ordered by index in the final message
- [ ] Tool-call args parsed at `block_end`; invalid JSON → `args: {}` + `argsError`
- [ ] Defensive: provider throws, ends without terminal event, sends unknown index, or sends deltas after `done` → message ends with `stopReason: error` and an `error` event; never an unhandled rejection
- [ ] `usage` events merge (last value per field wins); cost computed per field from pricing per million tokens
- [ ] Abort mid-stream: iterator `return()` called, partial text kept, incomplete tool calls dropped, `stopReason: aborted`
- [ ] Golden test of the exact event sequence for: text only, thinking + text, text + 2 tool calls, retry then success

##### CORE-014: Agent loop: multi-turn tool execution, error→tool result, max turns

**Sprint:** 1 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-012, CORE-013

The core loop (ARCHITECTURE §5.1, §5.5) with sequential tool execution: send context, stream, run tool calls, append results, repeat until no tool calls or `maxTurns`.

**Acceptance criteria**

- [ ] Event order per turn matches ARCHITECTURE §3.3 rule 2 (golden test)
- [ ] Unknown tool, invalid args, tool throws, tool returns `isError` → model sees an `isError` tool result; run continues
- [ ] Thrown tool errors: message to model, stack in `details.stack`
- [ ] `maxTurns` reached → pending tool calls of last turn still get results, then `agent_end{reason:max_turns}`
- [ ] Provider `error` → assistant message with `stopReason: error` appended, `error` event (fatal), `agent_end{reason:error}`
- [ ] `max_tokens` with an incomplete tool call → error result explaining truncation
- [ ] `agent_end.finalMessage` is the last assistant message; `usage` is cumulative

##### CORE-015: Agent public API: prompt/continue, state snapshot, transformContext option

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-014

The `Agent` class surface used by every consumer: `prompt()`, `continue()`, `abort()` (basic), `subscribe()`, `events()`, `state`, `setProvider()`, `dispose()`, and the single-function `transformContext` option so caching can start early.

**Acceptance criteria**

- [ ] `prompt(content)` returns `AgentRun { runId, events, done: Promise<RunResult> }`; `done` never rejects for agent-level failures
- [ ] `prompt()` while running throws `AgentBusyError`
- [ ] `state` returns a deep-frozen snapshot: messages, isRunning, pendingToolCallIds, cumulative usage, model info
- [ ] `transformContext(request, info, signal)` called before each provider call; receives a clone; output sent to provider; agent state unchanged (verified via `mock.requests`)
- [ ] `cacheHint` on messages/blocks/system parts/tool specs reaches the provider untouched (test)
- [ ] `setProvider()` between runs changes the model; emits nothing until the next run's `agent_start`
- [ ] Every public member has TSDoc

##### CORE-016: examples/minimal.ts: engine + MockProvider printing events

**Sprint:** 1 · **Points:** 1 · **Priority:** Must-have · **Area:** `examples` · **Depends on:** CORE-015

A tiny runnable example proving the engine works end to end. Not the TUI. Grows each sprint as tools land.

**Acceptance criteria**

- [ ] `node examples/minimal.ts` (Node type stripping, no tsx) prints one line per event: `seq type summary`
- [ ] `--json` flag prints raw JSON lines instead
- [ ] Uses a scripted MockProvider and an `echo` demo tool in Sprint 1
- [ ] Smoke-tested in CI (exit code 0, output contains `agent_end`)

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI | **Can start rendering live events** from `Agent` + `MockProvider` (echo tool) at sprint end. |
| Caching | **Can start:** `AgentOptions.transformContext` and `cacheHint` pass-through are live. `MockProvider.requests` lets them assert what the provider got. |
| Model selector | **Can plug in** a real provider behind `ModelProvider` and run it through `Agent`. **I need:** any contract issues they hit, reported this sprint. |
| Web UI | Can bridge `agent.events()` over a WebSocket in-process. RPC comes in Sprint 5. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Golden event-sequence tests for text-only, thinking, multi-tool, retry, provider error, and max turns
- [ ] ≥ 90% coverage on `src/agent/` and `src/events/`
- [ ] TSDoc on all `Agent` members
- [ ] `examples/minimal.ts` runs in CI
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Event ordering rules turn out ambiguous once implemented | Golden-file tests. Ambiguities are resolved in `events.md` (doc clarification, not a contract change) and announced. |
| Provider edge cases (deltas after `done`, a provider that throws) cause unhandled rejections | MockProvider can produce each misbehaviour. Vitest fails on unhandled rejections. |

#### Demo

```bash
node examples/minimal.ts
node examples/minimal.ts --json | head -20
npx vitest run packages/core/test/agent
```

---

### Sprint 2: Execution environment, file tools, and parallel execution

**Sprint goal:** The agent reads, writes, and lists real files in a temp directory through `LocalExecEnv`, with atomic writes and stale-write protection, and runs independent tool calls in parallel with results in source order.

**Committed points:** 24 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-017](tickets/CORE-017.md) | LocalExecEnv: fs primitives, atomic writes, path resolution | 5 | Must-have | CORE-007 |
| [CORE-018](tickets/CORE-018.md) | FileStateTracker: stale-write protection | 3 | Must-have | CORE-017 |
| [CORE-019](tickets/CORE-019.md) | Truncation utilities: head, tail, head+tail, line cap | 2 | Must-have | CORE-001 |
| [CORE-020](tickets/CORE-020.md) | read tool: line numbers, offset/limit, truncation note, binary refusal, images | 5 | Must-have | CORE-017, CORE-018, CORE-019, CORE-011 |
| [CORE-021](tickets/CORE-021.md) | write tool: atomic create/overwrite with parent dirs | 2 | Must-have | CORE-017, CORE-018, CORE-011 |
| [CORE-022](tickets/CORE-022.md) | ls tool: directory listing with type and size | 2 | Must-have | CORE-017, CORE-011 |
| [CORE-023](tickets/CORE-023.md) | Parallel tool execution with shared/keyed/exclusive scheduling | 5 | Must-have | CORE-014 |

#### Tickets

##### CORE-017: LocalExecEnv: fs primitives, atomic writes, path resolution

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-007

The only module allowed to touch `node:fs` (besides the session store). Implements `ExecEnv` except `exec`, which lands in CORE-024/025. Path resolution handles `~`, relative paths, normalization, and Windows drive letters / separators.

**Acceptance criteria**

- [ ] `resolvePath`: `~` and `~/x` → home; relative → against cwd; `..` normalized; on Windows accepts `/` and `\`
- [ ] `writeFile({atomic:true})`: temp file in the same dir → fsync → rename; keeps existing file mode; temp removed on failure; Windows EPERM/EBUSY rename retried (5× bounded backoff)
- [ ] `writeFile({mkdirp:true})` creates parents
- [ ] `stat` returns `null` for ENOENT and throws typed errors for others
- [ ] `which()` searches PATH (and PATHEXT on Windows)
- [ ] Tests run on all three OSes; a crash-simulation test shows the original file is intact if the write is interrupted before rename

##### CORE-018: FileStateTracker: stale-write protection

**Sprint:** 2 · **Points:** 3 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-017

Track `{mtimeMs, size, sha256}` per real path when the agent reads or writes a file; refuse writes/edits to files that changed on disk since.

**Acceptance criteria**

- [ ] `recordRead(path, bytes, stat)`, `recordWrite(path, bytes, stat)`, `check(path) → ok | {stale, reason} | {neverRead}`
- [ ] mtime/size change with identical content (e.g. `touch`) is NOT stale (hash compared)
- [ ] Keyed by realpath: access via symlink and via target share one record
- [ ] Error message to model names the file and says to re-read it
- [ ] One tracker per Agent/session; `runTask` gets a fresh one

##### CORE-019: Truncation utilities: head, tail, head+tail, line cap

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-001

Shared output-limiting helpers used by read, bash and grep. Byte limits are UTF-8 aware and never split a code point.

**Acceptance criteria**

- [ ] `truncateHead`, `truncateTail`, `truncateHeadTail(headLines, tailLines, maxBytes)`, `truncateLine(maxChars)`
- [ ] Result reports `truncated`, kept/total lines and bytes, and the first omitted line number
- [ ] Never splits a UTF-16 surrogate pair or a UTF-8 multi-byte sequence (emoji, CJK tests)
- [ ] Handles CRLF input without counting `\r` as content
- [ ] Property test: output bytes ≤ limit for random inputs

##### CORE-020: read tool: line numbers, offset/limit, truncation note, binary refusal, images

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-018, CORE-019, CORE-011

Implements `read` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] Output `     1\t<line>` numbering (right-aligned 6 cols); `offset` 1-based; `limit` default 2000
- [ ] Over 2000 lines or 50 KB → truncated with note: `[Showing lines X–Y of Z. Use offset=Y+1 to read more.]`
- [ ] Lines > 2000 chars cut with `… [line truncated]`
- [ ] Binary (NUL byte in first 8 KB, not an image) → isError `"x" is a binary file (N bytes); cannot display`
- [ ] png/jpeg/gif/webp (by magic bytes, not extension) → `ImageBlock` + text block with dimensions/size; > 5 MB refused; refused if model `supportsImages` is false
- [ ] Empty file → `(empty file)` note; BOM stripped from display; CRLF shown without `\r`
- [ ] Offset beyond EOF → isError stating file length
- [ ] Directory path → isError suggesting `ls`
- [ ] Records the read in FileStateTracker (full-file hash even for partial reads)
- [ ] `details`: `{path, totalLines, startLine, endLine, truncated}`

##### CORE-021: write tool: atomic create/overwrite with parent dirs

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-018, CORE-011

Implements `write` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] Creates parent directories; atomic write via ExecEnv
- [ ] Returns `Wrote N bytes (L lines) to path`
- [ ] Existing file changed since last read → isError (stale)
- [ ] Existing file never read → isError asking to read first (option `requireReadBeforeOverwrite`, default true)
- [ ] Path outside cwd refused unless `allowWritesOutsideCwd`; symlink escape refused
- [ ] `details`: `{path, bytes, lines, created: boolean, diff?}` (diff when overwriting, via CORE-031 helper once available; until then omitted)
- [ ] Concurrency: `keyed` on realpath

##### CORE-022: ls tool: directory listing with type and size

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-011

Implements `ls` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] Lists entries with type marker (`/` for dirs, `@` for symlinks) and human size for files
- [ ] Dirs first, then case-insensitive alphabetical; dotfiles hidden unless `all: true`
- [ ] Cap 500 entries with a `[N more entries]` note
- [ ] Missing path / file path → helpful isError
- [ ] `details.entries: {name, type, size}[]`; concurrency `shared`

##### CORE-023: Parallel tool execution with shared/keyed/exclusive scheduling

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-014

Replace sequential execution with the scheduler in ARCHITECTURE §5.2: prepare in source order, run concurrently where safe, emit results in source order.

**Acceptance criteria**

- [ ] Prepare phase (validate + `beforeToolCall` + resolve concurrency) runs sequentially in source order
- [ ] shared∥shared run concurrently (test with timing-independent latches, not sleeps)
- [ ] keyed calls with the same key serialize; different keys run concurrently
- [ ] exclusive waits for all earlier calls and blocks later ones
- [ ] Tool-result messages appended and emitted in source order regardless of completion order
- [ ] `tool_execution_end` emitted in completion order (documented)
- [ ] One tool throwing does not affect siblings
- [ ] Tool default when `concurrency` omitted: exclusive

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI | Can render `read`/`write`/`ls` results and `details`, and parallel tool events. |
| Benchmarking | **Heads-up:** `runTask` lands in Sprint 4. They can prototype against `Agent` directly now. |
| Model selector | **I need:** confirmation that their provider handles images in tool results (from `read`). Not blocking. MockProvider covers tests. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] All `read`/`write`/`ls` edge cases from the spec covered: CRLF, BOM, empty file, no trailing newline, unicode, binary, images, outside-cwd path, changed on disk
- [ ] Parallel scheduling tests use latches, not sleeps
- [ ] ≥ 90% coverage on `src/tools/` and `src/agent/`
- [ ] `examples/minimal.ts` reads and writes in a temp dir
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Atomic rename fails on Windows when the target is open (antivirus, editors) | Bounded retry on EPERM/EBUSY. Fall back to a direct write with a warning in `details`. Windows CI covers it. |
| Concurrency bugs in the scheduler are flaky and hard to reproduce | Deterministic latch-based tests. Run the scheduler tests 50× in CI on PRs that touch the scheduler. |

#### Demo

```bash
node examples/minimal.ts --scenario files
npx vitest run packages/core/test/tools packages/core/test/agent/parallel
```

---

### Sprint 3: Bash, abort, and steering

**Sprint goal:** The agent runs shell commands with live output, and can be aborted at any stage (including mid-command with grandchild processes, on all three OSes) or steered mid-run, with consistent state afterwards.

**Committed points:** 21 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-024](tickets/CORE-024.md) | ExecEnv.exec + process-tree kill on POSIX and Windows | 5 | Must-have | CORE-017 |
| [CORE-025](tickets/CORE-025.md) | bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code | 5 | Must-have | CORE-024, CORE-019, CORE-011 |
| [CORE-026](tickets/CORE-026.md) | Abort semantics across the whole loop | 5 | Must-have | CORE-023, CORE-025 |
| [CORE-027](tickets/CORE-027.md) | Abort test matrix at every loop stage | 3 | Must-have | CORE-026 |
| [CORE-028](tickets/CORE-028.md) | Steering queue (and follow-up queue) | 3 | Must-have | CORE-026 |

#### Tickets

##### CORE-024: ExecEnv.exec + process-tree kill on POSIX and Windows

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-017

Implement `LocalExecEnv.exec` (shell string or argv) with streaming stdout/stderr, timeout and abort that kill the whole process tree. POSIX: spawn detached in a new process group, `SIGTERM` the group, `SIGKILL` after 2 s grace. Windows: `taskkill /PID <pid> /T /F`.

**Acceptance criteria**

- [ ] Shell on POSIX: `$SHELL` if bash/zsh/sh, else `/bin/sh`; on Windows: Git Bash if found, else `cmd.exe /d /s /c` (decision recorded)
- [ ] Test spawns a shell that spawns a grandchild `sleep`; after abort, neither PID is alive (checked via `process.kill(pid, 0)` / `tasklist`) on all 3 OSes
- [ ] Timeout sets `timedOut: true`, abort sets `aborted: true`; exit code `null` + signal name when killed
- [ ] Output decoded as UTF-8 with a streaming decoder (no split multi-byte chars across chunks)
- [ ] stdin closed immediately unless `stdin` given (prevents hangs on interactive commands)
- [ ] No zombie / handle leak: test runs 200 spawns and checks open handles
- [ ] Promise settles even if a detached grandchild keeps stdout open (close on parent exit + drain timeout)

##### CORE-025: bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-024, CORE-019, CORE-011

Implements `bash` per ARCHITECTURE §6 on top of `ExecEnv.exec`.

**Acceptance criteria**

- [ ] Streams `tool_execution_update{kind:output}`, coalesced to ≤ 20 updates/s per call
- [ ] `timeoutSec` default 120, max 600; invalid → validation error
- [ ] Output > 2000 lines or 50 KB → keep first 200 + last 1800 lines (byte-capped), note with omitted count and temp-file path containing full output
- [ ] Result text ends with `[exit code: N]`; non-zero exit → `isError: true` (decision: model sees failures as errors) with output
- [ ] Timeout → isError `Command timed out after Ns` + partial output; abort → `Command aborted` + partial output
- [ ] 1 M-line output test completes < 5 s and memory stays bounded (spills to temp file while streaming)
- [ ] `details`: `{exitCode, timedOut, aborted, truncated, fullOutputPath?, durationMs}`; concurrency `exclusive`

##### CORE-026: Abort semantics across the whole loop

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-023, CORE-025

Implement the abort table in ARCHITECTURE §5.3: one AbortController per run, external `signal` support, synthetic results for orphaned tool calls, agent reusable afterwards.

**Acceptance criteria**

- [ ] `agent.abort()` and `prompt(content, {signal})` both abort
- [ ] Abort while streaming keeps partial text, drops incomplete tool calls, synthesizes `Aborted by user` results for complete ones
- [ ] Abort during tools: running tools get the signal; unstarted ones get `Aborted before execution`; results in source order
- [ ] `assertConsistent(messages)` helper (exported from `./testing`) passes after every abort
- [ ] `agent_end{reason:aborted}` always emitted exactly once; `done` resolves (not rejects)
- [ ] After abort, `prompt()` works and the provider receives a valid context
- [ ] Abort while idle is a no-op

##### CORE-027: Abort test matrix at every loop stage

**Sprint:** 3 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-026

Data-driven test that aborts at each labelled point using `MockProvider.pauseAt` and tool latches.

**Acceptance criteria**

- [ ] Stages covered: before first provider call, during transformContext, after `start`, mid text, mid thinking, mid tool-call args, after `done` before tools, during prepare/beforeToolCall, during shared tools, during bash (with grandchild), during afterToolCall, between turns, during steering injection
- [ ] Each case asserts: consistency invariant, single `agent_end{aborted}`, no unhandled rejections, no live child processes, agent reusable
- [ ] Runs on all 3 OSes in CI with no flakes over 20 repeated runs (`--repeat` job weekly)

##### CORE-028: Steering queue (and follow-up queue)

**Sprint:** 3 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-026

`agent.steer()` injects a user message at the next turn boundary; `agent.followUp()` runs after the agent would stop. Follow-up is should-have and can be cut.

**Acceptance criteria**

- [ ] Steer during streaming → injected after current tool batch, before next provider call; current tool calls not skipped
- [ ] Multiple steers injected in order in one boundary (mode `all`); `queue_update` emitted on enqueue and drain
- [ ] Steer while idle starts a run
- [ ] Injected messages have `origin: steer` and normal message events; persisted like other messages
- [ ] Abort clears neither queue; `clearQueues()` exists (documented)
- [ ] (Should) `followUp()` processed only when no tool calls and no steering remain

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI | **Can render** live bash output (`tool_execution_update`), and **can wire** the Esc → `abort()` and type-while-running → `steer()` keybindings. |
| Web UI | Same as TUI, in-process. They should also review abort/steer semantics before the RPC lands. |
| Benchmarking | Abort/timeout semantics are final, so they can design per-task timeouts. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Abort matrix (CORE-027) green on all three OSes, with 20 repeated runs and no flakes
- [ ] No orphaned child processes after any test (global teardown asserts it)
- [ ] ≥ 90% coverage on `src/tools/bash*` and `src/agent/`
- [ ] `docs/events.md` updated with abort and steering sequences
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Process-tree killing on Windows is unreliable (`taskkill` races, Git Bash vs cmd) | Spike on day 1. Grandchild-liveness tests on Windows CI. If Git Bash detection is flaky, use `cmd.exe` and document it. |
| A detached grandchild holds stdout open, so the `exec` promise never settles | Settle on parent exit plus a drain timeout. Dedicated test. |
| Abort races (abort lands between two awaits) leave inconsistent state | Check `signal.aborted` after every await in the loop. `assertConsistent` in every abort test. The matrix covers each stage. |

#### Demo

```bash
node examples/minimal.ts --scenario bash
node examples/minimal.ts --scenario abort   # aborts mid `sleep` with a grandchild, then prints no live PIDs
node examples/minimal.ts --scenario steer
```

---

### Sprint 4: Edit, search, and the headless API

**Sprint goal:** The agent fixes a bug in a temp repo end to end (read → edit → bash) with an exact golden event sequence, and the benchmark teammate can drive it through `runTask`.

**Committed points:** 25 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-029](tickets/CORE-029.md) | Edit engine: exact multi-edit, replaceAll, atomic, BOM/EOL/trailing-newline preservation | 5 | Must-have | CORE-019 |
| [CORE-030](tickets/CORE-030.md) | Edit not-found hints: whitespace/indent mismatch and nearest fuzzy match | 3 | Must-have | CORE-029 |
| [CORE-031](tickets/CORE-031.md) | edit tool: schema, stale check, atomic write, unified diff details | 3 | Must-have | CORE-029, CORE-018, CORE-021 |
| [CORE-032](tickets/CORE-032.md) | grep tool: ripgrep backend + JS fallback, .gitignore, result cap | 5 | Must-have | CORE-024, CORE-019, CORE-011 |
| [CORE-033](tickets/CORE-033.md) | find tool: glob search respecting .gitignore | 3 | Must-have | CORE-032 |
| [CORE-034](tickets/CORE-034.md) | runTask headless API | 3 | Must-have | CORE-026, CORE-031 |
| [CORE-035](tickets/CORE-035.md) | Integration test: read → edit → bash in a temp repo with golden event sequence | 3 | Must-have | CORE-034 |

#### Tickets

##### CORE-029: Edit engine: exact multi-edit, replaceAll, atomic, BOM/EOL/trailing-newline preservation

**Sprint:** 4 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-019

Pure function `applyEdits(original: string, edits) → {ok, content, changes} | {ok:false, error}` with no I/O. All matching is against the original content.

**Acceptance criteria**

- [ ] BOM detected, stripped for matching, restored on output
- [ ] EOL detected (LF / CRLF / majority for mixed); `oldText`/`newText` normalized to LF for matching; output re-encoded with the file's EOL; mixed files: unchanged lines keep their original ending
- [ ] Trailing newline presence preserved exactly (both directions)
- [ ] 0 matches → not-found error (hint via CORE-030); >1 match without `replaceAll` → error with count and line numbers
- [ ] Overlapping edits rejected with both edits' indices; empty `oldText` rejected
- [ ] `replaceAll: true` replaces every occurrence and reports the count
- [ ] All-or-nothing: any failing edit → no content change
- [ ] `oldText === newText` → error `no change`
- [ ] Property tests: for random files and edits, round-trip edit→inverse edit restores original bytes (CRLF, BOM, unicode)

##### CORE-030: Edit not-found hints: whitespace/indent mismatch and nearest fuzzy match

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-029

When `oldText` is not found, explain why so the model can fix it in one retry. Never applies a fuzzy match.

**Acceptance criteria**

- [ ] Whitespace-insensitive match (trailing spaces, tabs vs spaces, indentation level) → hint naming the mismatch and the line range
- [ ] Unicode-normalized match (NFKC, smart quotes, dashes, NBSP) → hint naming the differing characters
- [ ] Otherwise nearest window by line-level similarity (≥ 0.6) → hint with line range and a ±3-line excerpt of the actual text
- [ ] Hint search capped (files > 1 MB: whitespace hint only) so it runs < 50 ms on a 10k-line file
- [ ] No candidate → `oldText not found in path; re-read the file`

##### CORE-031: edit tool: schema, stale check, atomic write, unified diff details

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-029, CORE-018, CORE-021

Wire the edit engine into the `edit` tool with file I/O, stale-write protection and UI details. Also back-fill the overwrite diff in `write`.

**Acceptance criteria**

- [ ] Schema: `{path, edits: [{oldText, newText, replaceAll?}] (minItems 1)}`
- [ ] Missing file → isError suggesting `write`; stale file → isError asking to re-read
- [ ] Writes atomically; updates FileStateTracker
- [ ] `details`: `{path, diff (unified, 3 lines context), firstChangedLine, replacements}`; model content is a short summary, not the diff
- [ ] Concurrency `keyed` on realpath
- [ ] Edge tests: CRLF file, BOM file, empty file, no trailing newline, emoji/combining marks, file changed on disk mid-session, path outside cwd

##### CORE-032: grep tool: ripgrep backend + JS fallback, .gitignore, result cap

**Sprint:** 4 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-024, CORE-019, CORE-011

Regex search across files. Uses `rg --json` via `ExecEnv.exec` (argv form) when available; otherwise a JS walker using `ignore` and JS `RegExp`.

**Acceptance criteria**

- [ ] Params: `pattern, path?, glob?, ignoreCase?, literal?, context? (0–5), limit? (default 100, max 1000)`
- [ ] Output grouped by file: `path:line: text`; long lines cut at 500 chars
- [ ] Cap reached → note `[limit reached; narrow the pattern or path]`
- [ ] Both backends pass the same shared test suite (run twice, backend forced via option)
- [ ] `.gitignore` (nested, negations), `.ignore`, and hidden-dir exclusion (`.git`) respected by both backends
- [ ] Invalid regex → isError with the engine's message
- [ ] Binary files skipped by both
- [ ] Concurrency `shared`

##### CORE-033: find tool: glob search respecting .gitignore

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-032

Glob file search via `rg --files --glob` or the JS walker + `picomatch`.

**Acceptance criteria**

- [ ] Params: `pattern, path?, limit? (default 1000)`; results relative to search root, sorted
- [ ] `**/*.ts`, `src/**`, brace and negation globs behave identically on both backends (shared suite)
- [ ] Respects `.gitignore`; does not descend into `.git` or `node_modules` when ignored
- [ ] Windows: results use `/` separators for model consistency (decision recorded)
- [ ] Concurrency `shared`

##### CORE-034: runTask headless API

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `headless` · **Depends on:** CORE-026, CORE-031

Implements `runTask` (ARCHITECTURE §3.10) for the benchmark teammate: no UI, collects events, returns metrics.

**Acceptance criteria**

- [ ] Returns `{finalMessage, events, usage, durationMs, toolCallCount, endReason, messages}`; never rejects for agent failures
- [ ] `tools`: `"default"`, `"read-only"` (read/grep/find/ls), or explicit list
- [ ] `timeoutMs` → abort + `endReason: timeout`
- [ ] `onEvent` called live in addition to collection
- [ ] Two concurrent `runTask` calls in different temp dirs do not interfere (separate trackers, envs)
- [ ] Example in `docs/contracts.md` and a test using MockProvider

##### CORE-035: Integration test: read → edit → bash in a temp repo with golden event sequence

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-034

The flagship end-to-end test from the spec.

**Acceptance criteria**

- [ ] Temp dir with `src/math.js` (bug) and a `test.js`; MockProvider script: read file, parallel read of test, edit fix, run `node test.js`, final text
- [ ] Asserts final file bytes exactly
- [ ] Asserts the full event-type sequence against `test/fixtures/sequences/read-edit-bash.txt` (seq/ts normalized)
- [ ] Asserts every event JSON round-trips
- [ ] Runs on all 3 OSes

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Benchmarking | **Can call `runTask` for real** from sprint end. **I need:** their first task suite run against `MockProvider` to validate the result shape. |
| TUI | Can render edit diffs from `details.diff`. |
| Web UI | Can render diffs and grep/find results. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Edit property tests (round trip with CRLF/BOM/unicode) pass
- [ ] grep/find shared suites pass on both backends; CI covers `rg`-present and `rg`-absent legs
- [ ] Integration test CORE-035 green on all three OSes
- [ ] ≥ 90% coverage on `src/tools/`
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Edit correctness: EOL/BOM/trailing-newline bugs silently corrupt files | Pure edit engine with property-based round-trip tests. Byte-exact fixture comparisons. All-or-nothing apply. |
| `rg` and the JS fallback disagree on `.gitignore` edge cases | One shared test suite forced through both backends. Differences are documented or fixed, never ignored. |
| 8-point risk: edit tool scope | Already split into three tickets (029/030/031). If hints slip, ship a simpler 'not found' error and move CORE-030 to Sprint 5. |

#### Demo

```bash
node examples/minimal.ts --scenario fix-bug
node -e "import('@larp/core').then(async ({runTask}) => { /* see docs/contracts.md */ })"
npx vitest run packages/core/test/integration
```

---

### Sprint 5: Sessions and RPC

**Sprint goal:** Sessions persist as append-only JSONL with resume, branch, fork, and list, and an external process can drive the full engine over the JSON-lines RPC.

**Committed points:** 21 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-036](tickets/CORE-036.md) | JSONL session store: header, entries, append-only writer, crash-tolerant reader | 5 | Must-have | CORE-007, CORE-017 |
| [CORE-037](tickets/CORE-037.md) | Session tree: resume, branch, fork, list | 5 | Must-have | CORE-036 |
| [CORE-038](tickets/CORE-038.md) | Agent ↔ session wiring: persist as you go, resume from a session | 3 | Must-have | CORE-037, CORE-026 |
| [CORE-039](tickets/CORE-039.md) | JSON-lines RPC server and larp-rpc bin | 5 | Must-have | CORE-038, CORE-028 |
| [CORE-040](tickets/CORE-040.md) | RPC conformance tests over a real process boundary | 3 | Must-have | CORE-039 |

#### Tickets

##### CORE-036: JSONL session store: header, entries, append-only writer, crash-tolerant reader

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-007, CORE-017

Implement `JsonlSessionStore` and `InMemorySessionStore` per ARCHITECTURE §3.7.

**Acceptance criteria**

- [ ] File layout `$LARP_HOME/sessions/<cwd-slug>/<iso>_<id>.jsonl`; `LARP_HOME` default `~/.larp`
- [ ] Each append is a single write of one full line; writes serialized per session
- [ ] Reader skips a torn final line and reports it via a returned warning, never throws
- [ ] Unknown entry types preserved on read (forward compatibility) and ignored in context building
- [ ] `InMemorySessionStore` passes the same contract test suite
- [ ] Benchmarks: appending 10k entries < 1 s; opening a 50 MB session < 2 s

##### CORE-037: Session tree: resume, branch, fork, list

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-036

Tree operations over `id`/`parentId`: rebuild context along the leaf path, move the leaf to branch, copy a path into a new file to fork, list sessions with summaries.

**Acceptance criteria**

- [ ] `pathTo(entryId)` returns root→entry; `buildContext()` applies the latest compaction on the path
- [ ] `branchFrom(entryId)` appends a `branch` entry; subsequent appends have `parentId` = branch point; reopening the file lands on the new leaf
- [ ] `fork(sessionId, entryId)` creates a new file with header `parentSessionId`, `forkedFromEntryId`, containing the path entries (ids preserved)
- [ ] Branching from a tool-call assistant message whose results are not on the path is rejected (would orphan calls) with a clear error; branching from the matching tool result is allowed
- [ ] `list({cwd, limit})` sorted by `updatedAt` desc, includes `firstUserText` and `name` metadata; reads only the head/tail of each file

##### CORE-038: Agent ↔ session wiring: persist as you go, resume from a session

**Sprint:** 5 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-037, CORE-026

The Agent appends every message, model change and compaction to its `Session` as it happens, and can be constructed from an existing session.

**Acceptance criteria**

- [ ] Each `message_end` is persisted before the next event is emitted (persist-then-emit for messages)
- [ ] Aborted runs persist consistent state (synthetic results included)
- [ ] `Agent.fromSession(session, opts)` restores messages and the last model (via `ModelResolver` if supplied)
- [ ] Session write failure → fatal `error` event and run aborted
- [ ] `agent_start.sessionId` populated

##### CORE-039: JSON-lines RPC server and larp-rpc bin

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `headless` · **Depends on:** CORE-038, CORE-028

Implement `runRpcServer({input, output, providerFactory, modelResolver?})` and the `larp-rpc` bin per ARCHITECTURE §3.10 and `docs/rpc.md`.

**Acceptance criteria**

- [ ] Emits `ready` line on start with `contractVersion` and capabilities
- [ ] All commands in `RpcCommand` implemented; each gets exactly one `response` with matching `id`
- [ ] `prompt` responds immediately with `{runId}`; events streamed as `{type:"event"}` lines
- [ ] Malformed JSON / unknown command → error response, server stays up
- [ ] stdout carries protocol lines only; all logs to stderr
- [ ] `larp-rpc --mock <script.json> --cwd <dir>` works for UI development; `--provider-module <path>` loads a teammate provider exporting `createProvider()`
- [ ] Clean shutdown on `shutdown` command, stdin EOF, or SIGTERM (aborts active run first)

##### CORE-040: RPC conformance tests over a real process boundary

**Sprint:** 5 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-039

Spawn `larp-rpc --mock` as a child process and drive it over stdio. Exported as a reusable conformance suite for the web-UI teammate's client.

**Acceptance criteria**

- [ ] Covers prompt, steer mid-run, abort mid-bash, get_state, list/resume/fork/branch sessions, compact, set_model without resolver (error), shutdown
- [ ] Works on all 3 OSes (Windows line endings in pipes handled)
- [ ] Large event volume test: 10k text deltas arrive in order with no loss

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | **Can drive the engine over RPC** from sprint end (`larp-rpc --mock`). The conformance suite is exported for their client. |
| TUI | **Can build** the session picker, resume, and fork/branch UI. |
| Model selector | **I need:** a `ModelResolver` implementation for `set_model` and for resume-with-model. Not blocking: RPC returns a clear error without one. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Session contract suite passes for the JSONL and in-memory stores
- [ ] RPC conformance suite green on all three OSes
- [ ] `docs/rpc.md` final. `docs/contracts.md` session section updated.
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Session format churn after teammates persist data | `version: 1` header, unknown entries preserved, readers tolerant. Format changes go through the contract-change policy. |
| Branching creates orphaned tool calls | Branch points are validated (CORE-037). `assertConsistent` runs on every built context in tests. |
| Pipe buffering / CRLF on Windows breaks the line protocol | Explicit `\n` framing, a line splitter that strips `\r`, Windows conformance leg. |

#### Demo

```bash
node packages/core/dist/bin/larp-rpc.js --mock examples/scripts/fix-bug.json --cwd /tmp/larp-demo < examples/rpc/session.jsonl
node examples/minimal.ts --scenario resume
```

---

### Sprint 6: Context: compaction, system prompt, extensions

**Sprint goal:** A long session auto-compacts while keeping full history on disk, the system prompt is assembled from AGENTS.md files, and extensions can add, replace, intercept, and transform.

**Committed points:** 20 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-041](tickets/CORE-041.md) | Token estimation and context budget | 2 | Must-have | CORE-014 |
| [CORE-042](tickets/CORE-042.md) | Compaction hook + DigestCompactor default; full history kept on disk | 5 | Must-have | CORE-041, CORE-038 |
| [CORE-043](tickets/CORE-043.md) | SummaryCompactor: LLM-written summary with digest fallback | 3 | Should-have | CORE-042 |
| [CORE-044](tickets/CORE-044.md) | System prompt builder + AGENTS.md discovery | 3 | Must-have | CORE-017, CORE-011 |
| [CORE-045](tickets/CORE-045.md) | Extension API: tools, beforeToolCall, afterToolCall, transformContext, events, prompt | 5 | Must-have | CORE-023, CORE-044, CORE-015 |
| [CORE-046](tickets/CORE-046.md) | docs/extensions.md + example extensions (bash guard, cache-hint demo) | 2 | Should-have | CORE-045 |

#### Tickets

##### CORE-041: Token estimation and context budget

**Sprint:** 6 · **Points:** 2 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-014

Estimate context size before each provider call: last real `usage.inputTokens` + chars/4 for newer messages (images counted at a fixed 1600 tokens).

**Acceptance criteria**

- [ ] `estimateTokens(request)` documented as approximate; within ±25% of a reference tokenizer on fixture conversations (fixture counts committed)
- [ ] `shouldCompact(estimate, model, settings)` uses `contextWindow − max(maxOutputTokens, 16k)` and a configurable threshold
- [ ] Settings: `compaction: {enabled, reserveTokens, keepRecentTokens}`

##### CORE-042: Compaction hook + DigestCompactor default; full history kept on disk

**Sprint:** 6 · **Points:** 5 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-041, CORE-038

Wire the `Compactor` interface into the loop (threshold, `context_overflow` error, manual `compact()`), choose safe cut points, persist a `compaction` entry, and ship the deterministic default.

**Acceptance criteria**

- [ ] Cut point never separates a tool call from its result (property test over random transcripts)
- [ ] `compaction_start`/`compaction_end` events; `compaction` session entry; on-disk history unchanged (all prior entries still present)
- [ ] Context after compaction = `[summary, ...kept]`; next provider request verified via `mock.requests`
- [ ] `context_overflow` provider error → compact + retry once; second overflow → fatal error
- [ ] `DigestCompactor` digest includes user requests, files read/written/edited, commands with exit codes, last assistant text; bounded to `targetTokens`
- [ ] Abort during compaction leaves context and session unchanged
- [ ] Compactor returning `null` → continue without compaction + warning event

##### CORE-043: SummaryCompactor: LLM-written summary with digest fallback

**Sprint:** 6 · **Points:** 3 · **Priority:** Should-have · **Area:** `context` · **Depends on:** CORE-042

A compactor that asks the current provider to summarize the dropped turns using a structured prompt; falls back to the digest on error, abort or over-length output.

**Acceptance criteria**

- [ ] Summary prompt asks for goal, decisions, files touched, open tasks; output capped
- [ ] Uses the same `ModelProvider`; its usage is reported in a `usage` event tagged as compaction
- [ ] Fallback to DigestCompactor on error, with a non-fatal `error` event

##### CORE-044: System prompt builder + AGENTS.md discovery

**Sprint:** 6 · **Points:** 3 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-017, CORE-011

Implement `buildSystemPrompt` per ARCHITECTURE §3.9: base + tool guide + context files + env + extension parts, in a stable order, overridable.

**Acceptance criteria**

- [ ] Loads `$LARP_HOME/AGENTS.md`, then `AGENTS.md` from repo root (nearest `.git` dir or file) down to cwd; no repo → cwd only
- [ ] Each file a separate `SystemPromptPart` with id `agents:<path>`; files > 64 KB truncated with a note
- [ ] Output byte-identical across two calls with the same inputs (caching stability test)
- [ ] `AgentOptions.systemPrompt` accepts a string (replaces base) or a builder (replaces everything)
- [ ] Prompt rebuilt only when tools or context files change (registry `onChange`, mtime check at run start)

##### CORE-045: Extension API: tools, beforeToolCall, afterToolCall, transformContext, events, prompt

**Sprint:** 6 · **Points:** 5 · **Priority:** Must-have · **Area:** `extensions` · **Depends on:** CORE-023, CORE-044, CORE-015

Implement `Extension.setup(api)` and the hook runner per ARCHITECTURE §3.6, with fail-safe error isolation.

**Acceptance criteria**

- [ ] `extensions: Extension[]` option; `setup` awaited in order before the first run
- [ ] `beforeToolCall`: `block` → isError result with reason; `modify` → params re-validated; first block wins
- [ ] `afterToolCall`: shallow field-wise override, chained
- [ ] `transformContext`: chained, receives a clone, can modify system/messages/tools; `AgentOptions.transformContext` runs last
- [ ] Hook throws → fail-safe behaviour per §3.6 + `error{source:hook}` naming the extension
- [ ] `api.tools.replace(bash)` overrides the built-in for subsequent turns
- [ ] Hooks receive the run's AbortSignal

##### CORE-046: docs/extensions.md + example extensions (bash guard, cache-hint demo)

**Sprint:** 6 · **Points:** 2 · **Priority:** Should-have · **Area:** `docs` · **Depends on:** CORE-045

Document the extension API and ship two example extensions as tests: one that blocks dangerous bash commands, one that marks the last system part with a cache breakpoint.

**Acceptance criteria**

- [ ] `docs/extensions.md` covers every hook with an example
- [ ] `examples/extensions/bash-guard.ts` blocks `rm -rf /` patterns (test)
- [ ] `examples/extensions/cache-breakpoints.ts` sets `cacheHint` on system/tools; test asserts provider received it

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Caching | **Moves to the extension API** (`transformContext` via `Extension`). **I need:** their breakpoint extension tested against compaction, since compaction changes the prefix. |
| Model selector | **I need:** `context_overflow` error codes mapped correctly in their adapters (needed for overflow-compaction). |
| TUI / Web UI | Can show compaction events and context usage. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Compaction property test (no split tool pairs) passes
- [ ] System-prompt stability test (byte-identical rebuilds) passes
- [ ] Extension hook failure-isolation tests pass
- [ ] `docs/extensions.md` committed
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Context-limit handling: token estimates are off, so overflow happens anyway | Use real `usage` when available. Conservative reserve. Overflow error → compact and retry once. |
| Compaction invalidates the caching teammate's breakpoints | Coordinate in week 1. The summary goes after the stable prefix (system + tools), so only the message tail changes. |
| Extension API grows beyond the spec | Only the five hook kinds in the spec. Other requests go to the backlog. |

#### Demo

```bash
node examples/minimal.ts --scenario long-session   # prints compaction_start/end, then the session file line count
node examples/minimal.ts --scenario extensions
```

---

### Sprint 7: Hardening and release candidate

**Sprint goal:** `@larp/core@1.0.0-rc.1` is tagged, with ≥ 90% coverage on tools and agent, complete docs, measured performance, and every teammate confirming their integration on the RC.

**Committed points:** 19 (+6 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-047](tickets/CORE-047.md) | Coverage push: ≥90% on tools/ and agent/ | 3 | Must-have | CORE-045 |
| [CORE-048](tickets/CORE-048.md) | Cross-platform hardening | 3 | Must-have | CORE-040 |
| [CORE-049](tickets/CORE-049.md) | Performance pass: large files, huge outputs, event throughput | 3 | Should-have | CORE-040 |
| [CORE-050](tickets/CORE-050.md) | Docs pass: README, contracts.md, events.md, rpc.md, TSDoc completeness | 3 | Must-have | CORE-045 |
| [CORE-051](tickets/CORE-051.md) | Release candidate 1.0.0-rc.1 | 2 | Must-have | CORE-047, CORE-048, CORE-050 |
| [CORE-052](tickets/CORE-052.md) | Bug-bash buffer | 5 | Must-have | none |
| [CORE-053](tickets/CORE-053.md) | DockerExecEnv reference implementation (spike) | 3 | Nice-to-have | CORE-024 |
| [CORE-054](tickets/CORE-054.md) | Provider recorder: capture real provider streams into MockProvider scripts | 2 | Nice-to-have | CORE-008 |
| [CORE-055](tickets/CORE-055.md) | CLAUDE.md fallback for context files | 1 | Nice-to-have | CORE-044 |

#### Tickets

##### CORE-047: Coverage push: ≥90% on tools/ and agent/

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-045

Close coverage gaps found by the report; add tests for uncovered branches rather than excluding them.

**Acceptance criteria**

- [ ] Coverage thresholds enforced in CI: 90% lines and branches for `src/tools/**`, `src/agent/**`; 80% global
- [ ] Any `/* v8 ignore */` has a comment justifying it; fewer than 10 in total

##### CORE-048: Cross-platform hardening

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-040

Fix platform issues found during the sprints and add regression tests.

**Acceptance criteria**

- [ ] Windows: long paths, UNC paths refused or handled, case-insensitive realpath comparison in tracker and outside-cwd checks
- [ ] macOS: `/private/var` vs `/var` temp-dir realpath handled
- [ ] No test skipped on any OS without a linked issue

##### CORE-049: Performance pass: large files, huge outputs, event throughput

**Sprint:** 7 · **Points:** 3 · **Priority:** Should-have · **Area:** `perf` · **Depends on:** CORE-040

Measure and fix hot spots. Record results in `docs/perf.md`.

**Acceptance criteria**

- [ ] read of a 100 MB file with offset near the end streams lines (no full-file string) and completes < 1 s
- [ ] 50k events/s through EventBus to 3 subscribers on CI hardware
- [ ] Memory stays < 200 MB during the 1 M-line bash test
- [ ] `docs/perf.md` with numbers and the scripts to reproduce

##### CORE-050: Docs pass: README, contracts.md, events.md, rpc.md, TSDoc completeness

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `docs` · **Depends on:** CORE-045

Make the docs match the code. Add a TSDoc completeness check.

**Acceptance criteria**

- [ ] Script `npm run docs:check` fails if any exported symbol lacks TSDoc
- [ ] Every example in docs is executed in a test (doc snippets extracted and type-checked)
- [ ] README: quick start, architecture link, teammate integration guide

##### CORE-051: Release candidate 1.0.0-rc.1

**Sprint:** 7 · **Points:** 2 · **Priority:** Must-have · **Area:** `release` · **Depends on:** CORE-047, CORE-048, CORE-050

Cut the RC that teammates pin to.

**Acceptance criteria**

- [ ] `npm pack` contents reviewed (no tests/fixtures shipped except `./testing`)
- [ ] `CHANGELOG.md` + `CONTRACTS_CHANGELOG.md` updated; `CONTRACT_VERSION` = 1.0.0
- [ ] Each teammate confirms their integration runs against the RC
- [ ] Tag `core-v1.0.0-rc.1`

##### CORE-052: Bug-bash buffer

**Sprint:** 7 · **Points:** 5 · **Priority:** Must-have · **Area:** `release` · **Depends on:** none

Reserved capacity for issues raised by teammates during integration. Unused points go to nice-to-haves.

**Acceptance criteria**

- [ ] All bugs labelled `integration` triaged; P0/P1 fixed or explicitly deferred with teammate sign-off

##### CORE-053: DockerExecEnv reference implementation (spike)

**Sprint:** 7 · **Points:** 3 · **Priority:** Nice-to-have · **Area:** `exec` · **Depends on:** CORE-024

Prove the `ExecEnv` seam by running all tools inside a container via `docker exec`. Not shipped as stable.

**Acceptance criteria**

- [ ] All tool unit suites pass against DockerExecEnv on Linux CI (optional job)
- [ ] No tool code changed to make it work (proves the abstraction)

##### CORE-054: Provider recorder: capture real provider streams into MockProvider scripts

**Sprint:** 7 · **Points:** 2 · **Priority:** Nice-to-have · **Area:** `testing` · **Depends on:** CORE-008

A wrapper `ModelProvider` that records events to a JSON script, so bugs found with real models become deterministic tests.

**Acceptance criteria**

- [ ] `recordProvider(inner, path)` writes a script `MockProvider.fromFile` can replay
- [ ] Secrets (API keys in metadata) never written

##### CORE-055: CLAUDE.md fallback for context files

**Sprint:** 7 · **Points:** 1 · **Priority:** Nice-to-have · **Area:** `context` · **Depends on:** CORE-044

Load `CLAUDE.md` where no `AGENTS.md` exists in a directory, for repos that only have that file.

**Acceptance criteria**

- [ ] Option `contextFileNames` default `["AGENTS.md", "CLAUDE.md"]`, first match per directory wins

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| All teammates | **I need:** an integration run against the RC by mid-sprint, with bugs filed under the `integration` label. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `npm run check` and `npm test` green on Linux, macOS, Windows
- [ ] Coverage thresholds enforced in CI
- [ ] `npm run docs:check` passes
- [ ] All teammates signed off on the RC
- [ ] SPRINT_PLAN retro section written
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Integration bugs pile up in the final week | 5-point bug-bash buffer. Nice-to-haves are dropped first. |
| Late breaking contract change requested | Policy: breaking changes after RC need agreement from every affected teammate, or wait until 1.1 |

#### Demo

```bash
npm run check && npm run test:coverage
npm run docs:check
npm pack --workspace @larp/core --dry-run
node examples/minimal.ts --scenario fix-bug
```

---

## 3. Ticket dependency graph

Solid arrows mean "must finish first". Nodes are grouped by sprint.

```mermaid
flowchart LR
  subgraph S0["Sprint 0: Setup and contracts"]
    CORE001["CORE-001<br/>Monorepo scaffold"]
    CORE002["CORE-002<br/>Tooling"]
    CORE003["CORE-003<br/>CI"]
    CORE004["CORE-004<br/>Contracts: JSON types, messages, c"]
    CORE005["CORE-005<br/>Contracts: ModelProvider, ModelInf"]
    CORE006["CORE-006<br/>Contracts: AgentEvent union + docs"]
    CORE007["CORE-007<br/>Contracts: tools, ExecEnv, extensi"]
    CORE008["CORE-008<br/>MockProvider"]
    CORE009["CORE-009<br/>Contract freeze"]
  end
  subgraph S1["Sprint 1: Agent loop"]
    CORE010["CORE-010<br/>EventBus"]
    CORE011["CORE-011<br/>ToolRegistry"]
    CORE012["CORE-012<br/>Tool argument validation"]
    CORE013["CORE-013<br/>Stream assembler"]
    CORE014["CORE-014<br/>Agent loop"]
    CORE015["CORE-015<br/>Agent public API"]
    CORE016["CORE-016<br/>examples/minimal.ts"]
  end
  subgraph S2["Sprint 2: Execution environment, file tools, and parallel execution"]
    CORE017["CORE-017<br/>LocalExecEnv"]
    CORE018["CORE-018<br/>FileStateTracker"]
    CORE019["CORE-019<br/>Truncation utilities"]
    CORE020["CORE-020<br/>read tool"]
    CORE021["CORE-021<br/>write tool"]
    CORE022["CORE-022<br/>ls tool"]
    CORE023["CORE-023<br/>Parallel tool execution with share"]
  end
  subgraph S3["Sprint 3: Bash, abort, and steering"]
    CORE024["CORE-024<br/>ExecEnv.exec + process-tree kill o"]
    CORE025["CORE-025<br/>bash tool"]
    CORE026["CORE-026<br/>Abort semantics across the whole l"]
    CORE027["CORE-027<br/>Abort test matrix at every loop st"]
    CORE028["CORE-028<br/>Steering queue"]
  end
  subgraph S4["Sprint 4: Edit, search, and the headless API"]
    CORE029["CORE-029<br/>Edit engine"]
    CORE030["CORE-030<br/>Edit not-found hints"]
    CORE031["CORE-031<br/>edit tool"]
    CORE032["CORE-032<br/>grep tool"]
    CORE033["CORE-033<br/>find tool"]
    CORE034["CORE-034<br/>runTask headless API"]
    CORE035["CORE-035<br/>Integration test"]
  end
  subgraph S5["Sprint 5: Sessions and RPC"]
    CORE036["CORE-036<br/>JSONL session store"]
    CORE037["CORE-037<br/>Session tree"]
    CORE038["CORE-038<br/>Agent ↔ session wiring"]
    CORE039["CORE-039<br/>JSON-lines RPC server and larp-rpc"]
    CORE040["CORE-040<br/>RPC conformance tests over a real "]
  end
  subgraph S6["Sprint 6: Context: compaction, system prompt, extensions"]
    CORE041["CORE-041<br/>Token estimation and context budge"]
    CORE042["CORE-042<br/>Compaction hook + DigestCompactor "]
    CORE043["CORE-043<br/>SummaryCompactor"]:::should
    CORE044["CORE-044<br/>System prompt builder + AGENTS.md "]
    CORE045["CORE-045<br/>Extension API"]
    CORE046["CORE-046<br/>docs/extensions.md + example exten"]:::should
  end
  subgraph S7["Sprint 7: Hardening and release candidate"]
    CORE047["CORE-047<br/>Coverage push"]
    CORE048["CORE-048<br/>Cross-platform hardening"]
    CORE049["CORE-049<br/>Performance pass"]:::should
    CORE050["CORE-050<br/>Docs pass"]
    CORE051["CORE-051<br/>Release candidate 1.0.0-rc.1"]
    CORE052["CORE-052<br/>Bug-bash buffer"]
    CORE053["CORE-053<br/>DockerExecEnv reference implementa"]:::nice
    CORE054["CORE-054<br/>Provider recorder"]:::nice
    CORE055["CORE-055<br/>CLAUDE.md fallback for context fil"]:::nice
  end
  CORE001 --> CORE002
  CORE002 --> CORE003
  CORE001 --> CORE004
  CORE004 --> CORE005
  CORE004 --> CORE006
  CORE004 --> CORE007
  CORE005 --> CORE007
  CORE005 --> CORE008
  CORE004 --> CORE009
  CORE005 --> CORE009
  CORE006 --> CORE009
  CORE007 --> CORE009
  CORE008 --> CORE009
  CORE006 --> CORE010
  CORE007 --> CORE011
  CORE011 --> CORE012
  CORE008 --> CORE013
  CORE010 --> CORE013
  CORE012 --> CORE014
  CORE013 --> CORE014
  CORE014 --> CORE015
  CORE015 --> CORE016
  CORE007 --> CORE017
  CORE017 --> CORE018
  CORE001 --> CORE019
  CORE017 --> CORE020
  CORE018 --> CORE020
  CORE019 --> CORE020
  CORE011 --> CORE020
  CORE017 --> CORE021
  CORE018 --> CORE021
  CORE011 --> CORE021
  CORE017 --> CORE022
  CORE011 --> CORE022
  CORE014 --> CORE023
  CORE017 --> CORE024
  CORE024 --> CORE025
  CORE019 --> CORE025
  CORE011 --> CORE025
  CORE023 --> CORE026
  CORE025 --> CORE026
  CORE026 --> CORE027
  CORE026 --> CORE028
  CORE019 --> CORE029
  CORE029 --> CORE030
  CORE029 --> CORE031
  CORE018 --> CORE031
  CORE021 --> CORE031
  CORE024 --> CORE032
  CORE019 --> CORE032
  CORE011 --> CORE032
  CORE032 --> CORE033
  CORE026 --> CORE034
  CORE031 --> CORE034
  CORE034 --> CORE035
  CORE007 --> CORE036
  CORE017 --> CORE036
  CORE036 --> CORE037
  CORE037 --> CORE038
  CORE026 --> CORE038
  CORE038 --> CORE039
  CORE028 --> CORE039
  CORE039 --> CORE040
  CORE014 --> CORE041
  CORE041 --> CORE042
  CORE038 --> CORE042
  CORE042 --> CORE043
  CORE017 --> CORE044
  CORE011 --> CORE044
  CORE023 --> CORE045
  CORE044 --> CORE045
  CORE015 --> CORE045
  CORE045 --> CORE046
  CORE045 --> CORE047
  CORE040 --> CORE048
  CORE040 --> CORE049
  CORE045 --> CORE050
  CORE047 --> CORE051
  CORE048 --> CORE051
  CORE050 --> CORE051
  CORE024 --> CORE053
  CORE008 --> CORE054
  CORE044 --> CORE055
  classDef should stroke-dasharray: 5 5
  classDef nice stroke-dasharray: 2 2,opacity:0.7
```

**Critical path** (49 points): CORE-001 → CORE-004 → CORE-005 → CORE-007 → CORE-011 → CORE-012 → CORE-014 → CORE-023 → CORE-026 → CORE-038 → CORE-039 → CORE-040 → CORE-048 → CORE-051

## 4. Contract-change policy

The teammate-facing contracts are everything exported from `@larp/core/contracts`, plus the event semantics in
`docs/events.md`, the RPC protocol in `docs/rpc.md`, and the session file format. They freeze at `0.1.0` at the end of
Sprint 0.

**Versioning.** `@larp/core` uses semver, and `CONTRACT_VERSION` is exported and sent in `agent_start` and the RPC
`ready` line, so a mismatch is visible at runtime.

| Change | Examples | Version bump (pre-1.0 / post-1.0) | Process |
|---|---|---|---|
| Clarification | Doc wording, an ordering rule that was always true | none | PR + note in channel |
| Additive | New optional field, new event type, new RPC command, new error code | minor (0.x.0 / 1.x.0) | PR with a `CONTRACTS_CHANGELOG.md` entry. Consumers must ignore unknown event types and fields (stated in contracts.md since 0.1.0). |
| Breaking | Rename/remove a field, change meaning, make an optional field required, change ordering guarantees | minor while 0.x (0.x → 0.x+1), **major** after 1.0 | RFC (below) |

**RFC process for breaking changes**

1. Open a GitHub issue with the `contract-change` label using the template: motivation, before/after types, affected
   teammates, migration steps, proposed version.
2. Every affected teammate approves on the issue. Silence for 2 working days counts as approval only for teammates not
   listed as affected.
3. Land it with a **one-sprint deprecation window** where possible: the old and new shapes coexist (e.g. both fields
   emitted), the old one is marked `@deprecated` in TSDoc, and it is removed in the next sprint's release.
4. Every merge to `contracts/` requires a `CONTRACTS_CHANGELOG.md` entry (CI check: a diff under
   `src/contracts/` without a changelog diff fails).
5. Announce in the team channel with the changelog entry and the version.

**Freeze windows.** No breaking changes in the last 2 days of a sprint, and none after `1.0.0-rc.1` without every
teammate's agreement.

## 5. Integration milestone schedule

| When (end of) | Teammate | What they can do for real |
|---|---|---|
| Sprint 0 | All | Code against frozen contracts. Model selector implements `ModelProvider`. TUI/web UI render **recorded fixture streams**. Caching designs against `CacheHint`. |
| Sprint 1 | TUI | Render **live events** from `Agent` + `MockProvider` |
| Sprint 1 | Caching | Use `transformContext` and verify hints reach the provider via `MockProvider.requests` |
| Sprint 1 | Model selector | Run their real provider through `Agent` (text + tool calls) |
| Sprint 2 | TUI / Web UI | Render real file-tool results and parallel tool calls |
| Sprint 3 | TUI / Web UI | Live bash output, abort (Esc), steering (type while running) |
| **Sprint 4** | **Benchmarking** | **Call `runTask`** with all 7 tools on real repos |
| **Sprint 5** | **Web UI** | **Drive the engine over the JSON-lines RPC** (`larp-rpc`) |
| Sprint 5 | TUI | Session list, resume, branch/fork |
| Sprint 6 | Caching | Ship as an `Extension`; validate against compaction |
| Sprint 6 | All | Extensions API stable (e.g. sandboxed bash override) |
| Sprint 7 | All | Pin `1.0.0-rc.1` |

## 6. Project risk register

| # | Risk | Likelihood | Impact | Mitigation | Owner / trigger |
|---|---|---|---|---|---|
| R1 | **Edit tool correctness**: EOL/BOM/trailing-newline or multi-edit bugs silently corrupt user files | Medium | High | Pure edit engine. Property-based round trips. Byte-exact fixtures. All-or-nothing apply. Stale-write check. Never apply fuzzy matches. | Core. Any corruption bug is P0. |
| R2 | **Process-tree killing on Windows**: orphans, hangs, `taskkill` races | High | High | Day-1 spike in Sprint 3. Grandchild-liveness tests on Windows CI. Settle on parent exit + drain timeout. Fall back to `cmd.exe`. | Core. Flaky Windows test 2× = stop and investigate. |
| R3 | **Context-limit handling**: estimates wrong, overflow mid-task, compaction breaks tool pairs or cache prefix | Medium | High | Real usage over estimates. Conservative reserve. Compact + retry on `context_overflow`. Property test on cut points. Coordinate with caching. | Core + caching |
| R4 | **Contract churn** after freeze blocks or breaks five teammates | Medium | High | Early review (Sprint 0 days 2–4). Additive-first design. `CONTRACT_VERSION` handshake. RFC + deprecation window. | Core |
| R5 | **Abort races** leave orphaned tool calls or a wedged agent | Medium | High | One controller per run. Check after every await. `assertConsistent` everywhere. Stage-by-stage matrix. | Core |
| R6 | **ripgrep vs JS fallback divergence** | Medium | Medium | One shared suite through both backends. CI legs with and without `rg`. | Core |
| R7 | **Event volume** overwhelms web UI socket or slow consumers | Low | Medium | Bash update coalescing. Per-consumer buffers. Throughput benchmark (CORE-049). | Core + web UI |
| R8 | **Non-JSON-safe data** in `details` (Errors, Buffers, undefined) breaks the web UI | Medium | Medium | `JsonValue` typing on `details`. Dev-mode round-trip assertion on every event. | Core |
| R9 | **Scope creep** from teammates (MCP, sub-agents, skills…) | High | Medium | Non-goals list. Requests go to the backlog or become extensions. | Core |
| R10 | **Flaky timing tests** on CI | Medium | Medium | Latches and injectable clocks instead of sleeps. Weekly 20× repeat job. | Core |
| R11 | **Dependency risk** (supply chain, size) | Low | Medium | Four small runtime deps, all justified. Lockfile. `npm audit` in CI. | Core |
| R12 | **Node type-stripping limits** for examples (no enums, param properties) | Low | Low | `erasableSyntaxOnly` in tsconfig catches it at typecheck. | Core |

## 7. Velocity assumptions and scope cuts

- **Planned velocity: 23 points/sprint**, for one developer working with Claude. Sprint 0 is planned at 27 on
  purpose: contracts unblock five people. If it runs over, CORE-003 (CI) may finish on Sprint 1 day 1. The contract
  tickets may not slip.
- After Sprint 1, velocity is re-measured. If actual < 20, apply cuts in the order below before moving any must-have.
- Each sprint keeps ~10% slack inside the estimates. Sprint 7 has an explicit 5-point bug buffer.

**Cut order (first to go → last)**

1. Nice-to-have: CORE-055 (CLAUDE.md fallback), CORE-054 (provider recorder), CORE-053 (DockerExecEnv spike)
2. Should-have: CORE-049 (perf pass → only measure, don't optimize), CORE-046 (extension examples → docs only),
   CORE-043 (SummaryCompactor → digest only), follow-up queue part of CORE-028
3. Reduce must-have scope without dropping a ticket: CORE-030 hints → whitespace-only. CORE-032/033 JS fallback →
   files only, no nested `.gitignore` negation. CORE-040 → no 10k-event volume test.
4. Only then move a must-have ticket to a later sprint, and announce any milestone in §5 that moves.

**Never cut:** contracts freeze (Sprint 0), abort consistency, stale-write protection, atomic writes, edit preservation
of EOL/BOM, cross-platform CI.

**Priority summary**

| Priority | Tickets | Points |
|---|---|---|
| Must-have | 49 | 171 |
| Should-have | 3 | 8 |
| Nice-to-have | 3 | 6 |

## 8. Progress log

Updated at the end of each sprint: done, slipped, re-estimates, velocity.

| Sprint | Planned | Done | Slipped | Notes |
|---|---|---|---|---|
| 0 | 27 | – | – | not started |
