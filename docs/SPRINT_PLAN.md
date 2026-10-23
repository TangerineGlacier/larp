# L.A.R.P. core engine: sprint plan

Owner: core engine (`core/`) · Sprint length: 1 week · Team: one developer + Claude · Status: **Draft for Phase 0 review**

Companion docs: [`ARCHITECTURE.md`](ARCHITECTURE.md) · tickets in [`tickets/`](tickets/) (one GitHub-issue-ready file per ticket).

## 1. Overview

8 sprints (0–7), 56 tickets, **191 points** in total (175 must-have). Planned velocity: **24 points/sprint** (see §7).

| Sprint | Name | Goal (short) | Points | Must / Should / Nice |
|---|---|---|---|---|
| 0 | Setup and contracts | Contracts frozen at core/v0.1.0; CI green on 3 OSes | 30 | 30 / 0 / 0 |
| 1 | Agent loop | Multi-turn loop + event stream on MockProvider; Bubble Tea bridge | 25 | 23 / 2 / 0 |
| 2 | Execution environment, file tools, and parallel execution | Real file I/O, stale-write safety, parallel tools | 24 | 24 / 0 / 0 |
| 3 | Bash, abort, and steering | Shell commands, cancel anywhere, steering | 21 | 21 / 0 / 0 |
| 4 | Edit, search, and the headless API | Agent fixes a bug end to end; RunTask ships | 25 | 25 / 0 / 0 |
| 5 | Sessions and RPC | Resume/branch/fork; engine drivable over RPC | 21 | 21 / 0 / 0 |
| 6 | Context: compaction, system prompt, extensions | Auto-compaction, AGENTS.md prompt, extension hooks | 20 | 15 / 5 / 0 |
| 7 | Hardening and release candidate | core/v1.0.0-rc.1 tagged; coverage and docs complete | 25 | 16 / 3 / 6 |

## 2. Sprints

### Sprint 0: Setup and contracts

**Sprint goal:** The Go workspace builds, lints and tests on three OSes, and every teammate-facing contract is frozen and tagged `core/v0.1.0`, with a working `MockProvider` and recorded event fixtures.

**Committed points:** 30 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-001](tickets/CORE-001.md) | Go workspace scaffold: go.work, core module, package skeleton | 2 | Must-have | none |
| [CORE-002](tickets/CORE-002.md) | Tooling: golangci-lint v2, gofumpt, layering + no-`any` checks, coverage gate, `make check` | 3 | Must-have | CORE-001 |
| [CORE-003](tickets/CORE-003.md) | CI: GitHub Actions on Linux, macOS, Windows | 2 | Must-have | CORE-002 |
| [CORE-004](tickets/CORE-004.md) | Contracts: messages, sealed content blocks, Usage, CacheHint, JSON codecs | 5 | Must-have | CORE-001 |
| [CORE-005](tickets/CORE-005.md) | Contracts: Provider, ModelInfo, Request, ProviderEvent, provider registry | 3 | Must-have | CORE-004 |
| [CORE-006](tickets/CORE-006.md) | Contracts: Event union + docs/events.md + fixture streams | 3 | Must-have | CORE-004 |
| [CORE-007](tickets/CORE-007.md) | Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC | 5 | Must-have | CORE-004, CORE-005 |
| [CORE-008](tickets/CORE-008.md) | MockProvider: scripted responses, tool calls, errors, delays, pause points | 5 | Must-have | CORE-005 |
| [CORE-009](tickets/CORE-009.md) | Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, tag core/v0.1.0 | 2 | Must-have | CORE-004, CORE-005, CORE-006, CORE-007, CORE-008 |

#### Tickets

##### CORE-001: Go workspace scaffold: go.work, core module, package skeleton

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** none

Create the Go workspace and the `core` module with every package from ARCHITECTURE §2 as a compiling skeleton (a `doc.go` with a package doc comment). Wire `examples/minimal` and `cmd/larp-rpc` as buildable `main` packages that use Charm (Lip Gloss, Fang) from day one.

**Acceptance criteria**

- [ ] `go.work` at the repo root with `use ./core`; `core/go.mod` module `github.com/sreevatsansridhar/larp/core`, `go 1.26.0`
- [ ] Every package in ARCHITECTURE §2 exists with a `doc.go` package comment; `go build ./...` and `go vet ./...` pass
- [ ] `contract.ContractVersion` constant exists (`0.0.0` until CORE-009)
- [ ] `go run ./examples/minimal` prints a Lip Gloss-styled banner with the contract version; `go run ./cmd/larp-rpc --help` renders via Fang
- [ ] Engine packages import no `charm.land/...` module (checked with `go list -deps`)
- [ ] `.gitignore`, `.gitattributes` (LF; byte-exact `testdata/`), `.editorconfig`, `Makefile` with `build`/`run-example` targets committed

##### CORE-002: Tooling: golangci-lint v2, gofumpt, layering + no-`any` checks, coverage gate, `make check`

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** CORE-001

Lint/format config and the scripts every later ticket relies on. Enforce the layering rule with `depguard`, doc comments with `revive`, and add two Go tests that guard architecture: an import-graph test and an AST test that rejects `any`/`interface{}` as a value type in exported APIs.

**Acceptance criteria**

- [ ] `.golangci.yml` (v2): gofumpt + goimports formatters; linters incl. govet, staticcheck, errcheck, revive (`exported`), depguard, gocritic, errorlint, bodyclose
- [ ] depguard: `tool/...` cannot import `os`, `os/exec`, `syscall`; `contract` may import only stdlib; only `teabridge`, `cmd/...`, `examples/...` may import `charm.land/...` (each rule proven by a deliberately failing fixture run in the test)
- [ ] `internal/archtest`: import-graph test and no-`any` AST test, both in `go test ./...`
- [ ] `make check` = gofumpt check + golangci-lint + `go vet` + `go build ./...`; `make test` = `go test -race ./...`; `make cover` runs `internal/cmd/covercheck` with per-package thresholds (gates enabled per package as code lands)
- [ ] `larptest.VerifyNoLeaks(m)` helper wraps goleak for `TestMain`
- [ ] README "Developing" section lists the commands and the Go version

##### CORE-003: CI: GitHub Actions on Linux, macOS, Windows

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `infra` · **Depends on:** CORE-002

One workflow: lint once (Linux), then build + `go test -race` + coverage on ubuntu, macOS and Windows, for the minimum Go (1.26) and `stable`. ripgrep is installed on one leg only so both grep/find backends are exercised.

**Acceptance criteria**

- [ ] `.github/workflows/ci.yml` on push and pull_request; `actions/setup-go` with `go-version-file: core/go.mod` plus a `stable` leg
- [ ] golangci-lint-action job on ubuntu; build/test matrix {ubuntu, macos, windows}
- [ ] ripgrep installed on ubuntu, absent on macOS (comment explains why)
- [ ] `git config --global core.autocrlf false` before checkout on Windows
- [ ] Coverage profile uploaded as an artifact; `covercheck` gate runs on ubuntu
- [ ] Weekly scheduled job runs flaky-prone suites with `-count=20`

##### CORE-004: Contracts: messages, sealed content blocks, Usage, CacheHint, JSON codecs

**Sprint:** 0 · **Points:** 5 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-001

The provider-neutral message format (ARCHITECTURE §3.1) as sealed interfaces with `"type"`-discriminated JSON, plus `Blocks`/`Messages` slice types that decode themselves. This is the lingua franca for all six workstreams.

**Acceptance criteria**

- [ ] Types: `CacheHint`, `Block` (+ `TextBlock`, `ImageBlock`, `ThinkingBlock`, `ToolCallBlock`), `Blocks`, `Message` (+ `UserMessage`, `AssistantMessage`, `ToolResultMessage`), `Messages`, `Role`, `Origin`, `StopReason`, `Usage`, `Cost`
- [ ] Marker methods are unexported so no outside package can add variants
- [ ] `MarshalJSON`/`UnmarshalJSON` round-trip every variant; unknown `type` → descriptive error
- [ ] Golden fixtures `contract/testdata/messages/*.json` cover every block type and round-trip byte-for-byte (after canonical formatting)
- [ ] Every block and message has an optional `Cache *CacheHint`; doc comment states core never interprets it
- [ ] Go fuzz test `FuzzMessageRoundTrip` never panics

##### CORE-005: Contracts: Provider, ModelInfo, Request, ProviderEvent, provider registry

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004

The provider interface the model-selector teammate implements (ARCHITECTURE §3.2): channel-based stream, event protocol, error codes, retry events, model metadata (context window, max output, image/thinking support, pricing), and a `database/sql`-style registry.

**Acceptance criteria**

- [ ] `Provider`, `ModelInfo`, `ModelPricing`, `ToolSpec`, `SystemPart`, `ThinkingLevel`, `Request`, `ProviderEvent` (+ 10 variants), `ProviderError`, `ErrorCode` exported with doc comments
- [ ] `Stream` doc comment states the contract: exactly one terminal event, then close; honour ctx; never panic for request/model failures; `Index` semantics
- [ ] `RegisterProvider(name, Factory)` / `OpenProvider(name, model)` / `Providers()`; duplicate registration panics (like `sql.Register`)
- [ ] `docs/contracts.md` "Writing a provider" section with an annotated event sequence for text + 2 tool calls
- [ ] Model-selector teammate approved (link to PR review)

##### CORE-006: Contracts: Event union + docs/events.md + fixture streams

**Sprint:** 0 · **Points:** 3 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004

Define every engine event (ARCHITECTURE §3.3) with `EventMeta{Seq, TS, RunID}`, the ordering guarantees, and recorded fixture streams so the TUI and web UI can build before the loop exists.

**Acceptance criteria**

- [ ] `Event` sealed interface + one struct per event type; `EventType` constants; `UnmarshalEvent`
- [ ] `docs/events.md`: every event with when it fires, fields, example JSON, and the §3.3 ordering rules
- [ ] `larptest/testdata/streams/*.jsonl` (embedded with `go:embed`): text reply, parallel tools, bash streaming, abort mid-tool, provider error; `larptest.FixtureStream(name) []contract.Event`
- [ ] Round-trip test over all fixture events
- [ ] TUI and web-UI teammates reviewed `events.md` (blocking for freeze)

##### CORE-007: Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC

**Sprint:** 0 · **Points:** 5 · **Priority:** Must-have · **Area:** `contracts` · **Depends on:** CORE-004, CORE-005

Remaining interfaces (ARCHITECTURE §3.4–3.10), types only: `Tool`, `ToolSpec`, `ToolResult`, `ToolContext`, `ToolUpdate`, `Concurrency`, `FileTracker`, `ExecEnv`, `Extension`/`ExtensionAPI` and hook func types, `Session`/`SessionStore`/`SessionEntry` variants, `Compactor`, `TaskOptions`/`TaskResult`, RPC line types.

**Acceptance criteria**

- [ ] All types exported from `contract` with doc comments
- [ ] `SessionEntry` sealed union incl. `UnknownEntry` that preserves raw JSON
- [ ] `docs/rpc.md` drafted with every command/response and an example transcript
- [ ] Benchmark teammate approved `TaskOptions`/`TaskResult`; web-UI teammate approved RPC; caching teammate approved `TransformContextHook` + `CacheHint`
- [ ] `contract` still imports only the standard library (archtest)

##### CORE-008: MockProvider: scripted responses, tool calls, errors, delays, pause points

**Sprint:** 0 · **Points:** 5 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-005

A `contract.Provider` in `larptest` that replays scripted turns. Used by every engine test and by teammates building UIs without API keys. Fluent builders: `larptest.Turn().Text("hi").ToolCall("read", `{"path":"a"}`)`.

**Acceptance criteria**

- [ ] `larptest.NewMockProvider(script ...TurnScript)` or `WithScriptFunc(func(req *contract.Request, call int) TurnScript)`
- [ ] Text chunked into configurable delta sizes; tool args streamed as JSON fragments; thinking with signature
- [ ] Can emit usage, retry, error (any code), max_tokens, malformed args JSON, close-without-terminal, and an out-of-range index
- [ ] Per-event delay and `PauseAt(kind, n) <-chan struct{}` + `Resume()` for deterministic abort tests (no sleeps)
- [ ] Honours ctx: stops and closes the channel promptly; goleak-clean
- [ ] `Requests()` returns deep copies of every `Request` received (to assert cache hints and context)
- [ ] `LoadScript(path)` reads JSON scripts for `larp-rpc --mock`
- [ ] ≥ 95% coverage on the mock itself

##### CORE-009: Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, tag core/v0.1.0

**Sprint:** 0 · **Points:** 2 · **Priority:** Must-have · **Area:** `docs` · **Depends on:** CORE-004, CORE-005, CORE-006, CORE-007, CORE-008

Publish the frozen contracts so teammates can depend on a tagged module version.

**Acceptance criteria**

- [ ] `docs/contracts.md` covers every exported identifier in `contract` and says which side each teammate implements
- [ ] `CONTRACTS_CHANGELOG.md` 0.1.0 entry + the change policy (SPRINT_PLAN §4)
- [ ] `ContractVersion = "0.1.0"`
- [ ] Git tag `core/v0.1.0` (Go submodule tag format) and `go get github.com/sreevatsansridhar/larp/core@v0.1.0` works from a scratch module
- [ ] Announcement posted with links

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Model selector | **Needs from me:** a draft `contract.Provider` + `ProviderEvent` by day 2. **I need:** their review by day 4, including whether the channel-based stream works for them. **Blocking for freeze.** |
| TUI (Bubble Tea) | **Needs from me:** `events.md` + fixture streams (`larptest.FixtureStream`), so they can build views against canned events. **I need:** a review of `events.md` by day 4. **Blocking for freeze.** |
| Web UI | **Needs from me:** `events.md` and a draft `rpc.md`. **I need:** a review of the RPC commands by day 4. **Blocking for freeze.** |
| Caching | **Needs from me:** `CacheHint` + `TransformContextHook`. **I need:** confirmation that the hint fields are enough by day 4. **Blocking for freeze.** |
| Benchmarking | **Needs from me:** `TaskOptions`/`TaskResult`. **I need:** their metric wishlist. Not blocking. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] CI green on ubuntu, macOS, Windows (Go 1.26 + stable), `-race` on
- [ ] Contract JSON round-trip and fuzz tests pass; MockProvider ≥ 95% coverage
- [ ] `docs/contracts.md`, `docs/events.md`, `docs/rpc.md` (draft), `CONTRACTS_CHANGELOG.md`, `DECISIONS.md` committed
- [ ] All five teammates signed off on their contract
- [ ] Tag `core/v0.1.0`; `go get …/core@v0.1.0` works from a scratch module
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Late reviews slip the freeze and block five people | Drafts out on day 2. 30-min review meeting on day 3. Anything still open on day 5 ships as written and goes through the change policy. |
| Sealed-union JSON codecs in Go take longer than planned (CORE-004 is 5 points) | Write one hand-rolled pattern and copy it to the others. Fuzz tests catch mistakes. If it slips, CORE-008 spills into Sprint 1 days 1–2, and teammates are not blocked because they use fixture streams. |
| Sprint planned at 30 points, above velocity | On purpose: contracts unblock everyone. Spill order: CORE-003 CI hardening, then CORE-008. CORE-004–007 never slip. |

#### Demo

```bash
make check && make test
go run ./core/examples/minimal
go run ./core/cmd/larp-rpc --help
git tag --list 'core/v*'
```

---

### Sprint 1: Agent loop

**Sprint goal:** An `agent.Agent` driven by `MockProvider` completes a multi-turn conversation with tool calls, emits the full event stream through `Subscribe`, `Events` (iter.Seq) and `Chan`, and a Bubble Tea program renders it live through `teabridge`.

**Committed points:** 25 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-010](tickets/CORE-010.md) | event.Bus: Subscribe, Events (iter.Seq), Chan; seq/ts stamping | 3 | Must-have | CORE-006 |
| [CORE-011](tickets/CORE-011.md) | tool.Registry: Add, Replace, Remove, List, Specs | 2 | Must-have | CORE-007 |
| [CORE-012](tickets/CORE-012.md) | Argument validation (jsonschema/v6) + tool.Typed[P] helper | 3 | Must-have | CORE-011 |
| [CORE-013](tickets/CORE-013.md) | Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost | 5 | Must-have | CORE-008, CORE-010 |
| [CORE-014](tickets/CORE-014.md) | Agent loop: multi-turn tool execution, error→tool result, max turns | 5 | Must-have | CORE-012, CORE-013 |
| [CORE-015](tickets/CORE-015.md) | Agent public API: New, Prompt/Continue, State, TransformContext option, logging | 3 | Must-have | CORE-014 |
| [CORE-016](tickets/CORE-016.md) | examples/minimal: engine + MockProvider with Lip Gloss output | 2 | Must-have | CORE-015 |
| [CORE-056](tickets/CORE-056.md) | teabridge: Bubble Tea adapter for the event stream | 2 | Should-have | CORE-010 |

#### Tickets

##### CORE-010: event.Bus: Subscribe, Events (iter.Seq), Chan; seq/ts stamping

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `events` · **Depends on:** CORE-006

The single emitter behind all event consumption: synchronous callbacks, range-over-func iterators and channels, each consumer with its own unbounded buffer.

**Acceptance criteria**

- [ ] `Subscribe(fn) (unsubscribe func())`; unsubscribe idempotent; callbacks in subscription order
- [ ] A panicking callback is recovered, reported once as a non-fatal `ErrorEvent{Source: engine}`, and does not affect others
- [ ] `Events(ctx) iter.Seq[contract.Event]` and `Chan(ctx) <-chan contract.Event` deliver every event after creation; stop on ctx cancel or `Close()`; breaking out of a range loop detaches
- [ ] `RunEvents(runID)` ends after that run's `AgentEnd`
- [ ] `Seq` strictly increasing; clock injectable for golden tests
- [ ] `go test -race` clean; goleak clean after `Close()`
- [ ] `LARP_DEV=1` asserts every event JSON round-trips

##### CORE-011: tool.Registry: Add, Replace, Remove, List, Specs

**Sprint:** 1 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-007

The pluggable registry from ARCHITECTURE §3.4. Built-ins register through the same API.

**Acceptance criteria**

- [ ] `Add` returns `ErrDuplicateTool`; `Replace` overrides (incl. built-ins) and keeps position; `Remove` reports whether it existed
- [ ] Name validated against `^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`; schema must be a JSON object schema
- [ ] `Specs()` stable registration order (caching-friendly)
- [ ] `OnChange` callback; safe for concurrent use (`-race` test)

##### CORE-012: Argument validation (jsonschema/v6) + tool.Typed[P] helper

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-011

Validate tool args against each schema before hooks and execution, with errors written for the model. Provide `tool.Typed[P]` so tools are written against a params struct.

**Acceptance criteria**

- [ ] Schemas compiled once and cached per tool
- [ ] Errors list each problem as `<json-pointer>: <reason>` (missing required, wrong type, unknown property, enum)
- [ ] `ArgsError` short-circuits: `invalid JSON in tool arguments: <detail>`
- [ ] No coercion and no silent defaults (DECISIONS D-022)
- [ ] `tool.Typed[P]` decodes validated args into `P` with `DisallowUnknownFields`
- [ ] Long values in messages previewed at ≤ 200 chars

##### CORE-013: Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost

**Sprint:** 1 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-008, CORE-010

Consume the provider channel with `select` on ctx, build the assistant message, and emit `MessageStart`, `TextDelta`, `ThinkingDelta`, `ToolCallStart`, `ToolCallArgsDelta`, `ToolCallEnd`, `MessageEnd`, `ProviderRetry`, `UsageReport`. Compute cost from pricing when the provider omits it.

**Acceptance criteria**

- [ ] Interleaved indices handled; blocks ordered by index
- [ ] Tool args parsed at `BlockEnd`; invalid JSON → `Args: {}` + `ArgsError`
- [ ] Defensive: channel closed without a terminal event, events after terminal, unknown index → `StopReason: error` + `ErrorEvent`, never a panic
- [ ] Usage events merge (last value per field wins); cost per field = tokens × price / 1e6
- [ ] Cancel mid-stream: stop selecting, drain the channel in a goroutine, keep partial text, drop incomplete tool calls, `StopReason: aborted`; goleak clean
- [ ] Golden sequences: text only, thinking + text, text + 2 tool calls, retry then success

##### CORE-014: Agent loop: multi-turn tool execution, error→tool result, max turns

**Sprint:** 1 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-012, CORE-013

The loop (ARCHITECTURE §5.1, §5.5) with sequential tool execution.

**Acceptance criteria**

- [ ] Per-turn event order matches ARCHITECTURE §3.3 rule 2 (golden test)
- [ ] Unknown tool, invalid args, tool returns error, tool panics, `IsError` result → model sees an `IsError` tool result; run continues
- [ ] Panics recovered; stack in `Details`, not in model content
- [ ] `MaxTurns` reached → last turn's tool calls still get results → `AgentEnd{max_turns}`
- [ ] Provider error → assistant message `StopReason: error`, fatal `ErrorEvent`, `AgentEnd{error}`
- [ ] `max_tokens` with an incomplete tool call → explanatory error result
- [ ] `AgentEnd.FinalMessage` = last assistant message; `Usage` cumulative

##### CORE-015: Agent public API: New, Prompt/Continue, State, TransformContext option, logging

**Sprint:** 1 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-014

The `agent.Agent` surface used by every consumer, plus the single-function `TransformContext` option so caching can start early. Engine logging goes through `*slog.Logger` (Charm's `log` plugs in as the handler).

**Acceptance criteria**

- [ ] `agent.New(opts Options) (*Agent, error)`; `Prompt(ctx, content) (*Run, error)` where `Run` has `ID`, `Events()`, `Wait() RunResult`
- [ ] `Prompt` while running → `ErrBusy`
- [ ] `State()` returns a deep copy: messages, running flag, pending tool call IDs, usage, model info
- [ ] `Options.TransformContext` called before each provider call with a deep copy; output sent; agent state unchanged (via `MockProvider.Requests()`)
- [ ] `CacheHint` on messages, blocks, system parts and tool specs reaches the provider untouched
- [ ] `SetProvider` between runs; `Options.Logger *slog.Logger` (default discard)
- [ ] Doc comment on every exported identifier

##### CORE-016: examples/minimal: engine + MockProvider with Lip Gloss output

**Sprint:** 1 · **Points:** 2 · **Priority:** Must-have · **Area:** `examples` · **Depends on:** CORE-015

A runnable example proving the engine works end to end. It is not the TUI: it prints each event as a styled line with Lip Gloss and logs with `charm.land/log`. Grows each sprint (`-scenario` flag).

**Acceptance criteria**

- [ ] `go run ./examples/minimal` prints one styled line per event: seq, type, short summary
- [ ] `-json` prints raw JSON lines (pipeable to `jq`)
- [ ] Sprint 1 scenario: scripted MockProvider + an `echo` demo tool
- [ ] Smoke test runs it via `go run` and checks for `agent_end` (CI)

##### CORE-056: teabridge: Bubble Tea adapter for the event stream

**Sprint:** 1 · **Points:** 2 · **Priority:** Should-have · **Area:** `tui-bridge` · **Depends on:** CORE-010

The integration point for the TUI teammate: turn the agent's event stream into Bubble Tea messages without ever blocking `Update`. The only core package that imports `charm.land/bubbletea/v2`.

**Acceptance criteria**

- [ ] `teabridge.Subscribe(src) *Sub`; `Sub.Next() tea.Cmd` yields `EventMsg{Event}` or `ClosedMsg`
- [ ] Optional `Coalesce(d)` batches consecutive `TextDelta`/`ThinkingDelta` per message into one `EventMsg` per frame
- [ ] `examples/tea` is a ~100-line Bubble Tea program rendering a scripted run (viewport + spinner)
- [ ] Tested with a minimal model driving `Next()`; goleak clean when the program quits

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI (Bubble Tea) | **Can render live events** through `teabridge` from sprint end. `examples/tea` is their starting point. |
| Caching | **Can start:** `Options.TransformContext` and `CacheHint` pass-through are live, and `MockProvider.Requests()` shows what the provider received. |
| Model selector | **Can plug in** a real provider and run it through `Agent`. **I need:** any contract friction reported this sprint. |
| Web UI | Can bridge `agent.Chan()` over a WebSocket in-process if they want. RPC arrives in Sprint 5. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Golden event sequences for text-only, thinking, multi-tool, retry, provider error, max turns
- [ ] ≥ 90% coverage on `agent` and `event`; goleak clean
- [ ] `examples/minimal` and `examples/tea` run in CI (tea in non-interactive mode)
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Ordering rules ambiguous once implemented | Golden files. Clarify in `events.md` (a doc change, not a contract change). |
| Goroutine leaks in the bus or assembler | goleak in every package's `TestMain`. Every goroutine is owned by a ctx. |
| Bubble Tea v2 API churn | Pin the exact version. The bridge is small and isolated in one package. |

#### Demo

```bash
go run ./core/examples/minimal
go run ./core/examples/minimal -json | jq -c '{seq,type}' | head
go run ./core/examples/tea
go test -race ./core/agent/... ./core/event/...
```

---

### Sprint 2: Execution environment, file tools, and parallel execution

**Sprint goal:** The agent reads, writes and lists real files in a temp directory through `execenv.Local`, with atomic writes and stale-write protection, and runs independent tool calls concurrently with results in source order.

**Committed points:** 24 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-017](tickets/CORE-017.md) | execenv.Local: fs primitives, atomic writes, path resolution | 5 | Must-have | CORE-007 |
| [CORE-018](tickets/CORE-018.md) | FileTracker: stale-write protection | 3 | Must-have | CORE-017 |
| [CORE-019](tickets/CORE-019.md) | Truncation helpers: head, tail, head+tail, line cap | 2 | Must-have | CORE-001 |
| [CORE-020](tickets/CORE-020.md) | read tool: line numbers, offset/limit, truncation note, binary refusal, images | 5 | Must-have | CORE-017, CORE-018, CORE-019, CORE-011 |
| [CORE-021](tickets/CORE-021.md) | write tool: atomic create/overwrite with parent dirs | 2 | Must-have | CORE-017, CORE-018, CORE-011 |
| [CORE-022](tickets/CORE-022.md) | ls tool: directory listing with type and size | 2 | Must-have | CORE-017, CORE-011 |
| [CORE-023](tickets/CORE-023.md) | Parallel tool scheduler: shared / keyed / exclusive | 5 | Must-have | CORE-014 |

#### Tickets

##### CORE-017: execenv.Local: fs primitives, atomic writes, path resolution

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-007

The only package (besides `session`) allowed to touch `os`. Implements `ExecEnv` except `Exec` (CORE-024).

**Acceptance criteria**

- [ ] `ResolvePath`: `~`, `~/x`, relative → CWD, `filepath.Clean`; Windows accepts `/` and `\` and drive letters
- [ ] `WriteFile{Atomic}`: `os.CreateTemp` in the same dir → write → `Sync` → `Rename`; keeps mode; temp removed on failure; Windows rename retried (5× bounded backoff)
- [ ] `WriteFile{MkdirAll}` creates parents
- [ ] `Stat` returns `(nil, nil)` on not-exist, wrapped errors otherwise (`errors.Is(err, fs.ErrPermission)` works)
- [ ] `LookPath` uses `exec.LookPath` semantics (PATHEXT on Windows)
- [ ] Interrupted-write test: original intact if the process dies before rename (simulated via fault-injection hook)

##### CORE-018: FileTracker: stale-write protection

**Sprint:** 2 · **Points:** 3 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-017

Track `{ModTime, Size, SHA-256}` per real path on read and write; refuse writes/edits to files that changed on disk since.

**Acceptance criteria**

- [ ] `Record(path, stat, digest)`, `Check(ctx, env, path) → unchanged | stale(reason) | never_read | missing`, `Forget` (contract changed in CORE-007, D-034)
- [ ] Touch-only changes (same content) are not stale
- [ ] Keyed by realpath; symlink and target share a record; case-insensitive on Windows/macOS where the FS is
- [ ] Model-facing message names the file and says to re-read it
- [ ] Safe for concurrent use (`-race`)

##### CORE-019: Truncation helpers: head, tail, head+tail, line cap

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-001

Shared output limiting for read, bash, grep. Byte limits never split a UTF-8 sequence.

**Acceptance criteria**

- [ ] `TruncateHead`, `TruncateTail`, `TruncateHeadTail(head, tail, maxBytes)`, `TruncateLine(maxRunes)`
- [ ] Result reports kept/total lines and bytes, and the first omitted line
- [ ] Never splits a rune (emoji, CJK, combining marks tests); `\r\n` handled
- [ ] Fuzz test: output ≤ limit and valid UTF-8 for any valid input

##### CORE-020: read tool: line numbers, offset/limit, truncation note, binary refusal, images

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-018, CORE-019, CORE-011

Implements `read` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] `%6d\t<line>` numbering; `offset` 1-based; `limit` default 2000
- [ ] > 2000 lines or 50 KB → note `[Showing lines X–Y of Z. Use offset=Y+1 to read more.]`
- [ ] Lines > 2000 runes cut with `… [line truncated]`
- [ ] Binary (NUL in first 8 KB, not an image) → `IsError`
- [ ] png/jpeg/gif/webp by magic bytes (`http.DetectContentType` + checks) → `ImageBlock` + size text; > 5 MB refused; refused if model lacks image support
- [ ] Empty file note; BOM stripped from display; CRLF shown without `\r`
- [ ] Offset beyond EOF, directory path → helpful `IsError`
- [ ] Records the read in FileTracker (full-file hash even for partial reads); large files streamed with `bufio.Scanner` (custom buffer) rather than loaded whole when offset is large
- [ ] `Details`: `{path,totalLines,startLine,endLine,truncated}`; concurrency `shared`

##### CORE-021: write tool: atomic create/overwrite with parent dirs

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-018, CORE-011

Implements `write` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] Creates parents; atomic via ExecEnv
- [ ] Returns `Wrote N bytes (L lines) to path`
- [ ] Stale → `IsError`; existing-but-never-read → `IsError` (option `RequireReadBeforeOverwrite`, default true)
- [ ] Outside CWD refused unless `AllowWritesOutsideCWD`; symlink escape refused
- [ ] `Details`: `{path,bytes,lines,created,diff?}` (diff back-filled in CORE-031); concurrency `keyed` on realpath

##### CORE-022: ls tool: directory listing with type and size

**Sprint:** 2 · **Points:** 2 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-017, CORE-011

Implements `ls` per ARCHITECTURE §6.

**Acceptance criteria**

- [ ] Type marker (`/` dir, `@` symlink) and human size
- [ ] Dirs first, then case-insensitive alphabetical; dotfiles hidden unless `all`
- [ ] Cap 500 with `[N more entries]`
- [ ] Missing path / file path → helpful `IsError`
- [ ] `Details.entries`; concurrency `shared`

##### CORE-023: Parallel tool scheduler: shared / keyed / exclusive

**Sprint:** 2 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-014

Replace sequential execution with the scheduler in ARCHITECTURE §5.2: prepare in source order, run goroutines where safe, emit results in source order.

**Acceptance criteria**

- [ ] Prepare phase (validate + BeforeToolCall + Concurrency) sequential in source order
- [ ] shared∥shared concurrent (latch-based test, no sleeps)
- [ ] keyed: same key serialized, different keys concurrent
- [ ] exclusive is a barrier
- [ ] Tool-result messages in source order; `ToolExecutionEnd` in completion order (documented)
- [ ] One tool panicking does not affect siblings
- [ ] Default for tools without a declared mode: exclusive
- [ ] `go test -race -count=50` clean on the scheduler package

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI / Web UI | Can render `read`/`write`/`ls` results and parallel tool events |
| Benchmarking | Heads-up: `RunTask` arrives in Sprint 4. They can prototype against `agent.Agent` now. |
| Model selector | **I need:** confirmation that images in tool results (from `read`) map correctly in their adapters. Not blocking. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Spec edge cases for read/write/ls covered: CRLF, BOM, empty file, no trailing newline, unicode, binary, images, outside CWD, changed on disk
- [ ] Scheduler tests latch-based; `-race -count=50` clean
- [ ] ≥ 90% coverage on `tool/...` and `agent`
- [ ] `examples/minimal -scenario files`
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Windows rename-over-open-file fails | Bounded retry. A warning goes in `Details`. Windows CI covers it. |
| Scheduler concurrency bugs | The race detector, latches, and a high `-count` in CI |

#### Demo

```bash
go run ./core/examples/minimal -scenario files
go test -race ./core/tool/... ./core/execenv/... ./core/agent/...
```

---

### Sprint 3: Bash, abort, and steering

**Sprint goal:** The agent runs shell commands with live output, can be cancelled at any stage (including mid-command with grandchild processes, on all three OSes) and steered mid-run, with consistent state afterwards.

**Committed points:** 21 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-024](tickets/CORE-024.md) | ExecEnv.Exec + process-tree kill (Unix process groups, Windows Job Objects) | 5 | Must-have | CORE-017 |
| [CORE-025](tickets/CORE-025.md) | bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code | 5 | Must-have | CORE-024, CORE-019, CORE-011 |
| [CORE-026](tickets/CORE-026.md) | Cancellation semantics across the whole loop | 5 | Must-have | CORE-023, CORE-025 |
| [CORE-027](tickets/CORE-027.md) | Abort test matrix at every loop stage | 3 | Must-have | CORE-026 |
| [CORE-028](tickets/CORE-028.md) | Steering queue (and follow-up queue) | 3 | Must-have | CORE-026 |

#### Tickets

##### CORE-024: ExecEnv.Exec + process-tree kill (Unix process groups, Windows Job Objects)

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-017

Implement `Local.Exec` (shell string or argv) with streaming output, timeout and cancellation that kill the whole tree. Unix: `Setpgid`, `SIGTERM` to the group, `SIGKILL` after 2 s. Windows: assign the child to a Job Object with `KILL_ON_JOB_CLOSE` and close it to kill.

**Acceptance criteria**

- [ ] Build-tagged `proc_unix.go` / `proc_windows.go`
- [ ] Shell: Unix `$SHELL` if bash/zsh/sh else `/bin/sh -c`; Windows: Git Bash if found else `cmd.exe /d /s /c` (DECISIONS D-016)
- [ ] Grandchild test: shell spawns a background `sleep`; after cancel neither PID is alive, on all 3 OSes
- [ ] `TimedOut`/`Aborted`/`Killed` set correctly; exit code and signal reported
- [ ] Output chunks are split only on rune boundaries before reaching `OnStdout`
- [ ] Stdin is empty unless given (no hangs on interactive commands)
- [ ] `Exec` returns even if a detached grandchild holds the pipes open (`cmd.WaitDelay`)
- [ ] 200 sequential spawns leak no goroutines or handles (goleak)

##### CORE-025: bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-024, CORE-019, CORE-011

Implements `bash` per ARCHITECTURE §6 on top of `ExecEnv.Exec`.

**Acceptance criteria**

- [ ] Streams `ToolUpdate{Kind: output}` coalesced to ≤ 20/s per call
- [ ] `timeoutSec` default 120, max 600
- [ ] > 2000 lines or 50 KB → first 200 + last 1800 lines (byte-capped) + note with omitted count and temp-file path holding full output
- [ ] Result ends with `[exit code: N]`; non-zero → `IsError` (D-015)
- [ ] Timeout / abort → `IsError` with partial output
- [ ] 1M-line output test: < 5 s, bounded memory (spills to temp file while streaming)
- [ ] `Details`: `{exitCode,timedOut,aborted,truncated,fullOutputPath,durationMs}`; concurrency `exclusive`

##### CORE-026: Cancellation semantics across the whole loop

**Sprint:** 3 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-023, CORE-025

Implement ARCHITECTURE §5.3: one `context.WithCancelCause` per run, `Agent.Abort()`, synthetic results for orphaned calls, agent reusable afterwards.

**Acceptance criteria**

- [ ] `Agent.Abort()` and cancelling the caller's ctx both abort; `context.Cause` is `ErrAborted` or the caller's cause
- [ ] Mid-stream: partial text kept, incomplete calls dropped, complete calls get `Aborted by user` results
- [ ] Mid-tools: running tools see ctx.Done; unstarted get `Aborted before execution`; source order kept
- [ ] `larptest.AssertConsistent(t, messages)` passes after every abort
- [ ] Exactly one `AgentEnd{aborted}`; `Run.Wait()` returns normally
- [ ] `Prompt` works after an abort; provider receives a valid context
- [ ] Abort while idle is a no-op

##### CORE-027: Abort test matrix at every loop stage

**Sprint:** 3 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-026

Table-driven test cancelling at each labelled point via `MockProvider.PauseAt` and tool latches.

**Acceptance criteria**

- [ ] Stages: before first provider call, during TransformContext, after Start, mid text, mid thinking, mid tool-call args, after Done before tools, during BeforeToolCall, during shared tools, during bash with grandchild, during AfterToolCall, between turns, during steering injection
- [ ] Each case: consistency invariant, single `AgentEnd{aborted}`, goleak clean, no live child processes, agent reusable
- [ ] Green on all 3 OSes; weekly `-count=20` job with zero flakes

##### CORE-028: Steering queue (and follow-up queue)

**Sprint:** 3 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-026

`Agent.Steer` injects a user message at the next turn boundary; `Agent.FollowUp` runs after the agent would stop. Follow-up is should-have.

**Acceptance criteria**

- [ ] Steer during streaming → injected after the current tool batch, before the next provider call; current calls not skipped
- [ ] Multiple steers injected in order; `QueueUpdate` on enqueue and drain
- [ ] Steer while idle starts a run
- [ ] Injected messages have `Origin: steer`, normal message events, and are persisted
- [ ] `ClearQueues()`; abort keeps queues
- [ ] (Should) `FollowUp` processed only when no tool calls and no steering remain

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI (Bubble Tea) | **Can render** live bash output, and **can wire** `esc` → `Abort()` and typing while running → `Steer()` |
| Web UI | Same semantics in-process. They should review abort/steer before RPC lands. |
| Benchmarking | Timeout and cancel semantics are final |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Abort matrix green on all 3 OSes; weekly `-count=20` with zero flakes
- [ ] No live child processes or leaked goroutines after any test
- [ ] ≥ 90% coverage on `tool/builtin` (bash) and `agent`
- [ ] `events.md` updated with abort and steering sequences
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Process-tree kill on Windows | Job Objects via `x/sys/windows` (kernel-enforced). Grandchild-liveness tests on Windows CI. Spike on day 1. |
| Pipes held open by detached grandchildren hang `Wait` | `cmd.WaitDelay`, plus a dedicated test |
| Cancellation races | One cancel-cause ctx per run. Check `ctx.Err()` after every blocking step. `AssertConsistent` and goleak everywhere. |

#### Demo

```bash
go run ./core/examples/minimal -scenario bash
go run ./core/examples/minimal -scenario abort   # cancels mid `sleep` with a grandchild; prints no live PIDs
go run ./core/examples/minimal -scenario steer
```

---

### Sprint 4: Edit, search, and the headless API

**Sprint goal:** The agent fixes a failing Go test in a temp module end to end (read → edit → bash), with an exact golden event sequence, and the benchmark teammate can drive it through `headless.RunTask`.

**Committed points:** 25 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-029](tickets/CORE-029.md) | Edit engine (internal/textedit): multi-edit, replaceAll, all-or-nothing, BOM/EOL/trailing newline | 5 | Must-have | CORE-019 |
| [CORE-030](tickets/CORE-030.md) | Edit not-found hints: whitespace/indent, unicode, nearest window | 3 | Must-have | CORE-029 |
| [CORE-031](tickets/CORE-031.md) | edit tool: schema, stale check, atomic write, unified diff details | 3 | Must-have | CORE-029, CORE-018, CORE-021 |
| [CORE-032](tickets/CORE-032.md) | grep tool: ripgrep backend + Go fallback, .gitignore, result cap | 5 | Must-have | CORE-024, CORE-019, CORE-011 |
| [CORE-033](tickets/CORE-033.md) | find tool: glob search respecting .gitignore | 3 | Must-have | CORE-032 |
| [CORE-034](tickets/CORE-034.md) | headless.RunTask | 3 | Must-have | CORE-026, CORE-031 |
| [CORE-035](tickets/CORE-035.md) | Integration test: read → edit → bash in a temp repo with golden event sequence | 3 | Must-have | CORE-034 |

#### Tickets

##### CORE-029: Edit engine (internal/textedit): multi-edit, replaceAll, all-or-nothing, BOM/EOL/trailing newline

**Sprint:** 4 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-019

Pure function `Apply(original []byte, edits []Edit) (Result, error)` with no I/O. All matching is against the original content.

**Acceptance criteria**

- [ ] BOM detected, stripped for matching, restored
- [ ] EOL detected (LF / CRLF / majority for mixed); matching in LF space; output re-encoded; unchanged lines keep their original endings in mixed files
- [ ] Trailing-newline presence preserved exactly
- [ ] 0 matches → not-found error (hint via CORE-030); > 1 without `replaceAll` → error with count and line numbers
- [ ] Overlapping edits rejected naming both indices; empty `oldText` rejected; `oldText == newText` rejected
- [ ] `replaceAll` replaces every occurrence and reports the count
- [ ] All-or-nothing
- [ ] `FuzzApplyInverse`: edit then inverse edit restores original bytes (CRLF, BOM, unicode corpora seeded)

##### CORE-030: Edit not-found hints: whitespace/indent, unicode, nearest window

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-029

When `oldText` is not found, explain why so the model can fix it in one retry. Never applies a fuzzy match.

**Acceptance criteria**

- [ ] Whitespace-insensitive match (trailing spaces, tabs vs spaces, indent) → hint naming the mismatch and line range
- [ ] NFKC/smart quotes/dashes/NBSP match (`golang.org/x/text/unicode/norm`) → hint naming the differing characters
- [ ] Otherwise nearest window by line similarity ≥ 0.6 → line range + ±3-line excerpt
- [ ] Bounded cost: < 50 ms on a 10k-line file (benchmark); > 1 MB files get the whitespace hint only
- [ ] No candidate → `oldText not found in <path>; re-read the file`

##### CORE-031: edit tool: schema, stale check, atomic write, unified diff details

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-029, CORE-018, CORE-021

Wire the edit engine into the `edit` tool with I/O, stale-write protection and UI details (`go-udiff`). Back-fill the overwrite diff in `write`.

**Acceptance criteria**

- [ ] Schema `{path, edits:[{oldText,newText,replaceAll?}] (minItems 1)}`
- [ ] Missing file → `IsError` suggesting `write`; stale → `IsError` asking to re-read
- [ ] Atomic write; FileTracker updated
- [ ] `Details`: `{path,diff,firstChangedLine,replacements}`; model content is a short summary
- [ ] Concurrency `keyed` on realpath
- [ ] Edge tests: CRLF, BOM, empty file, no trailing newline, emoji/combining marks, changed on disk mid-session, outside CWD

##### CORE-032: grep tool: ripgrep backend + Go fallback, .gitignore, result cap

**Sprint:** 4 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-024, CORE-019, CORE-011

Regex search across files. `rg --json` via `ExecEnv.Exec` (argv) when available; otherwise a Go walker with a gitignore matcher (spike: pick the library; record in DECISIONS) and RE2.

**Acceptance criteria**

- [ ] Params `pattern, path?, glob?, ignoreCase?, literal?, context? (0–5), limit? (100, max 1000)`
- [ ] Output grouped by file, `path:line: text`; long lines cut at 500 runes
- [ ] Cap → `[limit reached; narrow the pattern or path]`
- [ ] One shared test suite run against both backends
- [ ] Nested `.gitignore` + negation, `.ignore`, `.git` excluded — both backends
- [ ] Invalid regex → `IsError`; binary files skipped
- [ ] Concurrency `shared`

##### CORE-033: find tool: glob search respecting .gitignore

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-032

Glob file search via `rg --files --glob` or the Go walker + `doublestar`.

**Acceptance criteria**

- [ ] Params `pattern, path?, limit? (1000)`; results relative and sorted
- [ ] `**/*.go`, `src/**`, braces behave identically on both backends (shared suite)
- [ ] Respects `.gitignore`
- [ ] Results use `/` separators on all OSes (D-027)
- [ ] Concurrency `shared`

##### CORE-034: headless.RunTask

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `headless` · **Depends on:** CORE-026, CORE-031

The benchmark API (ARCHITECTURE §3.10): no UI, collects events, returns metrics.

**Acceptance criteria**

- [ ] Returns `TaskResult{FinalMessage, Events, Usage, Duration, ToolCallCount, EndReason, Messages}`; no error return
- [ ] `Tools: nil` = all built-ins; `headless.ReadOnlyTools()`
- [ ] `Timeout` → cancel + `EndReason: timeout`
- [ ] `OnEvent` live callback
- [ ] Two concurrent `RunTask` calls in different temp dirs do not interfere (`-race`)
- [ ] Example in `docs/contracts.md` + `ExampleRunTask` test

##### CORE-035: Integration test: read → edit → bash in a temp repo with golden event sequence

**Sprint:** 4 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-034

The flagship end-to-end test from the spec.

**Acceptance criteria**

- [ ] Temp Go module with a failing test; MockProvider script: read, parallel read of test file, edit fix, `go test ./...`, final text
- [ ] Final file bytes asserted exactly
- [ ] Full event-type sequence vs `testdata/sequences/read-edit-bash.golden` (seq/ts normalized; `-update` flag)
- [ ] Every event JSON round-trips
- [ ] Runs on all 3 OSes

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Benchmarking | **Can call `RunTask` for real** from sprint end. **I need:** their first suite run on `MockProvider` to validate `TaskResult`. |
| TUI | Can render edit diffs (`Details.diff`), e.g. with Lip Gloss styling |
| Web UI | Can render diffs and grep/find results |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Edit fuzz test runs ≥ 5 min in CI nightly without failures
- [ ] grep/find shared suites pass on both backends; CI has rg-present and rg-absent legs
- [ ] Integration test CORE-035 green on all 3 OSes
- [ ] ≥ 90% coverage on `tool/...` and `internal/textedit`
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Edit correctness (EOL/BOM/trailing newline) corrupts files | Pure engine, native fuzzing with inverse edits, byte-exact fixtures, all-or-nothing |
| rg vs Go fallback differ (RE2 vs Rust regex, gitignore edge cases) | One shared suite through both backends. Differences are documented or fixed. |
| Edit scope | Already split 029/030/031. If hints slip, ship a plain not-found error and move CORE-030 to Sprint 5. |

#### Demo

```bash
go run ./core/examples/minimal -scenario fix-bug
go test -run ExampleRunTask ./core/headless
go test -race ./core/... -run Integration
```

---

### Sprint 5: Sessions and RPC

**Sprint goal:** Sessions persist as append-only JSONL with resume, branch, fork and list, and an external process can drive the full engine over JSON-lines RPC through `larp-rpc`.

**Committed points:** 21 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-036](tickets/CORE-036.md) | JSONL session store: header, entries, append-only writer, crash-tolerant reader | 5 | Must-have | CORE-007, CORE-017 |
| [CORE-037](tickets/CORE-037.md) | Session tree: resume, branch, fork, list | 5 | Must-have | CORE-036 |
| [CORE-038](tickets/CORE-038.md) | Agent ↔ session wiring: persist as you go, resume | 3 | Must-have | CORE-037, CORE-026 |
| [CORE-039](tickets/CORE-039.md) | JSON-lines RPC server + larp-rpc binary (Fang) | 5 | Must-have | CORE-038, CORE-028 |
| [CORE-040](tickets/CORE-040.md) | RPC conformance tests over a real process boundary | 3 | Must-have | CORE-039 |

#### Tickets

##### CORE-036: JSONL session store: header, entries, append-only writer, crash-tolerant reader

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-007, CORE-017

`session.JSONL` and `session.Memory` per ARCHITECTURE §3.7.

**Acceptance criteria**

- [ ] Layout `$LARP_HOME/sessions/<cwd-slug>/<rfc3339>_<id>.jsonl`; `LARP_HOME` default `~/.larp`
- [ ] One `Write` per entry line; appends serialized per session (mutex)
- [ ] Torn final line skipped and returned as a warning
- [ ] Unknown entry types preserved as `UnknownEntry` and ignored in context building
- [ ] `session.Memory` passes the same contract suite
- [ ] Benchmarks: 10k appends < 1 s; open 50 MB session < 2 s

##### CORE-037: Session tree: resume, branch, fork, list

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-036

Tree operations over ID/ParentID.

**Acceptance criteria**

- [ ] `PathTo`; `BuildContext` applies the latest compaction on the path
- [ ] `BranchFrom` appends a `BranchEntry`; later appends parent to the branch point; reopen lands on the new leaf
- [ ] `Fork` creates a new file with `ParentSessionID`, `ForkedFromEntryID`, path entries (IDs preserved)
- [ ] Branching from an assistant message whose tool results are not on the path is rejected
- [ ] `List` sorted by `UpdatedAt` desc with `FirstUserText` and name; reads only head/tail of each file

##### CORE-038: Agent ↔ session wiring: persist as you go, resume

**Sprint:** 5 · **Points:** 3 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-037, CORE-026

Persist every message, model change and compaction as it happens; construct an Agent from a session.

**Acceptance criteria**

- [ ] `MessageEnd` persisted before it is emitted
- [ ] Aborted runs persist consistent state
- [ ] `agent.FromSession(ctx, s, opts)` restores messages and model (via the provider registry when available)
- [ ] Write failure → fatal `ErrorEvent{session}` + run cancelled
- [ ] `AgentStart.SessionID` set

##### CORE-039: JSON-lines RPC server + larp-rpc binary (Fang)

**Sprint:** 5 · **Points:** 5 · **Priority:** Must-have · **Area:** `headless` · **Depends on:** CORE-038, CORE-028

`rpc.Serve(ctx, in, out, opts)` and `cmd/larp-rpc` per ARCHITECTURE §3.10 and `docs/rpc.md`.

**Acceptance criteria**

- [ ] `ready` line with `contractVersion` and capabilities
- [ ] Every command implemented; exactly one `response` per `id`
- [ ] `prompt` responds immediately with `runId`; events streamed as `event` lines
- [ ] Malformed JSON / unknown command → error response; server stays up
- [ ] stdout carries protocol only; logs (charm log) to stderr
- [ ] `larp-rpc --mock script.json --cwd dir`; Fang-rendered help and errors; `set_model` via provider registry
- [ ] Clean shutdown on `shutdown`, stdin EOF, SIGTERM/Ctrl-C (aborts active run)

##### CORE-040: RPC conformance tests over a real process boundary

**Sprint:** 5 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-039

Build `larp-rpc` in the test and drive it via `os/exec`. Publish the transcripts in `rpc/testdata/` as a language-neutral conformance suite for the web-UI client.

**Acceptance criteria**

- [ ] Covers prompt, steer mid-run, abort mid-bash, get_state, list/resume/fork/branch, compact, set_model unknown, shutdown
- [ ] All 3 OSes (CRLF tolerated on input)
- [ ] 10k text deltas arrive in order with no loss

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | **Can drive the engine over RPC** from sprint end (`larp-rpc --mock`). Conformance transcripts are published for their client. |
| TUI | **Can build** the session picker (Bubbles `list`), resume, and branch/fork |
| Model selector | **I need:** their providers registered via `contract.RegisterProvider`, for `set_model` and resume. Not blocking. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Session contract suite passes for JSONL and Memory stores
- [ ] RPC conformance green on all 3 OSes
- [ ] `docs/rpc.md` final; session section of `contracts.md` updated
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Session format churn after data exists | `version: 1`, `UnknownEntry` preserved, tolerant reader, change policy |
| Branching orphans tool calls | Branch points validated. `AssertConsistent` on every built context in tests. |
| Windows pipe/CRLF issues | `\n` framing, a `\r`-tolerant scanner, a Windows conformance leg |

#### Demo

```bash
go run ./core/cmd/larp-rpc --mock core/examples/scripts/fix-bug.json --cwd "$(mktemp -d)" < core/rpc/testdata/session.jsonl
go run ./core/examples/minimal -scenario resume
```

---

### Sprint 6: Context: compaction, system prompt, extensions

**Sprint goal:** A long session auto-compacts while keeping full history on disk, the system prompt is assembled from AGENTS.md files, and compiled-in extensions can add, replace, intercept and transform.

**Committed points:** 20 (+0 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-041](tickets/CORE-041.md) | Token estimation and context budget | 2 | Must-have | CORE-014 |
| [CORE-042](tickets/CORE-042.md) | Compaction hook + Digest compactor; full history kept on disk | 5 | Must-have | CORE-041, CORE-038 |
| [CORE-043](tickets/CORE-043.md) | Summary compactor: LLM summary with digest fallback | 3 | Should-have | CORE-042 |
| [CORE-044](tickets/CORE-044.md) | System prompt builder + AGENTS.md discovery | 3 | Must-have | CORE-017, CORE-011 |
| [CORE-045](tickets/CORE-045.md) | Extension API: tools, BeforeToolCall, AfterToolCall, TransformContext, events, prompt | 5 | Must-have | CORE-023, CORE-044, CORE-015 |
| [CORE-046](tickets/CORE-046.md) | docs/extensions.md + example extensions (bash guard, cache breakpoints) | 2 | Should-have | CORE-045 |

#### Tickets

##### CORE-041: Token estimation and context budget

**Sprint:** 6 · **Points:** 2 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-014

Estimate request size: last real `InputTokens` + chars/4 for newer messages, 1600 per image.

**Acceptance criteria**

- [ ] `compaction.Estimate(req)` documented as approximate; within ±25% of committed reference counts on fixtures
- [ ] `ShouldCompact` uses `ContextWindow − max(MaxOutputTokens, 16k)` and a configurable threshold
- [ ] Settings `{Enabled, ReserveTokens, KeepRecentTokens}`

##### CORE-042: Compaction hook + Digest compactor; full history kept on disk

**Sprint:** 6 · **Points:** 5 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-041, CORE-038

Wire `Compactor` into the loop (threshold, `context_overflow`, manual), choose safe cut points, persist a `CompactionEntry`, ship the deterministic default.

**Acceptance criteria**

- [ ] Cut points never separate a tool call and its result (fuzz/property test over random transcripts)
- [ ] `CompactionStart`/`End` events; `CompactionEntry`; all prior entries still on disk
- [ ] Context after = `[summary, kept…]` (asserted via `MockProvider.Requests()`)
- [ ] `context_overflow` → compact + retry once; second overflow → fatal
- [ ] Digest lists user requests, files read/written/edited, commands + exit codes, last assistant text; bounded
- [ ] Abort during compaction changes nothing; `nil` result → continue + warning

##### CORE-043: Summary compactor: LLM summary with digest fallback

**Sprint:** 6 · **Points:** 3 · **Priority:** Should-have · **Area:** `context` · **Depends on:** CORE-042

Ask the provider to summarize the dropped turns; fall back to Digest on error, cancel, or over-length.

**Acceptance criteria**

- [ ] Structured prompt (goal, decisions, files, open tasks); capped output
- [ ] Usage reported in a `UsageReport` tagged as compaction
- [ ] Fallback with a non-fatal `ErrorEvent`

##### CORE-044: System prompt builder + AGENTS.md discovery

**Sprint:** 6 · **Points:** 3 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-017, CORE-011

`prompt.Build` per ARCHITECTURE §3.9.

**Acceptance criteria**

- [ ] Loads `$LARP_HOME/AGENTS.md`, then `AGENTS.md` from repo root (nearest `.git` dir or file) down to CWD; no repo → CWD only
- [ ] One `SystemPart` per file (`agents:<path>`); > 64 KB truncated with a note
- [ ] Byte-identical output for identical inputs (caching stability test)
- [ ] `Options.Base` replaces base; `Options.Builder` replaces everything
- [ ] Rebuilt only when tools or context files change

##### CORE-045: Extension API: tools, BeforeToolCall, AfterToolCall, TransformContext, events, prompt

**Sprint:** 6 · **Points:** 5 · **Priority:** Must-have · **Area:** `extensions` · **Depends on:** CORE-023, CORE-044, CORE-015

`Extension.Setup(api)` and the hook runner per ARCHITECTURE §3.6, with fail-safe isolation.

**Acceptance criteria**

- [ ] `Options.Extensions`; `Setup` called in order before the first run; a Setup error fails `agent.New`
- [ ] BeforeToolCall: first `Block` wins → `IsError` with reason; `ModifyArgs` chained and re-validated
- [ ] AfterToolCall: field-wise override, chained
- [ ] TransformContext: chained over deep copies; `Options.TransformContext` runs last
- [ ] Hook error or panic → fail-safe per §3.6 + `ErrorEvent{hook}` naming the extension
- [ ] `api.Tools().Replace(bash)` overrides the built-in
- [ ] Hooks receive the run ctx

##### CORE-046: docs/extensions.md + example extensions (bash guard, cache breakpoints)

**Sprint:** 6 · **Points:** 2 · **Priority:** Should-have · **Area:** `docs` · **Depends on:** CORE-045

Document the extension API with two compiled-in examples, each with a test.

**Acceptance criteria**

- [ ] `docs/extensions.md` covers every hook
- [ ] `examples/extensions/bashguard` blocks destructive commands (test)
- [ ] `examples/extensions/cachebreak` sets `CacheHint` on system/tools; test asserts provider received it

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Caching | **Moves to the `Extension` API.** **I need:** their breakpoint extension tested against compaction. |
| Model selector | **I need:** `context_overflow` mapped correctly in their adapters |
| TUI / Web UI | Can show compaction events and a context-usage gauge (e.g. Bubbles `progress`) |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Cut-point property test passes
- [ ] System-prompt stability test passes
- [ ] Hook failure-isolation tests pass
- [ ] `docs/extensions.md` committed
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Token estimates off, so overflow happens anyway | Prefer real usage, keep a conservative reserve, compact and retry once on overflow |
| Compaction breaks cache breakpoints | Summary placed after the stable prefix. Coordinate with caching in week 1. |
| Extension API scope creep | Only the five hook kinds in the spec |

#### Demo

```bash
go run ./core/examples/minimal -scenario long-session
go run ./core/examples/minimal -scenario extensions
```

---

### Sprint 7: Hardening and release candidate

**Sprint goal:** `core/v1.0.0-rc.1` is tagged, with ≥ 90% coverage on tools and agent, complete docs, measured performance, and every teammate confirming their integration on the RC.

**Committed points:** 19 (+6 nice-to-have stretch)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-047](tickets/CORE-047.md) | Coverage push: ≥ 90% on tool/..., internal/textedit, agent, event | 3 | Must-have | CORE-045 |
| [CORE-048](tickets/CORE-048.md) | Cross-platform hardening | 3 | Must-have | CORE-040 |
| [CORE-049](tickets/CORE-049.md) | Performance pass: large files, huge outputs, event throughput | 3 | Should-have | CORE-040 |
| [CORE-050](tickets/CORE-050.md) | Docs pass: README, contracts.md, events.md, rpc.md, Go doc completeness | 3 | Must-have | CORE-045 |
| [CORE-051](tickets/CORE-051.md) | Release candidate core/v1.0.0-rc.1 | 2 | Must-have | CORE-047, CORE-048, CORE-050 |
| [CORE-052](tickets/CORE-052.md) | Bug-bash buffer | 5 | Must-have | none |
| [CORE-053](tickets/CORE-053.md) | Docker ExecEnv reference implementation (spike) | 3 | Nice-to-have | CORE-024 |
| [CORE-054](tickets/CORE-054.md) | Provider recorder: capture real streams into MockProvider scripts | 2 | Nice-to-have | CORE-008 |
| [CORE-055](tickets/CORE-055.md) | CLAUDE.md fallback for context files | 1 | Nice-to-have | CORE-044 |

#### Tickets

##### CORE-047: Coverage push: ≥ 90% on tool/..., internal/textedit, agent, event

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-045

Close the gaps; add tests rather than exclusions.

**Acceptance criteria**

- [ ] `covercheck` thresholds enforced in CI: 90% for the listed packages, 80% overall
- [ ] Every exclusion justified in a comment

##### CORE-048: Cross-platform hardening

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `exec` · **Depends on:** CORE-040

Fix platform issues found during the sprints, with regression tests.

**Acceptance criteria**

- [ ] Windows long paths, UNC paths, case-insensitive realpath in tracker and outside-CWD checks
- [ ] macOS `/private/var` vs `/var` temp-dir realpath
- [ ] No test skipped on any OS without a linked issue

##### CORE-049: Performance pass: large files, huge outputs, event throughput

**Sprint:** 7 · **Points:** 3 · **Priority:** Should-have · **Area:** `perf` · **Depends on:** CORE-040

Go benchmarks + pprof; record results in `docs/perf.md`.

**Acceptance criteria**

- [ ] `read` near the end of a 100 MB file < 1 s without loading it whole
- [ ] ≥ 50k events/s through the Bus to 3 subscribers (`BenchmarkBus`)
- [ ] Memory < 200 MB during the 1M-line bash test
- [ ] `docs/perf.md` with numbers and `go test -bench` commands

##### CORE-050: Docs pass: README, contracts.md, events.md, rpc.md, Go doc completeness

**Sprint:** 7 · **Points:** 3 · **Priority:** Must-have · **Area:** `docs` · **Depends on:** CORE-045

Docs match code; examples are executable.

**Acceptance criteria**

- [ ] revive `exported` rule clean (every exported identifier documented)
- [ ] Docs code snippets mirrored by `Example*` tests that compile and run
- [ ] README: quick start, architecture link, teammate integration guide (incl. Bubble Tea via teabridge)

##### CORE-051: Release candidate core/v1.0.0-rc.1

**Sprint:** 7 · **Points:** 2 · **Priority:** Must-have · **Area:** `release` · **Depends on:** CORE-047, CORE-048, CORE-050

Cut the RC teammates pin to.

**Acceptance criteria**

- [ ] `CHANGELOG.md` + `CONTRACTS_CHANGELOG.md` updated; `ContractVersion = "1.0.0"`
- [ ] `go mod tidy` clean; `govulncheck ./...` clean
- [ ] Each teammate confirms their integration builds against the RC
- [ ] Tag `core/v1.0.0-rc.1`

##### CORE-052: Bug-bash buffer

**Sprint:** 7 · **Points:** 5 · **Priority:** Must-have · **Area:** `release` · **Depends on:** none

Reserved capacity for issues raised during integration. Unused points go to nice-to-haves.

**Acceptance criteria**

- [ ] All `integration`-labelled bugs triaged; P0/P1 fixed or deferred with teammate sign-off

##### CORE-053: Docker ExecEnv reference implementation (spike)

**Sprint:** 7 · **Points:** 3 · **Priority:** Nice-to-have · **Area:** `exec` · **Depends on:** CORE-024

Prove the ExecEnv seam by running all tools inside a container via `docker exec`.

**Acceptance criteria**

- [ ] Tool test suites pass against it on Linux CI (optional job)
- [ ] No tool code changed to make it work

##### CORE-054: Provider recorder: capture real streams into MockProvider scripts

**Sprint:** 7 · **Points:** 2 · **Priority:** Nice-to-have · **Area:** `testing` · **Depends on:** CORE-008

A wrapping Provider that records events to a JSON script for deterministic regression tests.

**Acceptance criteria**

- [ ] `larptest.Record(inner, path)` output replays with `LoadScript`
- [ ] Request metadata secrets never written

##### CORE-055: CLAUDE.md fallback for context files

**Sprint:** 7 · **Points:** 1 · **Priority:** Nice-to-have · **Area:** `context` · **Depends on:** CORE-044

Load `CLAUDE.md` where a directory has no `AGENTS.md`.

**Acceptance criteria**

- [ ] `Options.ContextFileNames` default `["AGENTS.md", "CLAUDE.md"]`; first match per directory wins

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| All teammates | **I need:** an integration run against the RC by mid-sprint. File bugs with the `integration` label. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] `covercheck` thresholds enforced
- [ ] revive `exported` clean, `govulncheck` clean
- [ ] All teammates signed off
- [ ] Retro written in §8
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Integration bugs pile up in the final week | 5-point buffer. Nice-to-haves are dropped first. |
| Late breaking contract request | After the RC, breaking changes need every affected teammate's agreement, or they wait for 1.1. |

#### Demo

```bash
make check && make cover
make vulncheck
go run ./core/examples/minimal -scenario fix-bug
```

---

## 3. Ticket dependency graph

Solid arrows mean "must finish first". Nodes are grouped by sprint.

```mermaid
flowchart LR
  subgraph S0["Sprint 0: Setup and contracts"]
    CORE001["CORE-001<br/>Go workspace scaffold"]
    CORE002["CORE-002<br/>Tooling"]
    CORE003["CORE-003<br/>CI"]
    CORE004["CORE-004<br/>Contracts: messages, sealed conten"]
    CORE005["CORE-005<br/>Contracts: Provider, ModelInfo, Re"]
    CORE006["CORE-006<br/>Contracts: Event union + docs/even"]
    CORE007["CORE-007<br/>Contracts: tools, ExecEnv, extensi"]
    CORE008["CORE-008<br/>MockProvider"]
    CORE009["CORE-009<br/>Contract freeze"]
  end
  subgraph S1["Sprint 1: Agent loop"]
    CORE010["CORE-010<br/>event.Bus"]
    CORE011["CORE-011<br/>tool.Registry"]
    CORE012["CORE-012<br/>Argument validation"]
    CORE013["CORE-013<br/>Stream assembler"]
    CORE014["CORE-014<br/>Agent loop"]
    CORE015["CORE-015<br/>Agent public API"]
    CORE016["CORE-016<br/>examples/minimal"]
    CORE056["CORE-056<br/>teabridge"]:::should
  end
  subgraph S2["Sprint 2: Execution environment, file tools, and parallel execution"]
    CORE017["CORE-017<br/>execenv.Local"]
    CORE018["CORE-018<br/>FileTracker"]
    CORE019["CORE-019<br/>Truncation helpers"]
    CORE020["CORE-020<br/>read tool"]
    CORE021["CORE-021<br/>write tool"]
    CORE022["CORE-022<br/>ls tool"]
    CORE023["CORE-023<br/>Parallel tool scheduler"]
  end
  subgraph S3["Sprint 3: Bash, abort, and steering"]
    CORE024["CORE-024<br/>ExecEnv.Exec + process-tree kill"]
    CORE025["CORE-025<br/>bash tool"]
    CORE026["CORE-026<br/>Cancellation semantics across the "]
    CORE027["CORE-027<br/>Abort test matrix at every loop st"]
    CORE028["CORE-028<br/>Steering queue"]
  end
  subgraph S4["Sprint 4: Edit, search, and the headless API"]
    CORE029["CORE-029<br/>Edit engine"]
    CORE030["CORE-030<br/>Edit not-found hints"]
    CORE031["CORE-031<br/>edit tool"]
    CORE032["CORE-032<br/>grep tool"]
    CORE033["CORE-033<br/>find tool"]
    CORE034["CORE-034<br/>headless.RunTask"]
    CORE035["CORE-035<br/>Integration test"]
  end
  subgraph S5["Sprint 5: Sessions and RPC"]
    CORE036["CORE-036<br/>JSONL session store"]
    CORE037["CORE-037<br/>Session tree"]
    CORE038["CORE-038<br/>Agent ↔ session wiring"]
    CORE039["CORE-039<br/>JSON-lines RPC server + larp-rpc b"]
    CORE040["CORE-040<br/>RPC conformance tests over a real "]
  end
  subgraph S6["Sprint 6: Context: compaction, system prompt, extensions"]
    CORE041["CORE-041<br/>Token estimation and context budge"]
    CORE042["CORE-042<br/>Compaction hook + Digest compactor"]
    CORE043["CORE-043<br/>Summary compactor"]:::should
    CORE044["CORE-044<br/>System prompt builder + AGENTS.md "]
    CORE045["CORE-045<br/>Extension API"]
    CORE046["CORE-046<br/>docs/extensions.md + example exten"]:::should
  end
  subgraph S7["Sprint 7: Hardening and release candidate"]
    CORE047["CORE-047<br/>Coverage push"]
    CORE048["CORE-048<br/>Cross-platform hardening"]
    CORE049["CORE-049<br/>Performance pass"]:::should
    CORE050["CORE-050<br/>Docs pass"]
    CORE051["CORE-051<br/>Release candidate core/v1.0.0-rc.1"]
    CORE052["CORE-052<br/>Bug-bash buffer"]
    CORE053["CORE-053<br/>Docker ExecEnv reference implement"]:::nice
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
  CORE010 --> CORE056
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

**Critical path** (51 points): CORE-001 → CORE-004 → CORE-005 → CORE-007 → CORE-011 → CORE-012 → CORE-014 → CORE-023 → CORE-026 → CORE-038 → CORE-039 → CORE-040 → CORE-048 → CORE-051

## 4. Contract-change policy

The teammate-facing contracts are everything exported from the `contract` package, plus the event semantics in
`docs/events.md`, the RPC protocol in `docs/rpc.md`, and the session file format. They freeze at `0.1.0` at the end of
Sprint 0.

**Versioning.** The `core` module uses semver via Go submodule tags (`core/vX.Y.Z`). `contract.ContractVersion` is
sent in `agent_start` and the RPC `ready` line, so a mismatch is visible at runtime. Go's import-compatibility rule
applies after 1.0: a major bump changes the module path to `…/core/v2`, so post-1.0 breaking changes are strongly
discouraged.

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
   emitted), the old one is marked with a `// Deprecated:` doc comment (staticcheck flags its use), and it is removed in the next sprint's release.
4. Every merge to `contracts/` requires a `CONTRACTS_CHANGELOG.md` entry (CI check: a diff under
   `src/contracts/` without a changelog diff fails).
5. Announce in the team channel with the changelog entry and the version.

**Freeze windows.** No breaking changes in the last 2 days of a sprint, and none after `1.0.0-rc.1` without every
teammate's agreement.

## 5. Integration milestone schedule

| When (end of) | Teammate | What they can do for real |
|---|---|---|
| Sprint 0 | All | Code against frozen contracts. Model selector implements `contract.Provider`. TUI/web UI render **recorded fixture streams**. Caching designs against `CacheHint`. |
| Sprint 1 | TUI | Render **live events in Bubble Tea** via `teabridge` + `MockProvider` |
| Sprint 1 | Caching | Use `Options.TransformContext` and verify hints via `MockProvider.Requests()` |
| Sprint 1 | Model selector | Run their real provider through `agent.Agent` (text + tool calls) |
| Sprint 2 | TUI / Web UI | Render real file-tool results and parallel tool calls |
| Sprint 3 | TUI / Web UI | Live bash output, abort (Esc), steering (type while running) |
| **Sprint 4** | **Benchmarking** | **Call `headless.RunTask`** with all 7 tools on real repos |
| **Sprint 5** | **Web UI** | **Drive the engine over the JSON-lines RPC** (`larp-rpc`, any client language) |
| Sprint 5 | TUI | Session picker (Bubbles `list`), resume, branch/fork |
| Sprint 6 | Caching | Ship as an `Extension`; validate against compaction |
| Sprint 6 | All | Extensions API stable (e.g. sandboxed bash override) |
| Sprint 7 | All | Pin `core/v1.0.0-rc.1` |

## 6. Project risk register

| # | Risk | Likelihood | Impact | Mitigation | Owner / trigger |
|---|---|---|---|---|---|
| R1 | **Edit tool correctness**: EOL/BOM/trailing-newline or multi-edit bugs silently corrupt user files | Medium | High | Pure edit engine. Property-based round trips. Byte-exact fixtures. All-or-nothing apply. Stale-write check. Never apply fuzzy matches. | Core. Any corruption bug is P0. |
| R2 | **Process-tree killing on Windows**: orphans, hangs, handle inheritance | High | High | Day-1 spike in Sprint 3. Grandchild-liveness tests on Windows CI. Job Objects with `KILL_ON_JOB_CLOSE` (kernel-enforced) instead of `taskkill`. `cmd.WaitDelay` against pipe hangs. | Core. Flaky Windows test 2× = stop and investigate. |
| R3 | **Context-limit handling**: estimates wrong, overflow mid-task, compaction breaks tool pairs or cache prefix | Medium | High | Real usage over estimates. Conservative reserve. Compact + retry on `context_overflow`. Property test on cut points. Coordinate with caching. | Core + caching |
| R4 | **Contract churn** after freeze blocks or breaks five teammates | Medium | High | Early review (Sprint 0 days 2–4). Additive-first design. `CONTRACT_VERSION` handshake. RFC + deprecation window. | Core |
| R5 | **Abort races** leave orphaned tool calls or a wedged agent | Medium | High | One controller per run. Check after every await. `assertConsistent` everywhere. Stage-by-stage matrix. | Core |
| R6 | **ripgrep vs Go fallback divergence** (RE2 vs Rust regex, gitignore edge cases) | Medium | Medium | One shared suite through both backends. CI legs with and without `rg`. | Core |
| R7 | **Event volume** overwhelms web UI socket or slow consumers | Low | Medium | Bash update coalescing. Per-consumer buffers. Throughput benchmark (CORE-049). | Core + web UI |
| R8 | **Non-JSON-safe data** in `details` (Errors, Buffers, undefined) breaks the web UI | Medium | Medium | `JsonValue` typing on `details`. Dev-mode round-trip assertion on every event. | Core |
| R9 | **Scope creep** from teammates (MCP, sub-agents, skills…) | High | Medium | Non-goals list. Requests go to the backlog or become extensions. | Core |
| R10 | **Flaky timing tests** on CI | Medium | Medium | Latches and injectable clocks instead of sleeps. Weekly 20× repeat job. | Core |
| R11 | **Dependency risk** (supply chain, size) | Low | Medium | Small, justified deps (see DECISIONS). `go.sum` pinned. `govulncheck` in CI. | Core |
| R12 | **Go toolchain drift**: Bubble Tea v2 needs Go ≥ 1.26, and dev machines may have older Go | Medium | Low | `go 1.26.0` in go.mod plus `GOTOOLCHAIN=auto` downloads it. CI tests minimum and stable. | Core |
| R13 | **Goroutine leaks** from abandoned streams, subscribers or exec pipes | Medium | Medium | Every goroutine owned by a ctx. goleak in every package's `TestMain`. | Core |

## 7. Velocity assumptions and scope cuts

- **Planned velocity: 24 points/sprint**, for one developer working with Claude. Sprint 0 is planned at 30 on
  purpose: contracts unblock five people, and Go sealed-union JSON codecs are real work. If it runs over, CI hardening
  and then CORE-008 (MockProvider) spill into Sprint 1 days 1–2. The contract tickets (004–007) may not slip.
- After Sprint 1, velocity is re-measured. If actual < 20, apply cuts in the order below before moving any must-have.
- Each sprint keeps ~10% slack inside the estimates. Sprint 7 has an explicit 5-point bug buffer.

**Cut order (first to go → last)**

1. Nice-to-have: CORE-055 (CLAUDE.md fallback), CORE-054 (provider recorder), CORE-053 (Docker ExecEnv spike)
2. Should-have: CORE-056 (teabridge → TUI teammate writes the 20-line bridge themselves), CORE-049 (perf pass → only measure, don't optimize), CORE-046 (extension examples → docs only),
   CORE-043 (SummaryCompactor → digest only), follow-up queue part of CORE-028
3. Reduce must-have scope without dropping a ticket: CORE-030 hints → whitespace-only. CORE-032/033 Go fallback →
   files only, no nested `.gitignore` negation. CORE-040 → no 10k-event volume test.
4. Only then move a must-have ticket to a later sprint, and announce any milestone in §5 that moves.

**Never cut:** contracts freeze (Sprint 0), abort consistency, stale-write protection, atomic writes, edit preservation
of EOL/BOM, cross-platform CI.

**Priority summary**

| Priority | Tickets | Points |
|---|---|---|
| Must-have | 49 | 175 |
| Should-have | 4 | 10 |
| Nice-to-have | 3 | 6 |

## 8. Progress log

Updated at the end of each sprint: done, slipped, re-estimates, velocity.

| Sprint | Planned | Done | Slipped | Notes |
|---|---|---|---|---|
| 0 | 30 | 30 (CORE-001…009) | none in code; external items pending (below) | Demo green. Velocity on target. |
| 1 | 25 | 25 (CORE-010…016, 056) | none | Demo green. |
| 2 | 24 | 24 (CORE-017…023) | none | Demo green (`-scenario files`). |
| 3 | 21 | 21 (CORE-024…028) | 3 abort-matrix rows deferred to CORE-045 (hooks) | Demo green (`bash`, `abort`, `steer`). |
| 4 | 25 | 25 (CORE-029…035) | none | Demo green (`fix-bug`). |
| 5 | 21 | 21 (CORE-036…040) | none | Demo: `larp-rpc --mock`, conformance suite. |
| 6 | 20 | 20 (CORE-041…046) | none (CORE-041 tokenizer check closed 2026-10-24, below) | Demo green (`long-session`, `extensions`). |
| 7 | 19 (+6 stretch) | 25 (CORE-047…055, stretch included) | RC tag and teammate sign-offs (external, below) | Demo green from a clean clone (`make check`, `make cover`, `make vulncheck`, `-scenario fix-bug`). |

### Sprint 0 review (2026-10-22)

**Done:** all 9 tickets. 4 packages have tests. Coverage: contract 99.2%, larptest 99.2%, archtest 90.4%,
covercheck 88.9%.

**Pending (not doable from the repo alone):**
- CI has not run on GitHub yet (no remote). The workflow passes actionlint.
- Teammate sign-offs on the contracts.
- Module path confirmation (D-002), which blocks the `core/v0.1.0` tag.

**Changes vs. plan:**
- golangci-lint is pinned in a `tools/` module outside `go.work` (D-027).
- Layer table corrected: `agent` sits above `session`/`prompt`/`compaction`/`extension` (D-026).
- Provider events are named `Stream*` (D-031).
- `ExecEnv` gained `OpenFile` and a streaming `CreateTemp`, and `ToolContext` gained `Model` (D-033).
- `FileTracker` uses a single digest-based `Record` instead of `RecordRead`/`RecordWrite` (D-034). CORE-018's
  criteria now read "Record/Check/Forget".
- Two event-ordering rules pinned down: user messages come inside the turn, and every tool call gets exactly one
  `tool_execution_start` and one `tool_execution_end`.
- Added `larptest.CheckEventOrder` and doc-example tests (not in the plan; they make later golden tests cheaper).

**Re-estimates:** no change for Sprints 1–7.

### Sprint 1 review (2026-10-22)

**Done:** all 8 tickets. Coverage: agent 97.5%, event 98.7%, tool 98.7%, teabridge 97.9%.

**Bugs found and fixed by the test discipline:**
- **Abort misreported (assembler).** A `select` race reported a cancelled stream as a provider protocol
  violation. Found with `-count` stress runs, then fixed and verified 200 times.
- **Unclosed blocks (assembler).** Blocks never closed before `done` are now treated as protocol violations. The
  mock's "bad index" exposed the gap.
- **Invalid tool content (loop).** Tools returning non-text/image content are now rejected at the boundary.
  Otherwise they would have produced undecodable messages.
- **Events are shared.** Events are shared pointers between consumers. This is now documented as read-only, and
  `teabridge` builds new merged events instead of mutating.

**Changes vs. plan:**
- CORE-011 and CORE-012 were committed together, as were CORE-014 and CORE-015 (the code is one unit).
- `tool.Fail` replaces the planned printf-style `Errorf` (D-036).

**Re-estimates:** none. The TUI teammate can start on `teabridge` + `examples/tea` now.

### Sprint 2 review (2026-10-22)

**Done:** all 7 tickets. Coverage: execenv 91.0%, tool 99.2%, tool/builtin 94.6%, agent 97.1%. The scheduler
tests ran 50 times under the race detector with no failures.

**Found and fixed along the way:**
- **Symlinks.** An atomic write through a symlink would have replaced the link with a regular file. Writes now go
  to the link's target.
- **Windows paths.** Drive-relative paths such as `C:foo` are rejected, because they resolve against a different
  directory than intended.
- **No tracker.** File tools assumed a FileTracker always exists. They now work, without stale protection, when
  an agent has none.
- **Invisible characters.** The authoring path turned `\ufeff`/`\ufffd` escapes into raw characters. A scan
  now runs after every Go file written.

**Changes vs. plan:**
- The `write` option is `AllowBlindOverwrite` (zero value = safe), replacing `RequireReadBeforeOverwrite` (D-038).
- `write`'s overwrite diff is still pending CORE-031, as planned.

**Re-estimates:** none.

### Sprint 3 review (2026-10-23)

**Done:** all 5 tickets. Process-tree kill is verified on macOS natively and on Linux in Docker (`make
test-linux`). Windows is cross-compiled and vetted, and its tests run in CI.

**Found and fixed along the way:**
- **Hang on ignored SIGTERM (Exec).** Escalation to SIGKILL happened only after `Wait` returned, so a process
  that ignores SIGTERM would hang `Exec` forever. Fixed before the first test run.
- **Data race (abort matrix).** A pid-file poller started before the agent existed, so it could read the agent
  while it was being written.
- **Flaky ordering test (scheduler).** It released the slow call from inside the fast tool rather than on the emitted
  end event. 300 runs clean after the fix.
- **Lost queued messages (queues).** Messages drained just before a max-turns or abort stop could be lost. They are
  now requeued for the next run.
- **Test portability.** `printf '\xHH'` doesn't work in dash, BSD `seq` prints `1e+06`, and stdout/stderr
  ordering isn't guaranteed across pipes. All found on Linux; the tests now use portable forms.

**Changes vs. plan:**
- The abort rows for `BeforeToolCall`/`AfterToolCall` move to CORE-045, where the hooks exist. Steering is covered
  by its own tests.
- Background processes started by a command that exits normally keep running, on both OSes (D-039).

**Re-estimates:** none.

### Sprint 4 review (2026-10-23)

**Done:** all 7 tickets. Coverage: textedit 98.5%, ignore 98.1%, tool/builtin about 92%, headless 97%. The edit
engine was fuzzed for over 15M executions. The ignore matcher is verified against `git check-ignore`. grep and find
share one suite run against both backends on macOS and Linux.

**Found and fixed:**
- **BOM handling (fuzzer, 2 bugs).** U+FEFF in the middle of a file was stripped from `oldText`, and a stripped
  BOM changed which text matched.
- **Test oracle (fuzzer).** The inverse check ignored overlapping occurrences.
- **Infinite loop (refactor).** The new `findAll` ran before the empty-pattern guard. Caught by the test timeout.
- **Hint wording.** Mixed-indent hints reported a width instead of the indentation kind.
- **ripgrep `--glob`.** It overrides ignore files, so the glob is now applied as a result filter (D-043).
- **gitignore `dir/**`.** It matched the directory itself. Caught by the comparison with git.

**Changes vs. plan:**
- The gitignore matcher is our own package rather than a library (spike outcome, D-043).
- `RunTask` rejects `Persist` and `Extensions` explicitly until CORE-038 and CORE-045.

**Re-estimates:** none. The benchmark teammate can integrate with `headless.RunTask` now.

### Sprint 5 review (2026-10-23)

**Done:** all 5 tickets. Sessions persist as JSONL (resume, branch, fork, list). The engine is driven over RPC by
the real `larp-rpc` binary in a language-neutral conformance suite. `RunTask` gained `Persist`.

**Found and fixed along the way:**
- **Slow session open.** A ~50 MB session took 3.1 s against a 2 s budget. Profiling showed allocation churn from
  nested union decoding, so messages and blocks now decode in one pass. A differential fuzz test keeps the fast and
  typed decoders in agreement.
- **Panic in `rpc.stop`.** It unlocked a mutex the shutdown path didn't hold. Found by review before the first run.
- **Non-repeatable tests.** Tests registering a provider panicked under `-count>1`, which CI's weekly `-count=20`
  job would have hit. All now use `sync.Once`.
- **Process slip.** One commit (CORE-040) was made with a lint failure because the command chain wasn't gated. It
  was amended, and commits are now `&&`-gated on `make check` and `make test`.

**Changes vs. plan:**
- CORE-036/037 were committed together, as they share one implementation.
- `compact` over RPC answers `unsupported` until CORE-042.

**Re-estimates:** none. The web-UI teammate can drive the engine over `larp-rpc` now, and the TUI teammate can build
a session picker from `list_sessions`/`resume_session`.

### Sprint 6 review (2026-10-23)

**Done:** all 6 tickets.
- Long sessions compact automatically (threshold, provider overflow, or on request). The session file keeps every
  message.
- The system prompt is built from the base instructions, tool notes, `AGENTS.md` files and the environment, and is
  rebuilt only when an input changes.
- Compiled-in extensions can add, replace, block, rewrite and observe. `bashguard` and `cachebreak` are the
  worked examples, and `docs/extensions.md` is the guide.

**Found and fixed along the way:**
- **Compaction never ran on small models.** The default response reserve (16k) exceeded the whole window of models
  with 16k or less, giving a limit of 0. The default reserve is now capped at half the window. Found by the
  `long-session` demo.
- **One failed attempt disabled compaction for the run.** After a threshold compaction found nothing to cut, it was
  never retried in that run, even as the context kept growing. It is now retried once the context has grown by a
  quarter of the kept tail.
- **`seq` restarted over RPC.** The server replaces its agent on session switches, and each agent numbered events
  from 1. New agents now continue from the previous agent's last `seq`. Found when the conformance scenario first
  produced events after `new_session`.
- **Panic on an out-of-range keep index** from a compactor. It is now validated, and an unusable result leaves the
  context unchanged.
- **Hook-modified arguments were not executed.** The executor passed the model's original arguments to the tool. It
  now runs the prepared (possibly modified) arguments.
- **Possible deadlock.** The system-prompt builder emitted an event while holding the agent lock. Fixed before the
  first run.

**Changes vs. plan:**
- The RPC `compact` response is `{"runId"}`; token counts arrive in `compaction_end` (D-045).
- A new optional field, `CompactionResult.Warning`, lets a compactor report a fallback (CORE-043).
- Headless runs leave out the global `AGENTS.md`, so benchmark results do not depend on the machine (D-048).
- `examples/extensions` is layer 6, so the demo binaries can import the example extensions.

**Tokenizer accuracy (CORE-041), verified 2026-10-24:** the bytes/4 estimate was checked against tiktoken's
`cl100k_base` and `o200k_base` encodings on this repository's own text. It is within the ±25% criterion
everywhere, but it always undercounts:

| Text | Estimate vs `cl100k_base` | vs `o200k_base` |
|---|---|---|
| Go source (181 files, 946 KB) | −12.7% | −12.8% |
| Markdown (68 files, 345 KB) | −5.3% | −5.0% |
| JSON/JSONL fixtures (21 files, 32 KB) | −21.3% | −22.1% |

JSON-heavy tool results come closest to the bound. The error only applies to messages added since the last
provider-reported usage, and the reserve absorbs it, so the constant stays at 4. Neither encoding is a Claude
tokenizer, so the provider teammate should still compare against real counts when the first real provider lands.

**Re-estimates:** none. The caching teammate can ship as an extension now (see `cachebreak`), and the benchmark
teammate can pass extensions to `RunTask`.

### Sprint 7 review (2026-10-23)

**Done:** all 9 tickets, including the three nice-to-haves.
- **Coverage:** gates on every package, 80% overall. Every un-gated package carries a written reason, enforced by
  `covercheck`.
- **Cross-platform hardening:** checked on macOS, on Linux in Docker, and by cross-compiling for Windows.
- **Performance:** budgets measured and enforced (`docs/perf.md`).
- **Docs:** runnable `Example` tests and a per-workstream integration guide in the README.
- **Release candidate:** contract version `1.0.0`, `govulncheck` clean, changelogs written.
- **Bug-bash:** five new fuzz targets.
- **Optional extras:** a Docker `ExecEnv` that runs the whole tool suite in a container, a provider recorder, and the
  `CLAUDE.md` fallback.

**Found and fixed along the way:**
- **A safety test that tested nothing.** The SIGKILL-escalation test passed because its child died from SIGTERM
  anyway, so escalation never ran. Replaced with a helper process that really ignores SIGTERM, covering both
  escalation paths.
- **grep backends disagreed.** The Go fallback kept context lines after the match limit and ripgrep did not.
- **`/var` vs `/private/var`.** Writes were refused when the working directory was spelled differently from the
  resolved path (macOS temp dirs, symlinked checkouts).
- **Slow aborts in containers without init.** Killed orphans stay zombies there, and the process-group wait counted
  them as alive, adding about 2.5 s to every aborted command.
- **Goroutine leak in `rpc.Serve`** after a `shutdown` command, found by the new RPC fuzzer's seed.
- **Vulnerable dependencies.** `govulncheck` found standard-library issues reachable from our code in Go 1.26.0
  and one in `golang.org/x/text`. The minimum is now Go 1.26.10 and x/text v0.39.0.
- **A wrong demo command.** The plan's `govulncheck ./core/...` cannot run from the repository root. It is now
  `make vulncheck`.

**Not done (needs people or infrastructure):**
- **The `core/v1.0.0-rc.1` tag** waits on two things: confirming the module path (D-002) and every teammate
  confirming their integration builds against the RC.
- **CI has never run** (no remote). The Windows tests and the optional `docker-env` job have therefore never
  executed. Everything else was run locally, on macOS and on Linux in Docker.
- ~~**CORE-041's tokenizer-accuracy check** (Sprint 6).~~ Closed 2026-10-24: within ±25% of two reference
  tokenizers (see the Sprint 6 review).

### Project retro

- **Velocity:** 185 committed points across 8 sprints, all delivered, plus the 6 stretch points (191 in total).
- **What worked:**
  - Contracts frozen early and checked by tests: event order, conversation consistency, no `any`, and layering.
  - Committing only when `make check`, `make test` and `make cover` all pass.
  - Running demos and fuzzers on purpose. They found more real bugs than reviews did: the compaction limit on small
    models, `seq` continuity over RPC, and the leak in `Serve`.
- **What to repeat:** whenever a test passes suspiciously fast, check that it reaches the code it claims to test.
  Coverage of `kill()` at 0% exposed one that never had.
- **What hurt:** no remote, so no CI signal for Windows. That is the first thing to fix once the module path is
  confirmed.
