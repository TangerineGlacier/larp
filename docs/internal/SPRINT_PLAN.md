# L.A.R.P. core engine: sprint plan

Owner: core engine (`core/`) · Sprint length: 1 week · Team: one developer + Claude · Status: **Sprints 0–13 done (merged to `main` 2026-11-15); Phase 3 (Sprints 14–20) done: Sprints 14–18 merged to `main` (PR #8), Sprints 19–20 on branch `sprint-19-20-tools-mcp` (2026-11-25); TUI track: Sprint T1 done 2026-11-21, T2–T3 in progress (see §8)**

Companion docs: [`ARCHITECTURE.md`](../ARCHITECTURE.md) · tickets in [`tickets/`](tickets/) (one GitHub-issue-ready file per ticket).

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

### Phase 2: pi alignment (planned 2026-11-12)

Phase 2 brings the engine in line with pi (reference: `Builders-Lodge/pi` at `ab74d4624`) and with `PLAN.md`:
pi's message, system-prompt and session shapes; pi's RPC commands; hooks and a compaction contract for the decision
layer; pi's edit and search behaviour; real models through Bifrost; and a usable `larp` CLI. The decisions behind it
are D-053 to D-062 in `DECISIONS.md`. The breaking contract change (2.0.0) was approved offline by every teammate.

6 sprints (8–13), 32 tickets (CORE-057…088), **118 points** (113 must-have). Same velocity assumption.

| Sprint | Name | Goal (short) | Points | Must / Should / Nice |
|---|---|---|---|---|
| 8 | Unblock and pi message shapes | CI green; pi messages, system messages and model info; engine migrated | 20 | 20 / 0 / 0 |
| 9 | Pi sessions and RPC shape | Session v3 opens in pi; RPC speaks pi's commands | 19 | 19 / 0 / 0 |
| 10 | RPC parity, decision hooks, compaction contract, RC | Contract 2.0.0 complete; core/v1.0.0-rc.1 tagged | 23 | 23 / 0 / 0 |
| 11 | Tools to pi's behaviour | Fuzzy edits; rg/fd with verified downloads; hidden files | 19 | 16 / 3 / 0 |
| 12 | Real models through Bifrost | core/bifrostx, pi's model catalog, Go 1.27.3 | 17 | 15 / 2 / 0 |
| 13 | Usable harness and skills | `larp -p` fixes a real bug; settings, keys, skills | 20 | 20 / 0 / 0 |

### Phase 3: decision layer and auto mode (planned 2026-11-15)

Phase 3 builds `PLAN.md` D0 to D3 on the hooks from Phase 2 (D-062): classifier backends, a policy file and a decision
log (D0), routing (D1), context and caching (D2), and tool, skill and MCP selection (D3). Every decision hook starts in
shadow mode and is measured by an eval before it acts.

Auto mode for tool calls is part of it: an "ask" verdict that hosts answer (TUI, RPC with pi's `extension_ui_request`,
terminal), permission modes (`ask`, `auto`, `off`) with hard deny and allow rules, and a risk-tier classifier (`read`,
`edit`, `exec`, `external`, `destructive`) plus an intent check. PLAN puts the risk tiers in D3; they are pulled forward to Sprints
15 and 16 because they need only D0, and every later hook benefits from an approval path.

37 tickets (CORE-089…125), **133 points** (114 must-have; CORE-125 added 2026-11-21). Same velocity assumption. Contract changes are additive
(contract 2.1.0). D4 (memory), S1, L1, L2 and F1 are not ticketed yet. M7
(the full TUI) stays with the TUI teammate; its first cut is `larp`'s interactive mode in `core/cmd/larp` (D-071).

| Sprint | Name | Goal (short) | Points | Must / Should / Nice |
|---|---|---|---|---|
| 14 | Decision foundation: classifiers, policy, log | Classifier backends, policy and decision log in place, tested on mocks | 20 | 20 / 0 / 0 |
| 15 | Shadow mode and the approval contract | Every decision hook runs in shadow on replayed sessions; hosts can answer an "ask" | 19 | 14 / 5 / 0 |
| 16 | Auto mode: permission rules and risk tiers | Decision backends chosen by a bake-off; `--permission-mode auto` classifies tool calls by risk tier, gated by an eval set | 21 | 19 / 2 / 0 |
| 17 | Routing (PLAN D1) | Verify-then-escalate and a request router, measured against single-model runs; a hosted decision backend | 21 | 21 / 0 / 0 |
| 18 | Context management (PLAN D2) | Relevance eviction and the decision-model compactor; cache breakpoints sent | 19 | 16 / 3 / 0 |
| 19 | Caching and tool selection (PLAN D2, D3) | Deferred tools with search and a decision-made shortlist | 17 | 8 / 6 / 3 |
| 20 | MCP and Phase 3 close (PLAN D3) | MCP tools through the same permission gate; Phase 3 release | 16 | 16 / 0 / 0 |

### TUI track: the interactive TUI (planned 2026-11-21)

PLAN M7, built in `core/cmd/larp/internal/tui` on `core/app` (D-071, D-088). Sprint T1 is done; T2 and T3 are planned; T4 (TUI enhancements) is planned 2026-11-25.
OAuth subscription logins (PLAN L1) are not planned: Anthropic does not allow third-party tools to use Claude
subscription credentials, so Anthropic stays on API keys (see the Sprint T1 review).

| Sprint | Name | Goal (short) | Points | Must / Should / Nice |
|---|---|---|---|---|
| T1 | TUI on app.Runtime: models, keys and approvals | TUI decoupled; /model, /login, approvals | 17 | 17 / 0 / 0 |
| T2 | TUI as a daily driver | A full day in the TUI: editor, sessions, footer, transcript | 19 | 19 / 0 / 0 |
| T3 | TUI controls and reach | Approvals over RPC, approval rules, custom providers | 11 | 5 / 6 / 0 |
| T4 | TUI enhancements | Diffs, thinking, collapsible output, model picker and models.dev, settings view, speed, light terminals | 33 | 11 / 22 / 0 |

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

### Sprint 8: Unblock and pi message shapes

**Sprint goal:** CI is green on three OSes, and the contract's messages, system prompt and model info have pi's shapes, with the whole engine migrated.

**Committed points:** 20

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-057](tickets/CORE-057.md) | Fix CI: Windows race tests, Ubuntu flake hunt, docker-env job | 3 | Must-have | none |
| [CORE-058](tickets/CORE-058.md) | Contract 2.0: pi message and content-block shapes | 5 | Must-have | none |
| [CORE-059](tickets/CORE-059.md) | Migrate the engine to pi message shapes | 5 | Must-have | CORE-058 |
| [CORE-060](tickets/CORE-060.md) | System messages in the transcript (replaces SystemPart) | 5 | Must-have | CORE-058 |
| [CORE-061](tickets/CORE-061.md) | ModelInfo aligned with pi's Model | 2 | Must-have | CORE-058 |

#### Tickets

##### CORE-057: Fix CI: Windows race tests, Ubuntu flake hunt, docker-env job

**Sprint:** 8 · **Points:** 3 · **Priority:** Must-have · **Area:** `ci` · **Depends on:** none

CI first ran on 2026-10-23 and has failed on every run since: `test (windows-latest, go minimum)` fails in `Test (race)`, `test (ubuntu-latest, go stable)` fails in `Repeated test run (flake hunt)`, and the optional `docker env` job fails in `Test through docker exec`. Find each root cause and fix it.

**Acceptance criteria**

- [ ] Root cause of each failing job written in the PR (and in `DECISIONS.md` if it changes a rule)
- [ ] Push and scheduled runs green on Linux, macOS and Windows, including the flake hunt, on two consecutive runs
- [ ] `docker env` job green, or explicitly marked non-blocking with a written reason
- [ ] README, `CHANGELOG.md` and the Sprint 7 review no longer say CI has never run

##### CORE-058: Contract 2.0: pi message and content-block shapes

**Sprint:** 8 · **Points:** 5 · **Priority:** Must-have · **Area:** `contract` · **Depends on:** none

Reshape `contract/message.go` to pi's types (`packages/ai/src/types.ts`, `pi` at `ab74d4624` (`Builders-Lodge/pi`)). Field names and JSON tags match pi exactly. larp-only data stays as optional fields that pi ignores (D-053).

**Acceptance criteria**

- [x] Roles `user`, `assistant`, `toolResult`, `system` (system shape lands in CORE-060)
- [ ] Blocks: `text{text, textSignature?}`, `thinking{thinking, thinkingSignature?, redacted?}`, `image{data, mimeType}`, `toolCall{id, name, arguments, argumentsError?, thoughtSignature?, namespace?}`
- [ ] User `content` decodes from a string or a block list; encoding follows pi
- [ ] `StopReason` is pi's set (`stop`, `length`, `toolUse`, `error`, `aborted`, plus `pending`/`deferred` decoded)
- [ ] `Usage{input, output, cacheRead, cacheWrite, cacheWrite1h?, reasoning?, totalTokens, cost{input, output, cacheRead, cacheWrite, total, totalFromProvider?}}`
- [ ] Assistant: `api, provider, model, responseModel?, responseId?, thinkingLevel?, providerThinkingLevel?, usage, stopReason, errorMessage?, timestamp, durationMs?`. Tool result: `toolCallId, toolName, content, details?, isError, timestamp, durationMs?`
- [ ] larp extras, all optional: message `id`, user `origin`, `cacheHint` on messages and blocks
- [ ] Golden fixtures taken from pi's own message JSON decode and re-encode to the same JSON (key order aside)
- [ ] Sealed unions, no-`any` and layering archtests still pass

##### CORE-059: Migrate the engine to pi message shapes

**Sprint:** 8 · **Points:** 5 · **Priority:** Must-have · **Area:** `agent` · **Depends on:** CORE-058

Move every package onto the CORE-058 types in one cut-over (D-056: no deprecation window).

**Acceptance criteria**

- [ ] Assembler, loop, tools, compaction (digest and summary), headless, rpc, teabridge and examples compile and pass on the new types
- [ ] `larptest.MockProvider` script format and every fixture stream regenerated; `CheckEventOrder` and `AssertConsistent` unchanged in meaning
- [ ] `docs/events.md` examples regenerated from the fixtures
- [ ] Coverage gates in `core/coverage.json` still met

##### CORE-060: System messages in the transcript (replaces SystemPart)

**Sprint:** 8 · **Points:** 5 · **Priority:** Must-have · **Area:** `prompt` · **Depends on:** CORE-058

Adopt pi's `SystemMessage{content, sections, toolsAdded, toolsRemoved, timestamp}` (D-054). The system prompt and tool set live in the conversation, and changes are appended where they happen instead of rewriting the prefix.

**Acceptance criteria**

- [ ] `Request.System` and `SystemPart` removed; the leading system message carries the base prompt, sections and `toolsAdded`
- [ ] Sections are keyed by the old part IDs (`base`, `tools`, `agents:<path>`, `env`, `ext:<name>`); `PromptContributor` returns sections
- [ ] When tools or sections change between turns, an update system message is appended (section replace, `null` removes, `toolsAdded`/`toolsRemoved`); earlier request bytes stay identical (stable-prefix test)
- [ ] `Request.Tools` is derived from the transcript, as pi's `utils/transcript.ts` does
- [ ] Per-section cache hints as a larp extra (`sectionCacheHints`, optional map)
- [ ] System messages are persisted in the session, so a resumed session knows what the model saw
- [ ] contracts.md tells providers without native support how to collapse updates into the leading message

##### CORE-061: ModelInfo aligned with pi's Model

**Sprint:** 8 · **Points:** 2 · **Priority:** Must-have · **Area:** `provider` · **Depends on:** CORE-058

Rename and extend `ModelInfo` to pi's `Model` fields so pi's catalog can be embedded (CORE-082).

**Acceptance criteria**

- [ ] Fields `id, name, api, provider, contextWindow, maxTokens, reasoning, input, cost{input, output, cacheRead, cacheWrite}` (per million tokens)
- [ ] Compaction budget and cost computation use the new fields
- [ ] Provider registry unchanged

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| All | **Breaking:** pi-shaped messages land on `main` (approved offline, D-056). Rebuild against `main` once CORE-059 merges. |
| Caching | Cache hints move from `SystemPart` to `sectionCacheHints` and stay on blocks and messages. |
| TUI / Web UI | Render the new message fields; events keep their shape. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Pi message fixtures round-trip
- [ ] Stable-prefix test passes with a mid-run tool change
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| The cut-over breaks teammates mid-sprint | Land CORE-058/059 together; announce before merging |
| CI root causes take longer than 3 points | CI fix goes first; slip CORE-061 if needed |

#### Demo

```bash
go run ./core/examples/minimal -scenario fix-bug   # pi-shaped messages end to end
```

---

### Sprint 9: Pi sessions and RPC shape

**Sprint goal:** Sessions use pi's v3 format and open in pi, and the RPC speaks pi's command and response shape.

**Committed points:** 19

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-062](tickets/CORE-062.md) | Pi's coding-agent message roles | 3 | Must-have | CORE-059 |
| [CORE-063](tickets/CORE-063.md) | Session format v3: header and entries | 5 | Must-have | CORE-062 |
| [CORE-064](tickets/CORE-064.md) | Session projection and tree operations on v3 | 3 | Must-have | CORE-063 |
| [CORE-065](tickets/CORE-065.md) | Pi session compatibility tests | 3 | Must-have | CORE-064 |
| [CORE-066](tickets/CORE-066.md) | RPC: pi's command and response shape | 5 | Must-have | CORE-059 |

#### Tickets

##### CORE-062: Pi's coding-agent message roles

**Sprint:** 9 · **Points:** 3 · **Priority:** Must-have · **Area:** `contract` · **Depends on:** CORE-059

Add pi's `AgentMessage` roles from `packages/coding-agent/src/core/messages.ts` and their conversion to model messages (pi's `convertToLlm`).

**Acceptance criteria**

- [ ] `compactionSummary{summary, tokensBefore, timestamp}` replaces the `UserMessage` with `origin: compaction_summary`
- [ ] `branchSummary{summary, fromId, timestamp}`
- [ ] `bashExecution{command, output, exitCode, cancelled, truncated, fullOutputPath?, excludeFromContext?, timestamp}` (used by RPC `bash`, CORE-068)
- [ ] `custom{customType, content, display, details?, timestamp}` for extension-injected messages
- [ ] Conversion to provider messages matches pi's tests for each role

##### CORE-063: Session format v3: header and entries

**Sprint:** 9 · **Points:** 5 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-062

Replace the larp v1 session format with pi's v3 (D-053). v1 support is dropped with no converter (D-053).

**Acceptance criteria**

- [ ] Header `{type: session, version: 3, id, timestamp (ISO), cwd, parentSession?}`
- [ ] Entry base `{type, id, parentId, timestamp (ISO)}`; entries `message`, `model_change{provider, modelId}`, `thinking_level_change`, `usage`, `compaction`, `branch_summary`, `custom`, `custom_message`, `context_edit`, `label`, `session_info`, with pi's fields
- [ ] larp's `branch` entry kept as a larp-only entry type
- [ ] Unknown entry types preserved verbatim; files with `version` other than 3 refused with a clear error
- [ ] Torn-line repair, 0600 permissions and single-write appends kept (D-044); fuzz and differential decoder tests updated

##### CORE-064: Session projection and tree operations on v3

**Sprint:** 9 · **Points:** 3 · **Priority:** Must-have · **Area:** `session` · **Depends on:** CORE-063

Rebuild the in-context view from v3 entries as pi's `session-manager.ts` does, and move resume, branch, fork and list onto it.

**Acceptance criteria**

- [ ] Projection applies `context_edit` and `compaction` entries and restores model and thinking level on resume
- [ ] Fork sets `parentSession` in the new header; branch keeps working within a file
- [ ] `label` and `session_info` replace larp's `metadata` entry; listing reads names from `session_info`
- [ ] Refuses branch points that would leave tool calls without results (as today)

##### CORE-065: Pi session compatibility tests

**Sprint:** 9 · **Points:** 3 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-064

Prove the pi-shaped goal (D-053): pi can open larp sessions and larp can load pi's.

**Acceptance criteria**

- [ ] Session fixtures from pi's test suite load and project in larp to the same messages
- [x] Sessions written by larp open in pi through a small Node script using pi's session manager, run in a CI job against the pinned pi commit
- [x] larp-only fields and entry types are ignored by pi without errors
- [ ] Known gaps listed in `docs/contracts.md` (for example, pi may not rebuild a decision-compacted view)

##### CORE-066: RPC: pi's command and response shape

**Sprint:** 9 · **Points:** 5 · **Priority:** Must-have · **Area:** `rpc` · **Depends on:** CORE-059

Adopt pi's command names, parameters and responses from `modes/rpc/rpc-types.ts` (`pi` at `ab74d4624` (`Builders-Lodge/pi`)). Events keep larp's shape (D-055).

**Acceptance criteria**

- [ ] `prompt{message, images?, streamingBehavior?}`, `steer`/`follow_up{message, images?}`, `set_model{provider, modelId}`, `new_session{parentSession?}`, `fork{entryId}` returning `{text, cancelled}`, `compact{customInstructions?}`
- [ ] Responses `{type: response, id?, command, success, data?}` or `{…, success: false, error}`; larp's error `code` kept as an extra field; `id` optional
- [ ] Event lines written bare, as pi does; the `ready` line kept as a larp extra
- [ ] larp extras kept: `list_sessions`, `branch`, `shutdown`; `resume_session` replaced by pi's `switch_session`
- [ ] Conformance suite in `core/rpc/testdata/conformance` rewritten; `docs/rpc.md` updated

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | **Breaking:** RPC commands and responses switch to pi's shape (CORE-066). |
| TUI | Session picker reads names from `session_info`. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Pi compatibility CI job green
- [ ] RPC conformance suite green
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| pi's session manager needs Node in CI | Separate job with pinned Node and pi commit |
| pi ignores larp extras less gracefully than expected | CORE-065 finds it early; rename extras or move them into `custom` entries |

#### Demo

```bash
go run ./core/cmd/larp-rpc --mock core/examples/scripts/hello.json --cwd . --memory
```

---

### Sprint 10: RPC parity, decision hooks, compaction contract, RC

**Sprint goal:** Contract 2.0.0 is complete (pi's RPC commands, decision-layer hooks, per-message compaction plans) and tagged as `core/v1.0.0-rc.1`.

**Committed points:** 23

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-067](tickets/CORE-067.md) | RPC: pi's session, model and state commands | 5 | Must-have | CORE-066, CORE-064 |
| [CORE-068](tickets/CORE-068.md) | RPC: queue modes, user bash, auto-compaction and auto-retry toggles | 3 | Must-have | CORE-066, CORE-062 |
| [CORE-069](tickets/CORE-069.md) | Hooks for the decision layer | 5 | Must-have | CORE-059, CORE-060 |
| [CORE-070](tickets/CORE-070.md) | Compaction contract: per-message plan | 5 | Must-have | CORE-064, CORE-069 |
| [CORE-071](tickets/CORE-071.md) | Contract 2.0.0: docs, changelog and migration notes | 3 | Must-have | CORE-061, CORE-065, CORE-067, CORE-068, CORE-069, CORE-070 |
| [CORE-072](tickets/CORE-072.md) | Release candidate core/v1.0.0-rc.1 on contract 2.0.0 | 2 | Must-have | CORE-057, CORE-071 |

#### Tickets

##### CORE-067: RPC: pi's session, model and state commands

**Sprint:** 10 · **Points:** 5 · **Priority:** Must-have · **Area:** `rpc` · **Depends on:** CORE-066, CORE-064

Add the pi commands that read or change sessions, models and thinking level.

**Acceptance criteria**

- [ ] `get_available_models`, `cycle_model`, `set_thinking_level`, `cycle_thinking_level`, `get_available_thinking_levels`
- [ ] `get_session_stats`, `switch_session`, `clone`, `get_fork_messages`, `get_entries{since?}`, `get_tree`, `get_last_assistant_text`, `set_session_name`, `get_commands`
- [ ] Thinking level persisted as `thinking_level_change` entries
- [ ] Not added: `export_html` (PLAN non-goal) and `extension_ui_request` (comes with D3)

##### CORE-068: RPC: queue modes, user bash, auto-compaction and auto-retry toggles

**Sprint:** 10 · **Points:** 3 · **Priority:** Must-have · **Area:** `rpc` · **Depends on:** CORE-066, CORE-062

Add the pi commands that need small engine features.

**Acceptance criteria**

- [ ] `set_steering_mode` / `set_follow_up_mode` (`all` or `one-at-a-time`) and `clear_queue`, in the engine and RPC
- [ ] `bash{command, excludeFromContext?}` / `abort_bash` record a `bashExecution` message
- [ ] `set_auto_compaction`, `set_auto_retry`, `abort_retry`
- [ ] Abort and steering tests extended for the new queue modes

##### CORE-069: Hooks for the decision layer

**Sprint:** 10 · **Points:** 5 · **Priority:** Must-have · **Area:** `extension` · **Depends on:** CORE-059, CORE-060

Add the seams PLAN.md §3 needs (D-062). Additive to the extension API.

**Acceptance criteria**

- [ ] `PrepareRequest`: may change model, thinking level, active tools and messages for one request; runs before `TransformContext`
- [ ] `FinishTurn`: returns continue or end, and may switch the model (sticky)
- [ ] `BeforeCompact`: may adjust the compaction input or plan; `SessionEnd`: runs once when a session closes
- [ ] Tool `exposure` (`active`, `deferred`); activating a deferred tool appends `toolsAdded`
- [ ] Same fail-safe rules and `error{source: hook}` events as existing hooks; abort-matrix rows added
- [ ] `docs/extensions.md` updated

##### CORE-070: Compaction contract: per-message plan

**Sprint:** 10 · **Points:** 5 · **Priority:** Must-have · **Area:** `context` · **Depends on:** CORE-064, CORE-069

Change `CompactionResult` from a prefix cut to a per-message plan so the decision model can keep, summarize or drop each message (D-060). The decision-model compactor itself comes with D0/D2.

**Acceptance criteria**

- [ ] `CompactionResult{Plan []Disposition (keep/summarize/drop), Summaries}`; each contiguous summarized run becomes one summary in place
- [ ] Engine enforces: a tool call and its result share a disposition, the recent tail is kept, messages marked `pinned` (optional larp extra) are kept
- [ ] Persisted as a pi `compaction` entry for the leading cut plus `context_edit` entries for the rest; resume rebuilds the same view
- [ ] Digest and Summary compactors expressed as plans; an invalid plan falls back to the digest
- [ ] Property test over random transcripts

##### CORE-071: Contract 2.0.0: docs, changelog and migration notes

**Sprint:** 10 · **Points:** 3 · **Priority:** Must-have · **Area:** `docs` · **Depends on:** CORE-061, CORE-065, CORE-067, CORE-068, CORE-069, CORE-070

Close out the contract change for teammates.

**Acceptance criteria**

- [ ] `ContractVersion = "2.0.0"`; `CONTRACTS_CHANGELOG.md` entry with an old-to-new migration table
- [ ] `contracts.md`, `events.md`, `rpc.md`, `extensions.md` and `ARCHITECTURE.md` updated; type-index test passes
- [ ] Superseded decisions marked in `DECISIONS.md`

##### CORE-072: Release candidate core/v1.0.0-rc.1 on contract 2.0.0

**Sprint:** 10 · **Points:** 2 · **Priority:** Must-have · **Area:** `release` · **Depends on:** CORE-057, CORE-071

Tag the first RC (the earlier one was never tagged).

**Acceptance criteria**

- [ ] Module path confirmed with the project owner before tagging (D-057)
- [ ] `make check`, `make test`, `make cover`, `make vulncheck` green; CI green on three OSes
- [ ] `CHANGELOG.md` updated; every teammate confirms their integration builds against the tag

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| All | Pin `core/v1.0.0-rc.1` (contract 2.0.0). |
| Model selector | `PrepareRequest` and `FinishTurn` are the seams for routing. |
| Caching | `BeforeCompact` and the compaction plan affect cache prefixes; review CORE-070. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Compaction-plan property test passes
- [ ] Hook failure-isolation tests cover the new hooks
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Queue modes change steering semantics | Default stays `all`; abort matrix extended |
| Module path still a placeholder at tag time | CORE-072 asks the owner before tagging |

#### Demo

```bash
go run ./core/examples/minimal -scenario long-session
```

---

### Sprint 11: Tools to pi's behaviour

**Sprint goal:** `edit` applies pi's fuzzy matches, and `grep`/`find` use ripgrep and fd like pi, with verified downloads and the Go backend as fallback.

**Committed points:** 19

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-073](tickets/CORE-073.md) | Edit: apply pi's fuzzy matches | 5 | Must-have | CORE-059 |
| [CORE-074](tickets/CORE-074.md) | rg and fd downloader with pinned, verified binaries | 3 | Must-have | none |
| [CORE-075](tickets/CORE-075.md) | grep: pi's ripgrep behaviour | 5 | Must-have | CORE-074 |
| [CORE-076](tickets/CORE-076.md) | find: pi's fd behaviour | 3 | Must-have | CORE-074 |
| [CORE-077](tickets/CORE-077.md) | Align read, ls, write, bash and truncate with pi's current tools | 3 | Should-have | CORE-059 |

#### Tickets

##### CORE-073: Edit: apply pi's fuzzy matches

**Sprint:** 11 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-059

Port pi's fuzzy edit (`core/tools/edit-diff.ts`) (D-058), keeping larp's hints for total misses.

**Acceptance criteria**

- [ ] Exact match first; otherwise match in pi's normalized space (NFKC, trailing whitespace, quotes, dashes, special spaces) and apply
- [ ] Untouched lines copied byte-for-byte from the original, including line endings (pi `d448c51e2`), BOM and trailing newline
- [ ] Duplicate check runs in normalized space, as pi's does
- [ ] When even the fuzzy match fails, the error carries larp's hints (D-042)
- [ ] `Details` records that a fuzzy match was used, for UIs
- [ ] pi's edit-diff tests ported; existing fuzz targets still pass

##### CORE-074: rg and fd downloader with pinned, verified binaries

**Sprint:** 11 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** none

Get `rg` and `fd` the way pi's `utils/tools-manager.ts` does, but verified (D-059).

**Acceptance criteria**

- [ ] Uses a system `rg`/`fd` when present; otherwise downloads pinned versions into `$LARP_HOME/bin`
- [ ] SHA-256 of every release asset pinned in source; mismatch refuses the binary
- [ ] macOS, Linux and Windows on x64 and arm64
- [ ] `LARP_NO_DOWNLOAD=1` disables downloads (set in tests); on any failure the Go backend is used and one warning event is emitted
- [ ] Docker `ExecEnv`: uses binaries inside the container, documented how to provide them

##### CORE-075: grep: pi's ripgrep behaviour

**Sprint:** 11 · **Points:** 5 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-074

Match pi's `core/tools/grep.ts` (D-059).

**Acceptance criteria**

- [ ] `rg --no-config --json --line-number --color=never --hidden` (`.git/` excluded)
- [ ] Globs passed to ripgrep and matched relative to the search path (pi `6bf2ab9bb`); context lines from rg
- [ ] Limits, truncation notices and tool description match pi
- [ ] Go fallback follows the same rules (hidden files included); shared tests run on both backends

##### CORE-076: find: pi's fd behaviour

**Sprint:** 11 · **Points:** 3 · **Priority:** Must-have · **Area:** `tools` · **Depends on:** CORE-074

Match pi's `core/tools/find.ts` (D-059).

**Acceptance criteria**

- [ ] `fd --glob --color=never --hidden`, `--no-require-git` outside git repositories, `--max-results`
- [ ] Leading `./` in patterns ignored; Windows path patterns work
- [ ] Go fallback follows the same rules; shared tests run on both backends

##### CORE-077: Align read, ls, write, bash and truncate with pi's current tools

**Sprint:** 11 · **Points:** 3 · **Priority:** Should-have · **Area:** `tools` · **Depends on:** CORE-059

Compare the remaining tools with `pi` at `ab74d4624` (`Builders-Lodge/pi`) and adopt pi's limits, descriptions and notices where they don't conflict with a larp decision.

**Acceptance criteria**

- [ ] Differences listed in the PR; adopted ones tested
- [ ] Kept differences recorded in `DECISIONS.md` with the reason

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Benchmarking | Tool behaviour changes (fuzzy edits, hidden files); re-baseline benchmarks. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Shared search tests pass on both backends
- [ ] pi's edit tests pass
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Fuzzy edits change bytes the model didn't target (R1) | Only touched lines change; UIs see the fuzzy flag |
| Download hosts unreachable | Go fallback; `LARP_NO_DOWNLOAD` |

#### Demo

```bash
go run ./core/examples/minimal -scenario files
```

---

### Sprint 12: Real models through Bifrost

**Sprint goal:** The engine talks to real models through `core/bifrostx`, with pi's model catalog, on Go 1.27.3.

**Committed points:** 17

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-078](tickets/CORE-078.md) | Bifrost spike (PLAN M0) | 3 | Must-have | none |
| [CORE-079](tickets/CORE-079.md) | Go 1.27.3 workspace bump | 1 | Must-have | CORE-078 |
| [CORE-080](tickets/CORE-080.md) | core/bifrostx: streaming adapter | 5 | Must-have | CORE-078, CORE-079, CORE-060, CORE-061 |
| [CORE-081](tickets/CORE-081.md) | bifrostx: errors, retries and caching | 3 | Must-have | CORE-080 |
| [CORE-082](tickets/CORE-082.md) | Model catalog from pi | 3 | Must-have | CORE-061 |
| [CORE-083](tickets/CORE-083.md) | Real-model smoke tests | 2 | Should-have | CORE-081, CORE-082 |

#### Tickets

##### CORE-078: Bifrost spike (PLAN M0)

**Sprint:** 12 · **Points:** 3 · **Priority:** Must-have · **Area:** `provider` · **Depends on:** none

Throwaway program: stream one Anthropic request through Bifrost with thinking and a tool call, replay the signed thinking block on turn two, and cancel mid-stream.

**Acceptance criteria**

- [ ] All four behaviours work
- [ ] Binary size and build time measured; Bifrost version pinned
- [ ] Findings in `DECISIONS.md` (D-061)

##### CORE-079: Go 1.27.3 workspace bump

**Sprint:** 12 · **Points:** 1 · **Priority:** Must-have · **Area:** `tooling` · **Depends on:** CORE-078

Bifrost requires Go 1.27.3 (D-061).

**Acceptance criteria**

- [ ] `core/go.mod` and `go.work` (via `go work use`) at 1.27.3
- [ ] CI Docker image no longer `golang:1.26`
- [ ] README, D-025, `CHANGELOG.md` and risk R12 updated

##### CORE-080: core/bifrostx: streaming adapter

**Sprint:** 12 · **Points:** 5 · **Priority:** Must-have · **Area:** `provider` · **Depends on:** CORE-078, CORE-079, CORE-060, CORE-061

The only package that imports Bifrost (D-061). Registers providers through the existing registry.

**Acceptance criteria**

- [ ] Bifrost stream mapped to `Stream*` events: text, thinking with signatures, tool calls, usage
- [ ] System messages and section updates mapped to Bifrost; mid-conversation tool changes sent natively or collapsed
- [ ] depguard rule: nothing else imports Bifrost
- [ ] Registered names per provider (for example `anthropic`, `openai`)

##### CORE-081: bifrostx: errors, retries and caching

**Sprint:** 12 · **Points:** 3 · **Priority:** Must-have · **Area:** `provider` · **Depends on:** CORE-080

Complete the provider contract on top of CORE-080.

**Acceptance criteria**

- [ ] Overflow errors mapped to `context_overflow` for each supported provider
- [ ] Bifrost retries reported as `StreamRetry`; cancellation honoured
- [ ] `cacheHint` mapped to Bifrost cache control
- [ ] Conformance tests against recorded streams (provider recorder, CORE-054)

##### CORE-082: Model catalog from pi

**Sprint:** 12 · **Points:** 3 · **Priority:** Must-have · **Area:** `provider` · **Depends on:** CORE-061

Export pi's model catalog to JSON once and embed it.

**Acceptance criteria**

- [ ] Export script in `scripts/` (Node or Bun) against the pinned pi commit
- [ ] `go:embed` catalog; lookup by `provider/id`; pricing used for cost
- [ ] Refresh procedure documented

##### CORE-083: Real-model smoke tests

**Sprint:** 12 · **Points:** 2 · **Priority:** Should-have · **Area:** `testing` · **Depends on:** CORE-081, CORE-082

Opt-in tests against real APIs.

**Acceptance criteria**

- [ ] Run only when API keys are set; never in default CI
- [ ] Cover text, thinking and parallel tool calls; recordings replayable in CI

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| All | **Go 1.27.3** required (CORE-079). |
| Model selector | Providers come from `bifrostx`; build routing on top. |
| Benchmarking | Real models available to `headless.RunTask`. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Spike findings recorded
- [ ] Smoke tests pass locally with keys
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Bifrost size or API churn | Isolated in one package; version pinned |
| Provider-specific signature replay bugs | Spike covers replay before the adapter |

#### Demo

```bash
ANTHROPIC_API_KEY=… go test ./core/bifrostx -run Smoke
```

---

### Sprint 13: Usable harness and skills

**Sprint goal:** `larp -p` fixes a real bug with a real model, with settings, API keys and skills.

**Committed points:** 20

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-084](tickets/CORE-084.md) | cmd/larp: print and JSON modes (PLAN M4) | 5 | Must-have | CORE-080 |
| [CORE-085](tickets/CORE-085.md) | Settings, API keys and model resolver | 3 | Must-have | CORE-082 |
| [CORE-086](tickets/CORE-086.md) | Skills (rest of PLAN M5) | 5 | Must-have | CORE-060 |
| [CORE-087](tickets/CORE-087.md) | End to end on a real task (PLAN M4 done-when) | 2 | Must-have | CORE-084, CORE-085 |
| [CORE-088](tickets/CORE-088.md) | Bug-bash buffer | 5 | Must-have | none |

#### Tickets

##### CORE-084: cmd/larp: print and JSON modes (PLAN M4)

**Sprint:** 13 · **Points:** 5 · **Priority:** Must-have · **Area:** `cli` · **Depends on:** CORE-080

A usable command-line harness.

**Acceptance criteria**

- [ ] `larp -p "…"` prints the final answer; `--mode json` streams events as JSON lines
- [ ] Flags for model, thinking level, working directory, and continuing or resuming a session
- [ ] Built with Fang/Cobra like `larp-rpc`

##### CORE-085: Settings, API keys and model resolver

**Sprint:** 13 · **Points:** 3 · **Priority:** Must-have · **Area:** `cli` · **Depends on:** CORE-082

Minimal port of pi's `settings-manager.ts` and `model-resolver.ts`.

**Acceptance criteria**

- [ ] `$LARP_HOME/settings.json`: default model, thinking level, compaction settings
- [ ] API keys from environment variables per provider
- [ ] `provider/id` lookup with a suggestion on typos; shared by `larp` and `larp-rpc`

##### CORE-086: Skills (rest of PLAN M5)

**Sprint:** 13 · **Points:** 5 · **Priority:** Must-have · **Area:** `prompt` · **Depends on:** CORE-060

Port pi's `skills.ts`.

**Acceptance criteria**

- [ ] Discovery from `.agents/skills` and `$LARP_HOME/skills`; `SKILL.md` front matter parsed
- [ ] Skill descriptions in a `skills` system section; the model reads a full skill with `read`
- [ ] RPC `get_commands` lists skills

##### CORE-087: End to end on a real task (PLAN M4 done-when)

**Sprint:** 13 · **Points:** 2 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** CORE-084, CORE-085

Use `larp -p` with a real model to fix a small real bug.

**Acceptance criteria**

- [x] Run documented in the Sprint 13 review: model, cost, turns, what went wrong

##### CORE-088: Bug-bash buffer

**Sprint:** 13 · **Points:** 5 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** none

Time for integration bugs from teammates moving to contract 2.0 and from real-model use.

**Acceptance criteria**

- [x] Every bug fixed has a regression test

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| TUI | Can reuse settings and the model resolver. |
| All | Report integration bugs into the bug-bash buffer. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] Real-task run documented
- [ ] Demo below runs from a clean checkout
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Real-model behaviour exposes engine gaps | Bug-bash buffer |

#### Demo

```bash
go run ./core/cmd/larp -p "make the failing test pass"
```

---

---

### Sprint 14: Decision foundation: classifiers, policy, log

**Sprint goal:** Classifier backends, policy and decision log in place, tested on mocks.

**Committed points:** 20

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-089](tickets/CORE-089.md) | Classifier types in the contract | 3 | Must-have | CORE-069 |
| [CORE-090](tickets/CORE-090.md) | decide/classify: System One client | 5 | Must-have | CORE-089 |
| [CORE-091](tickets/CORE-091.md) | decide/classify: chat-model fallback backend | 3 | Must-have | CORE-089 |
| [CORE-092](tickets/CORE-092.md) | decide/classify: tiered classifier, confidence floors and a mock | 3 | Must-have | CORE-089 |
| [CORE-093](tickets/CORE-093.md) | decide/policy: hooks.json | 3 | Must-have | CORE-089 |
| [CORE-094](tickets/CORE-094.md) | decide/decisionlog: decision records | 3 | Must-have | CORE-089 |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| No decision-model server available | The chat-model fallback (CORE-091) on Ollama keeps every later ticket unblocked |

#### Demo

```bash
go test ./core/decide/... -run Example
```

---

### Sprint 15: Shadow mode and the approval contract

**Sprint goal:** Every decision hook runs in shadow on replayed sessions; hosts can answer an "ask".

**Committed points:** 19

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-095](tickets/CORE-095.md) | decide/classify: llama-server backend (on-device) | 5 | Should-have | CORE-089 |
| [CORE-096](tickets/CORE-096.md) | Decision wiring: the decide extension and the `decision` event | 3 | Must-have | CORE-092, CORE-093, CORE-094 |
| [CORE-097](tickets/CORE-097.md) | Shadow replay (PLAN D0 done-when) | 3 | Must-have | CORE-096 |
| [CORE-098](tickets/CORE-098.md) | Contract: an "ask" verdict and the Approver | 5 | Must-have | CORE-069 |
| [CORE-099](tickets/CORE-099.md) | Approvals over RPC, in the CLI, in teabridge and in the TUI | 3 | Must-have | CORE-098 |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| Approval UX differs per host | One Approver contract; RPC reuses pi's extension UI messages |

#### Demo

```bash
go run ./core/cmd/larp replay ~/.larp/sessions/<id>.jsonl --policy hooks.json > decisions.jsonl
```

---

### Sprint 16: Auto mode: permission rules and risk tiers

**Sprint goal:** Decision backends chosen by a bake-off; `--permission-mode auto` classifies tool calls by risk tier, gated by an eval set.

**Committed points:** 21

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-100](tickets/CORE-100.md) | Bash command analysis | 3 | Must-have | none |
| [CORE-101](tickets/CORE-101.md) | Permission modes and rules | 5 | Must-have | CORE-098, CORE-100 |
| [CORE-102](tickets/CORE-102.md) | Auto mode: risk-tier classification of tool calls | 5 | Must-have | CORE-092, CORE-093, CORE-094, CORE-096, CORE-101 |
| [CORE-124](tickets/CORE-124.md) | Decision backend bake-off | 3 | Must-have | CORE-090, CORE-091, CORE-097, CORE-102 |
| [CORE-103](tickets/CORE-103.md) | Auto mode eval set and the gate | 3 | Must-have | CORE-102, CORE-097, CORE-124 |
| [CORE-104](tickets/CORE-104.md) | Permission docs and examples | 2 | Should-have | CORE-101, CORE-102 |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

**Carried over from Sprint 15:** the real-session run of [CORE-097](tickets/CORE-097.md) (at least 5 sessions, written up in the Sprint 16 review). CORE-097's points are counted in Sprint 15, so none are added here. It needs CORE-102, the first decision hook, and it comes before CORE-124 and CORE-103 (and CORE-108 in Sprint 17), which depend on it.

#### Risks

| Risk | Mitigation |
|---|---|
| Classifier allows something harmful (including through prompt injection) | Hard deny rules in every mode; classifier never sees tool output; eval gate with injection cases; default stays `ask` |
| No System One key by Sprint 16 | The bake-off runs on llama-server and Ollama and records the missing candidate; rerun when a key arrives |
| Too many asks make auto mode useless | Rules settle reads and known commands without the classifier; needless-ask rate tracked in CORE-103 |

#### Demo

```bash
go run ./core/cmd/larp --permission-mode auto --model ollama/qwen3.5 -p "clean up the build directory" --approve-tty
```

---

### Sprint 17: Routing (PLAN D1)

**Sprint goal:** Verify-then-escalate and a request router, measured against single-model runs.

**Committed points:** 21 (18 planned + CORE-125, added 2026-11-21)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-105](tickets/CORE-105.md) | Model tiers in settings | 2 | Must-have | CORE-085 |
| [CORE-106](tickets/CORE-106.md) | Verify-then-escalate (FinishTurn) | 5 | Must-have | CORE-096, CORE-105 |
| [CORE-107](tickets/CORE-107.md) | Request router (PrepareRequest) | 5 | Must-have | CORE-096, CORE-105 |
| [CORE-108](tickets/CORE-108.md) | Routing eval | 3 | Must-have | CORE-106, CORE-107, CORE-097 |
| [CORE-109](tickets/CORE-109.md) | Bug-bash buffer (Sprint 17) | 3 | Must-have | none |
| [CORE-125](tickets/CORE-125.md) | decide/classify: Gemini Decisions API backend (added 2026-11-21) | 3 | Must-have | CORE-090 |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| Routing breaks the prompt cache | Escalation is sticky; router prefers the current model within a run |

#### Demo

```bash
go run ./core/cmd/larp --model tier:mid -p "make the failing test pass"   # watch for an escalation decision
```

---

### Sprint 18: Context management (PLAN D2)

**Sprint goal:** Relevance eviction and the decision-model compactor; cache breakpoints sent.

**Committed points:** 19

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-110](tickets/CORE-110.md) | Relevance-based eviction of old tool output | 5 | Must-have | CORE-096 |
| [CORE-111](tickets/CORE-111.md) | Decision-model compactor | 5 | Must-have | CORE-096 |
| [CORE-112](tickets/CORE-112.md) | Context eval | 3 | Must-have | CORE-110, CORE-111 |
| [CORE-113](tickets/CORE-113.md) | Cache breakpoints through bifrostx | 3 | Must-have | none |
| [CORE-114](tickets/CORE-114.md) | Cache stats | 3 | Should-have | none |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| Eviction moves the cached prefix every turn | Batch evictions; never above the last breakpoint mid-run |
| Breakpoint placement was once assigned to a caching teammate | Settled (D-094): core owns it, no split to agree |

#### Demo

```bash
go run ./core/cmd/larp-rpc ... < long-session.jsonl   # context size per turn in the decision log
```

---

### Sprint 19: Caching and tool selection (PLAN D2, D3)

**Sprint goal:** Deferred tools with search and a decision-made shortlist.

**Committed points:** 17

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-115](tickets/CORE-115.md) | Cache warmer | 3 | Nice-to-have | CORE-113 |
| [CORE-116](tickets/CORE-116.md) | tool_search over deferred tools (BM25) | 3 | Must-have | none |
| [CORE-117](tickets/CORE-117.md) | Tool shortlist (PrepareRequest) | 5 | Must-have | CORE-096, CORE-116 |
| [CORE-118](tickets/CORE-118.md) | Skill selection | 3 | Should-have | CORE-096 |
| [CORE-119](tickets/CORE-119.md) | Error classes for tool results (AfterToolCall) | 3 | Should-have | CORE-096 |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| Shortlist hides a needed tool | `tool_search` always available; add-only within a run |

#### Demo

```bash
go run ./core/cmd/larp -p "find the tool that lists open issues and use it"
```

---

### Sprint 20: MCP and Phase 3 close (PLAN D3)

**Sprint goal:** MCP tools through the same permission gate; Phase 3 release.

**Committed points:** 16

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [CORE-120](tickets/CORE-120.md) | MCP client | 5 | Must-have | CORE-116, CORE-101, CORE-102 |
| [CORE-121](tickets/CORE-121.md) | Tool selection eval | 3 | Must-have | CORE-117, CORE-120 |
| [CORE-122](tickets/CORE-122.md) | Phase 3 docs and release | 3 | Must-have | CORE-104, CORE-121 |
| [CORE-123](tickets/CORE-123.md) | Bug-bash buffer (Sprint 20) | 5 | Must-have | none |

Full ticket text is in [`tickets/`](tickets/); Phase 3 sprints do not repeat it here.

#### Risks

| Risk | Mitigation |
|---|---|
| MCP servers are untrusted code | Project MCP servers need approval; every call goes through the permission gate |

#### Demo

```bash
go run ./core/cmd/larp --permission-mode auto -p "use the github MCP server to list my open PRs"
```

---

### Sprint T1: TUI on app.Runtime: models, keys and approvals

**Sprint goal:** The TUI no longer builds the agent; it can switch models, store API keys and ask before tool calls change anything.

**Committed points:** 17

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [TUI-001](tickets/TUI-001.md) | core/app composition root; the TUI in its own package | 5 | Must-have | CORE-084, CORE-085 |
| [TUI-002](tickets/TUI-002.md) | Credential store and /login, /logout | 3 | Must-have | TUI-001 |
| [TUI-003](tickets/TUI-003.md) | /model: model picker and switching | 3 | Must-have | TUI-001, TUI-002 |
| [TUI-004](tickets/TUI-004.md) | Tool-call approvals: gate, dialog and modes | 5 | Must-have | TUI-001 |
| [TUI-005](tickets/TUI-005.md) | Live check of the TUI on a real model | 1 | Must-have | TUI-002, TUI-003, TUI-004 |

#### Tickets

##### TUI-001: core/app composition root; the TUI in its own package

**Sprint:** T1 · **Points:** 5 · **Priority:** Must-have · **Area:** `app` · **Depends on:** CORE-084, CORE-085

Move the agent setup out of `cmd/larp/main.go` into `core/app` (no UI), and the TUI out of `package main` into `cmd/larp/internal/tui`, which uses only `app.Runtime` (D-088).

**Acceptance criteria**

- [x] `app.Open(ctx, app.Config)` builds settings, credentials, session (new, `-c`, `-r`, `--no-session`), tools, prompt cache, compaction, skills and the model
- [x] `cmd/larp` keeps only flags, print and JSON modes, and `tui.Run`; print mode behaves as before
- [x] The TUI imports `app`, `approval`, `teabridge` and `contract` only; archtest ranks `app` 5 and `cmd/larp/internal` 6
- [x] An interactive runtime without a usable model starts with a hint instead of exiting; a session saved without a model picks one when resumed

##### TUI-002: Credential store and /login, /logout

**Sprint:** T1 · **Points:** 3 · **Priority:** Must-have · **Area:** `auth` · **Depends on:** TUI-001

Store provider API keys in `$LARP_HOME/auth.json` in pi's shape, used ahead of environment variables by both binaries (D-086).

**Acceptance criteria**

- [x] `{"<provider>": {"type": "api_key", "key": "…"}}`, 0600, atomic replace, re-read before every write; other entry types (pi's `oauth`) kept verbatim
- [x] A stored key wins over the environment variable and is used from the next request (no restart)
- [x] `/login [provider]` (provider list, masked key prompt), `/logout <provider>`; `larp-rpc` reads the same file
- [x] Provider status (stored, env, local, none) shown in `/login` and the model picker

##### TUI-003: /model: model picker and switching

**Sprint:** T1 · **Points:** 3 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-001, TUI-002

Pick and switch models from the TUI, as pi's model selector does.

**Acceptance criteria**

- [x] `/model` opens a filterable list of every provider's catalog models, providers with a key first, the current one marked, with context window, price and thinking support
- [x] Choosing a model whose provider has no key asks for the key, then switches
- [x] `/model provider/id[:level]` switches directly; a reference the catalog lacks (`ollama/<model>`) can be typed
- [x] The choice is saved as `defaultProvider`/`defaultModel` (other settings fields kept); the thinking level is re-applied and clamped; refused while a run is active

##### TUI-004: Tool-call approvals: gate, dialog and modes

**Sprint:** T1 · **Points:** 5 · **Priority:** Must-have · **Area:** `approval` · **Depends on:** TUI-001

Ask before a tool call changes something, with a per-session mode (D-087).

**Acceptance criteria**

- [x] `core/approval`: a `BeforeToolCall` extension; `Classify` rates calls read-only, change, large (≥ 200 lines) or destructive (rm, git reset --hard, force push, `>` redirects, overwriting a file, …)
- [x] Modes `ask` (every change), `risky` (destructive or large only) and `off`; changeable during a run (⇧tab, `/approvals`), `--approve`, `approvalMode` in settings, `/approvals save`
- [x] The dialog shows the call, the reason and a preview (edit as `-`/`+` lines); y allows, a allows the tool for the session, n denies and the model is told to wait
- [x] An abort while a question is open blocks the call quietly; print mode, `larp-rpc` and `RunTask` never ask

##### TUI-005: Live check of the TUI on a real model

**Sprint:** T1 · **Points:** 1 · **Priority:** Must-have · **Area:** `testing` · **Depends on:** TUI-002, TUI-003, TUI-004

Drive the real TUI model against a real provider: login, model switch, deny and allow an edit.

**Acceptance criteria**

- [x] Start with no model; `/login` stores a key; `/model` switches; the approval dialog shows the real diff; a denied edit leaves the file unchanged; an allowed one applies

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | Approvals exist only in the TUI; RPC follows in TUI-012. `larp-rpc` reads `auth.json`. |
| Routing | Model switching goes through `app.Runtime.SwitchModel`; the decision layer can reuse `app`. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [x] Live run on a real model documented (TUI-005)
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Moving the TUI breaks its tests | Tests ported first; new `features_test.go` drives approvals and pickers |
| Approval prompts get in the way | Three modes, ⇧tab at any time, "always" per tool |

#### Demo

```bash
go run ./core/cmd/larp              # no key: a hint; /login openrouter, then /model
go run ./core/cmd/larp --approve risky
```

---

### Sprint T2: TUI as a daily driver

**Sprint goal:** A full day of real work in the TUI instead of print mode (PLAN M7's done-when): a real editor, sessions, a useful footer and a readable transcript.

**Committed points:** 19

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| ~~[TUI-007](tickets/TUI-007.md)~~ moved to T4 | Keep logs off the screen while the TUI runs | 1 | Must-have | TUI-001 |
| [TUI-008](tickets/TUI-008.md) | Prompt editor: multi-line, history, follow-up | 5 | Must-have | TUI-001 |
| [TUI-009](tickets/TUI-009.md) | Sessions: /resume, /new, /fork, names | 5 | Must-have | TUI-001 |
| [TUI-010](tickets/TUI-010.md) | Footer: context, cost, cache and thinking; /thinking | 3 | Must-have | TUI-001 |
| [TUI-011](tickets/TUI-011.md) (split into TUI-017 to TUI-020, T4) | Transcript: thinking, diffs and collapsible tool output | 5 | Must-have | TUI-008 |

#### Tickets

##### TUI-007: Keep logs off the screen while the TUI runs

**Sprint:** T2 · **Points:** 1 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-001

In interactive mode the logger writes warnings to stderr, the same terminal Bubble Tea draws on, which garbles the view.

**Acceptance criteria**

- [ ] While the TUI runs, logs go to `$LARP_HOME/logs/larp.log` (rotated) and warnings also show once in the status bar
- [ ] `-v` still logs debug output to the file; print mode keeps logging to stderr

##### TUI-008: Prompt editor: multi-line, history, follow-up

**Sprint:** T2 · **Points:** 5 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-001

Replace the one-line input with `bubbles/textarea` (PLAN M7: prompt editor).

**Acceptance criteria**

- [x] shift+enter (and alt+enter) inserts a newline; the editor grows to a limit, then scrolls; pasted text keeps its lines
- [x] up/down at the first/last line walk through the prompts of this session
- [x] While the agent works, enter steers and alt+enter queues a follow-up; the queue (`QueueUpdate`) is shown above the editor
- [x] Slash commands complete with tab from a popup listing `/help`'s commands and `/skill:<name>`

##### TUI-009: Sessions: /resume, /new, /fork, names

**Sprint:** T2 · **Points:** 5 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-001

PLAN M7's session picker, and resume without restarting larp.

**Acceptance criteria**

- [x] `app.Runtime` can switch to another session (new, open, fork at an entry) and rebuild the agent; the TUI resubscribes with `SeqStart` so `seq` keeps increasing
- [x] `/resume` lists this directory's sessions (name, first prompt, age, model) with a filter; `/new` starts a fresh one; `/fork` picks a user message to branch from
- [x] `/name <text>` names the session (`session_info`), shown in the header and the picker

##### TUI-010: Footer: context, cost, cache and thinking; /thinking

**Sprint:** T2 · **Points:** 3 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-001

PLAN M7's status footer.

**Acceptance criteria**

- [x] The footer shows the context in use against the window (`Agent.ContextUsage`), the session cost, cache-read tokens and the thinking level
- [x] `/thinking [level]` sets the level (clamped to the model; ctrl+t cycles)
- [x] Retries (`ProviderRetry`) and compaction show as states with their reason

##### TUI-011: Transcript: thinking, diffs and collapsible tool output

**Sprint:** T2 · **Points:** 5 · **Priority:** Must-have · **Area:** `tui` · **Depends on:** TUI-008

Show what the agent did, compactly (PLAN M7: thinking, tool calls, bash output, diffs).

**Acceptance criteria**

- [ ] Thinking appears as a dim, collapsed block while streaming and after
- [ ] edit and write results render their `Details` diff with added and removed lines coloured
- [ ] bash output shows the last lines while running and collapses to a summary; ctrl+o expands the latest tool output, `/expand` all
- [ ] Resuming a session renders the same as the live run did (seedHistory uses the same renderers)

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | Can mirror the session picker over RPC (`list_sessions`, `switch_session`, `fork`). |
| Core | `app.Runtime` gains session switching; no contract change expected. |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] One full working day in the TUI, notes in the Sprint T2 review
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Switching sessions under a live subscription | Rebuild the agent behind `app`, resubscribe with `SeqStart`; test with goleak |
| Textarea key conflicts (enter vs newline) | Follow pi's bindings; document them in `/help` |

#### Demo

```bash
go run ./core/cmd/larp -c           # /resume, /thinking high, multi-line prompts, collapsible tool output
```

---

### Sprint T3: TUI controls and reach

**Sprint goal:** The web UI shares the approval gate, approvals get finer-grained, custom providers can be added, and long sessions stay fast.

**Committed points:** 11 (16 before TUI-015 and TUI-016 moved to T4 on 2026-11-25)

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [TUI-012](tickets/TUI-012.md) | Approvals over RPC, and larp-rpc on app | 5 | Must-have | TUI-004 |
| [TUI-013](tickets/TUI-013.md) | Approval rules: always allow a command or a path | 3 | Should-have | TUI-004 |
| [TUI-014](tickets/TUI-014.md) | Custom OpenAI-compatible providers | 3 | Should-have | TUI-002 |
| ~~[TUI-015](tickets/TUI-015.md)~~ moved to T4 | Long transcripts stay fast | 3 | Should-have | TUI-011 |
| ~~[TUI-016](tickets/TUI-016.md)~~ moved to T4 | Light terminals | 2 | Nice-to-have | none |

#### Tickets

##### TUI-012: Approvals over RPC, and larp-rpc on app

**Sprint:** T3 · **Points:** 5 · **Priority:** Must-have · **Area:** `rpc` · **Depends on:** TUI-004

Let the web UI answer the same approval questions (PLAN D3's `extension_ui_request`), and stop duplicating the agent setup in `larp-rpc`.

**Acceptance criteria**

- [ ] `rpc.Options` takes an approval mode; a question is sent as pi's `extension_ui_request` and answered by `extension_ui_response`; a client that never answers can abort
- [ ] `larp-rpc` builds agents through `app` (or a shared builder), keeping its flags and behaviour
- [ ] `docs/rpc.md` and the conformance suite cover the question and answer lines

##### TUI-013: Approval rules: always allow a command or a path

**Sprint:** T3 · **Points:** 3 · **Priority:** Should-have · **Area:** `approval` · **Depends on:** TUI-004

Answering "always" for all of `bash` is too broad; let people allow one command prefix or one directory.

**Acceptance criteria**

- [ ] The dialog offers "always allow `go test …`" for bash (the command's prefix) and "always allow edits in <dir>" for files
- [ ] Rules can be saved to `settings.json` (global) or `.larp/settings.json` (project); destructive calls still ask unless the mode is `off`
- [ ] `/approvals` lists the active rules and can remove one

##### TUI-014: Custom OpenAI-compatible providers

**Sprint:** T3 · **Points:** 3 · **Priority:** Should-have · **Area:** `bifrostx` · **Depends on:** TUI-002

Add a provider by URL (a proxy, vLLM, LM Studio, a company gateway) without code changes.

**Acceptance criteria**

- [ ] `settings.json` `providers: {name: {baseUrl, api: "openai", models: […]}}`; keys through `/login <name>`
- [ ] The provider appears in `/model` and `/login`, and resolves like a built-in one
- [ ] Tested against a fake OpenAI-compatible server

##### TUI-015 (moved to Sprint T4): Long transcripts stay fast

**Sprint:** T3 · **Points:** 3 · **Priority:** Should-have · **Area:** `tui` · **Depends on:** TUI-011

PLAN M7's note: re-render only the streaming message, on a ~50 ms tick, and cache finished ones.

**Acceptance criteria**

- [ ] Finished messages are rendered once per width; the streaming one at most every 50 ms
- [ ] A 2,000-message session scrolls and streams without visible lag; a benchmark records render time per frame in `docs/perf.md`

##### TUI-016 (moved to Sprint T4): Light terminals

**Sprint:** T3 · **Points:** 2 · **Priority:** Nice-to-have · **Area:** `tui` · **Depends on:** none

The palette and glamour's style assume a dark background.

**Acceptance criteria**

- [ ] The background is detected (`tea.BackgroundColorMsg`) and the palette, glamour style and code style follow it; `LARP_THEME=light|dark` overrides

#### Teammate touchpoints

| Teammate | This sprint |
|---|---|
| Web UI | **Needs to implement** the `extension_ui_request`/`response` dialog (TUI-012). |
| Model provider | Reviews the custom-provider settings shape (TUI-014). |

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| RPC change breaks clients | Additive lines only; conformance suite updated with them |

#### Demo

```bash
go run ./core/cmd/larp-rpc --approve ask < commands.jsonl   # extension_ui_request lines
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

### Phase 2 (Sprints 8–13)

```mermaid
flowchart LR
  subgraph S8["Sprint 8: Unblock and pi message shapes"]
    CORE057["CORE-057<br/>Fix CI"]
    CORE058["CORE-058<br/>Pi message shapes"]
    CORE059["CORE-059<br/>Engine migration"]
    CORE060["CORE-060<br/>System messages"]
    CORE061["CORE-061<br/>Pi Model fields"]
  end
  subgraph S9["Sprint 9: Pi sessions and RPC shape"]
    CORE062["CORE-062<br/>Agent message roles"]
    CORE063["CORE-063<br/>Session v3 format"]
    CORE064["CORE-064<br/>Projection + tree"]
    CORE065["CORE-065<br/>Pi compat tests"]
    CORE066["CORE-066<br/>RPC pi shape"]
  end
  subgraph S10["Sprint 10: RPC parity, decision hooks, compaction contract, RC"]
    CORE067["CORE-067<br/>RPC state commands"]
    CORE068["CORE-068<br/>RPC queue + bash"]
    CORE069["CORE-069<br/>Decision hooks"]
    CORE070["CORE-070<br/>Compaction plan"]
    CORE071["CORE-071<br/>Contract 2.0 docs"]
    CORE072["CORE-072<br/>RC tag"]
  end
  subgraph S11["Sprint 11: Tools to pi's behaviour"]
    CORE073["CORE-073<br/>Fuzzy edit"]
    CORE074["CORE-074<br/>rg/fd downloader"]
    CORE075["CORE-075<br/>grep pi parity"]
    CORE076["CORE-076<br/>find pi parity"]
    CORE077["CORE-077<br/>Tool alignment"]:::should
  end
  subgraph S12["Sprint 12: Real models through Bifrost"]
    CORE078["CORE-078<br/>Bifrost spike"]
    CORE079["CORE-079<br/>Go 1.27.3"]
    CORE080["CORE-080<br/>bifrostx stream"]
    CORE081["CORE-081<br/>bifrostx errors"]
    CORE082["CORE-082<br/>Model catalog"]
    CORE083["CORE-083<br/>Smoke tests"]:::should
  end
  subgraph S13["Sprint 13: Usable harness and skills"]
    CORE084["CORE-084<br/>larp CLI"]
    CORE085["CORE-085<br/>Settings + keys"]
    CORE086["CORE-086<br/>Skills"]
    CORE087["CORE-087<br/>Real task E2E"]
    CORE088["CORE-088<br/>Bug-bash"]
  end
  CORE058 --> CORE059
  CORE058 --> CORE060
  CORE058 --> CORE061
  CORE059 --> CORE062
  CORE062 --> CORE063
  CORE063 --> CORE064
  CORE064 --> CORE065
  CORE059 --> CORE066
  CORE066 --> CORE067
  CORE064 --> CORE067
  CORE066 --> CORE068
  CORE062 --> CORE068
  CORE059 --> CORE069
  CORE060 --> CORE069
  CORE064 --> CORE070
  CORE069 --> CORE070
  CORE061 --> CORE071
  CORE065 --> CORE071
  CORE067 --> CORE071
  CORE068 --> CORE071
  CORE069 --> CORE071
  CORE070 --> CORE071
  CORE057 --> CORE072
  CORE071 --> CORE072
  CORE059 --> CORE073
  CORE074 --> CORE075
  CORE074 --> CORE076
  CORE059 --> CORE077
  CORE078 --> CORE079
  CORE078 --> CORE080
  CORE079 --> CORE080
  CORE060 --> CORE080
  CORE061 --> CORE080
  CORE080 --> CORE081
  CORE061 --> CORE082
  CORE081 --> CORE083
  CORE082 --> CORE083
  CORE080 --> CORE084
  CORE082 --> CORE085
  CORE060 --> CORE086
  CORE084 --> CORE087
  CORE085 --> CORE087
  classDef should stroke-dasharray: 5 5
```

### Phase 3 (Sprints 14–20)

```mermaid
flowchart LR
  subgraph S14["Sprint 14: Decision foundation: classifiers, policy, log"]
    CORE089["CORE-089<br/>Classifier types in the cont"]
    CORE090["CORE-090<br/>System One client"]
    CORE091["CORE-091<br/>chat-model fallback backend"]
    CORE092["CORE-092<br/>tiered classifier, confidenc"]
    CORE093["CORE-093<br/>policy: hooks.json"]
    CORE094["CORE-094<br/>decisionlog: decision record"]
  end
  subgraph S15["Sprint 15: Shadow mode and the approval contract"]
    CORE095["CORE-095<br/>llama-server backend (on-dev"]:::should
    CORE096["CORE-096<br/>Decision wiring: the decide "]
    CORE097["CORE-097<br/>Shadow replay (PLAN D0 done-"]
    CORE098["CORE-098<br/>Contract: an "ask" verdict a"]
    CORE099["CORE-099<br/>Approvals over RPC, in the C"]
  end
  subgraph S16["Sprint 16: Auto mode: permission rules and risk tiers"]
    CORE100["CORE-100<br/>Bash command analysis"]
    CORE101["CORE-101<br/>Permission modes and rules"]
    CORE102["CORE-102<br/>Auto mode: risk-tier classif"]
    CORE124["CORE-124<br/>Decision backend bake-off"]
    CORE125["CORE-125<br/>Gemini Decisions API backend"]
    CORE103["CORE-103<br/>Auto mode eval set and the g"]
    CORE104["CORE-104<br/>Permission docs and examples"]:::should
  end
  subgraph S17["Sprint 17: Routing (PLAN D1)"]
    CORE105["CORE-105<br/>Model tiers in settings"]
    CORE106["CORE-106<br/>Verify-then-escalate (Finish"]
    CORE107["CORE-107<br/>Request router (PrepareReque"]
    CORE108["CORE-108<br/>Routing eval"]
    CORE109["CORE-109<br/>Bug-bash buffer (Sprint 17)"]
  end
  subgraph S18["Sprint 18: Context management (PLAN D2)"]
    CORE110["CORE-110<br/>Relevance-based eviction of "]
    CORE111["CORE-111<br/>Decision-model compactor"]
    CORE112["CORE-112<br/>Context eval"]
    CORE113["CORE-113<br/>Cache breakpoints through bi"]
    CORE114["CORE-114<br/>Cache stats"]:::should
  end
  subgraph S19["Sprint 19: Caching and tool selection (PLAN D2, D3)"]
    CORE115["CORE-115<br/>Cache warmer"]:::should
    CORE116["CORE-116<br/>tool_search over deferred to"]
    CORE117["CORE-117<br/>Tool shortlist (PrepareReque"]
    CORE118["CORE-118<br/>Skill selection"]:::should
    CORE119["CORE-119<br/>Error classes for tool resul"]:::should
  end
  subgraph S20["Sprint 20: MCP and Phase 3 close (PLAN D3)"]
    CORE120["CORE-120<br/>MCP client"]
    CORE121["CORE-121<br/>Tool selection eval"]
    CORE122["CORE-122<br/>Phase 3 docs and release"]
    CORE123["CORE-123<br/>Bug-bash buffer (Sprint 20)"]
  end
  CORE069 --> CORE089
  CORE089 --> CORE090
  CORE089 --> CORE091
  CORE089 --> CORE092
  CORE089 --> CORE093
  CORE089 --> CORE094
  CORE089 --> CORE095
  CORE092 --> CORE096
  CORE093 --> CORE096
  CORE094 --> CORE096
  CORE096 --> CORE097
  CORE069 --> CORE098
  CORE098 --> CORE099
  CORE098 --> CORE101
  CORE100 --> CORE101
  CORE092 --> CORE102
  CORE093 --> CORE102
  CORE101 --> CORE102
  CORE094 --> CORE102
  CORE096 --> CORE102
  CORE090 --> CORE124
  CORE090 --> CORE125
  CORE091 --> CORE124
  CORE097 --> CORE124
  CORE102 --> CORE124
  CORE124 --> CORE103
  CORE102 --> CORE103
  CORE097 --> CORE103
  CORE101 --> CORE104
  CORE102 --> CORE104
  CORE085 --> CORE105
  CORE096 --> CORE106
  CORE105 --> CORE106
  CORE096 --> CORE107
  CORE105 --> CORE107
  CORE106 --> CORE108
  CORE107 --> CORE108
  CORE097 --> CORE108
  CORE096 --> CORE110
  CORE096 --> CORE111
  CORE110 --> CORE112
  CORE111 --> CORE112
  CORE113 --> CORE115
  CORE096 --> CORE117
  CORE116 --> CORE117
  CORE096 --> CORE118
  CORE096 --> CORE119
  CORE116 --> CORE120
  CORE101 --> CORE120
  CORE102 --> CORE120
  CORE117 --> CORE121
  CORE120 --> CORE121
  CORE104 --> CORE122
  CORE121 --> CORE122
  classDef should stroke-dasharray: 5 5
```

### Sprint T4: TUI enhancements

**Sprint goal:** The transcript shows what the agent did (diffs, thinking, expandable output, the same after a resume),
settings have one view, and the TUI stays fast and readable on long sessions and light terminals. Planned 2026-11-25
from the team's list; MCP and tool search are Tejas's (CORE-116 to CORE-121) and not in this sprint. TUI-011 is split
into TUI-017 to TUI-020; TUI-007 moves here from T2, TUI-015 and TUI-016 from T3.

**Committed points:** 33 (27 planned; TUI-025 and CORE-129 added the same day)

**Build order:** TUI-017 first (diffs), then TUI-018 and TUI-019, then TUI-020; TUI-007 any time; the rest after.

| ID | Title | Pts | Priority | Depends on |
|---|---|---|---|---|
| [TUI-017](tickets/TUI-017.md) | Diffs for edit and write in the transcript | 3 | Must-have | TUI-008 |
| [TUI-018](tickets/TUI-018.md) | Thinking blocks | 2 | Must-have | TUI-008 |
| [TUI-019](tickets/TUI-019.md) | Collapsible tool output: ctrl+o and /expand | 3 | Must-have | TUI-017 |
| [TUI-020](tickets/TUI-020.md) | A resumed session renders like the live run | 2 | Must-have | TUI-017, TUI-018, TUI-019 |
| [TUI-007](tickets/TUI-007.md) | Keep logs off the screen while the TUI runs | 1 | Must-have | TUI-001 |
| [TUI-015](tickets/TUI-015.md) | Long transcripts stay fast | 3 | Should-have | TUI-019 |
| [TUI-016](tickets/TUI-016.md) | Light terminals | 2 | Should-have | none |
| [TUI-021](tickets/TUI-021.md) | Settings view: /settings | 5 | Should-have | TUI-008 |
| [TUI-022](tickets/TUI-022.md) | Paste images into the prompt | 2 | Should-have | TUI-008 |
| [TUI-023](tickets/TUI-023.md) | See running subagents and background jobs | 3 | Should-have | CORE-127, CORE-128 |
| [TUI-024](tickets/TUI-024.md) | Slash commands and help: the "/" polish | 2 | Should-have | TUI-008 |
| [TUI-025](tickets/TUI-025.md) | A better model picker (added 2026-11-25) | 3 | Should-have | TUI-003 |
| [CORE-129](tickets/CORE-129.md) | Read the model catalog from models.dev at run time (added 2026-11-25) | 3 | Should-have | CORE-082 |

Must-have: 11 points (TUI-007, TUI-017 to TUI-020). TUI-016 is raised from Nice-to-have to Should-have (on the team's
list). Not ticketed here, from the same list: agent memory, telemetry and OAuth (core, not TUI; OAuth stays limited to
providers that allow third-party logins, see the Sprint T1 review).

#### Definition of done

- [ ] All committed tickets meet their acceptance criteria
- [ ] `make check` and `make test` (`-race`) green on Linux, macOS, Windows
- [ ] TUI-015's render benchmark recorded in `docs/perf.md`
- [ ] `SPRINT_PLAN.md` §8 updated (done / slipped / re-estimates)

#### Risks

| Risk | Mitigation |
|---|---|
| Collapsible blocks and diffs make every frame slower | TUI-015's benchmark runs before and after TUI-017 and TUI-019 |
| Phase 3's paste routing conflicts with TUI-022 | Port by hand onto `main`; keep Phase 3's tests passing |

#### Demo

```bash
larp --mock core/examples/scripts/edit.json   # an edit's diff, ctrl+o to expand, /resume shows the same
```

---

### TUI track (Sprints T1–T4)

```mermaid
flowchart LR
  subgraph T1["Sprint T1: TUI on app.Runtime"]
    TUI001["TUI-001<br/>core/app + tui package"]
    TUI002["TUI-002<br/>auth.json, /login"]
    TUI003["TUI-003<br/>/model picker"]
    TUI004["TUI-004<br/>Approvals"]
    TUI005["TUI-005<br/>Live check"]
  end
  subgraph T2["Sprint T2: TUI as a daily driver"]
    TUI007["TUI-007<br/>Logs off screen"]
    TUI008["TUI-008<br/>Editor"]
    TUI009["TUI-009<br/>Sessions"]
    TUI010["TUI-010<br/>Footer, /thinking"]
    TUI011["TUI-011<br/>Transcript (split into T4)"]
  end
  subgraph T3["Sprint T3: TUI controls and reach"]
    TUI012["TUI-012<br/>Approvals over RPC"]
    TUI013["TUI-013<br/>Approval rules"]
    TUI014["TUI-014<br/>Custom providers"]
  end
  subgraph T4["Sprint T4: TUI enhancements"]
    TUI017["TUI-017<br/>Diffs"]
    TUI018["TUI-018<br/>Thinking"]
    TUI019["TUI-019<br/>Collapsible output"]
    TUI020["TUI-020<br/>Resume = live"]
    TUI015["TUI-015<br/>Fast transcripts"]
    TUI016["TUI-016<br/>Light terminals"]
    TUI021["TUI-021<br/>/settings"]
    TUI022["TUI-022<br/>Image paste"]
    TUI023["TUI-023<br/>Subagents view"]
    TUI024["TUI-024<br/>/ polish"]
    TUI025["TUI-025<br/>Model picker"]
  end
  TUI001 --> TUI002 --> TUI003
  TUI001 --> TUI004
  TUI002 & TUI003 & TUI004 --> TUI005
  TUI001 --> TUI007 & TUI008 & TUI009 & TUI010
  TUI008 --> TUI011
  TUI008 --> TUI017 --> TUI019 --> TUI015
  TUI008 --> TUI018 & TUI021 & TUI022 & TUI024
  TUI017 & TUI018 & TUI019 --> TUI020
  TUI003 --> TUI025
  TUI004 --> TUI012 & TUI013
  TUI002 --> TUI014
```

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
| Sprint 7 | All | Pin `core/v1.0.0-rc.1` (not tagged; superseded by Sprint 10) |
| Sprint 8 | All | **Breaking:** pi-shaped messages and system messages on `main` (contract 2.0, approved offline) |
| Sprint 9 | Web UI | RPC with pi's commands and responses; sessions in pi's v3 format |
| **Sprint 10** | **All** | **Pin `core/v1.0.0-rc.1` on contract 2.0.0.** Model selector: routing seams (`PrepareRequest`, `FinishTurn`). Caching: compaction plans. |
| Sprint 11 | Benchmarking | Re-baseline with fuzzy edits and hidden-file search |
| **Sprint 12** | **All** | **Go 1.27.3.** Real models through `core/bifrostx` for benchmarks and the TUI |
| Sprint 13 | TUI | Shared settings and model resolver; `larp -p` as a reference consumer |
| Sprint 15 | TUI / Web UI | TUI (in `core/cmd/larp`, D-071): the approval dialog (CORE-099) and `decision` events (CORE-096). Web UI: answer RPC `extension_ui_request` and show `decision` events |
| Sprint 16 | All | `--permission-mode` and `permissions` settings; auto mode behind the eval gate |
| Sprint 17 | Benchmarking | Routing eval task set reusable for benchmarks |
| Sprint 18 | Caching | Eviction respects breakpoints (core owns CORE-113 and CORE-114, D-094) |
| Sprint 20 | All | MCP servers in settings; Phase 3 release candidate |

## 6. Project risk register

| # | Risk | Likelihood | Impact | Mitigation | Owner / trigger |
|---|---|---|---|---|---|
| R1 | **Edit tool correctness**: EOL/BOM/trailing-newline or multi-edit bugs silently corrupt user files | Medium | High | Pure edit engine. Property-based round trips. Byte-exact fixtures. All-or-nothing apply. Stale-write check. From Sprint 11 fuzzy matches are applied (D-058): exact match first, only touched lines change, untouched bytes copied verbatim, UIs see a fuzzy flag. | Core. Any corruption bug is P0. |
| R2 | **Process-tree killing on Windows**: orphans, hangs, handle inheritance | High | High | Day-1 spike in Sprint 3. Grandchild-liveness tests on Windows CI. Job Objects with `KILL_ON_JOB_CLOSE` (kernel-enforced) instead of `taskkill`. `cmd.WaitDelay` against pipe hangs. | Core. Flaky Windows test 2× = stop and investigate. |
| R3 | **Context-limit handling**: estimates wrong, overflow mid-task, compaction breaks tool pairs or cache prefix | Medium | High | Real usage over estimates. Conservative reserve. Compact + retry on `context_overflow`. Property test on cut points. Coordinate with caching. | Core + caching |
| R4 | **Contract churn** after freeze blocks or breaks five teammates | Medium | High | Early review (Sprint 0 days 2–4). Additive-first design. `CONTRACT_VERSION` handshake. RFC + deprecation window. | Core |
| R5 | **Abort races** leave orphaned tool calls or a wedged agent | Medium | High | One controller per run. Check after every await. `assertConsistent` everywhere. Stage-by-stage matrix. | Core |
| R6 | **ripgrep/fd vs Go fallback divergence** (RE2 vs Rust regex, gitignore edge cases) | Medium | Medium | One shared suite through both backends. CI legs with and without `rg`/`fd`. | Core |
| R7 | **Event volume** overwhelms web UI socket or slow consumers | Low | Medium | Bash update coalescing. Per-consumer buffers. Throughput benchmark (CORE-049). | Core + web UI |
| R8 | **Non-JSON-safe data** in `details` (Errors, Buffers, undefined) breaks the web UI | Medium | Medium | `JsonValue` typing on `details`. Dev-mode round-trip assertion on every event. | Core |
| R9 | **Scope creep** from teammates (MCP, sub-agents, skills…) | High | Medium | Non-goals list. Requests go to the backlog or become extensions. | Core |
| R10 | **Flaky timing tests** on CI | Medium | Medium | Latches and injectable clocks instead of sleeps. Weekly 20× repeat job. | Core |
| R11 | **Dependency risk** (supply chain, size) | Low | Medium | Small, justified deps (see DECISIONS). `go.sum` pinned. `govulncheck` in CI. | Core |
| R12 | **Go toolchain drift**: Bifrost needs Go ≥ 1.27.3 (the minimum since CORE-079; Bubble Tea v2 needs 1.26), and dev machines may have older Go | Medium | Low | `go 1.27.4` in go.mod and go.work (1.27.3 for Bifrost, .4 for a `net/http` fix) plus `GOTOOLCHAIN=auto` downloads it. CI tests minimum and stable; the docker job uses `golang:1.27.4`. | Core |
| R13 | **Goroutine leaks** from abandoned streams, subscribers or exec pipes | Medium | Medium | Every goroutine owned by a ctx. goleak in every package's `TestMain`. | Core |
| R14 | **pi drift**: pi changes fast (~800 commits in the three weeks to 2026-11-12), so "pi-shaped" goes stale | High | Medium | Pin the reference commit (`ab74d4624`) in docs and the compatibility CI job. Re-sync deliberately, as a ticket. | Core |
| R15 | **Downloaded binaries** (`rg`, `fd`) as a supply-chain risk | Low | High | Pinned versions and SHA-256 checksums in source. System binaries preferred. `LARP_NO_DOWNLOAD`. Go fallback. | Core |
| R16 | **Bifrost** size, build time or API churn | Medium | Medium | Spike first (CORE-078). One importing package (`bifrostx`), version pinned. | Core |
| R17 | **Big-bang contract 2.0 cut-over** breaks teammates mid-sprint | Medium | High | Approved offline. Engine migrated in one merge (CORE-058/059). Migration table in `CONTRACTS_CHANGELOG.md`. RC at end of Sprint 10. | Core |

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

**Phase 2 (Sprints 8–13).** Cut order: CORE-083 (smoke tests → manual runs), CORE-077 (tool alignment → list
differences only), then trim CORE-068 (queue modes) before moving any other must-have. Never cut: CI green (CORE-057),
the pi compatibility tests (CORE-065), and the RC tag.

| Priority | Tickets | Points |
|---|---|---|
| Must-have | 30 | 113 |
| Should-have | 2 | 5 |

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
| 8 | 20 | 20 (CORE-057…061), code | CORE-057: "two consecutive green runs" not met (see the CI note below) | Merged 2026-11-15 (PR #1); CI green on three OSes after the merge (`74cecd9`). CORE-058's system-role box, delivered by CORE-060, ticked 2026-11-24. |
| 9 | 19 | 19 (CORE-062…066) | none in code | CORE-065's boxes ticked 2026-11-24: the `pi compatibility` job (`TestPiOpensLarpSessions`, build tag `picompat`) passes against the pinned pi, larp-only entries (context edits, decision records, branches) included. |
| 10 | 23 | 23 (CORE-067…072) | CORE-072: CI green on three OSes, teammate confirmations | Tag `core/v1.0.0-rc.1` exists (on `74a81fd`, 2026-11-15). |
| 11 | 19 | 19 (CORE-073…077) | none | `make cover` misses the `tool/builtin` gate only on machines without `fd` (CI installs it). |
| 12 | 17 | 12 of 17 in code (CORE-079, 080, 082 complete; 078, 081 code done) | Needs an Anthropic key: CORE-078's real-API run, CORE-081's recorded-stream tests, CORE-083 (2, should-have) | Ollama provider added in CORE-088 as the keyless real-model path. |
| 13 | 20 | 20 (CORE-084…088) | none | CORE-087 (2): first run 2026-11-21 on OpenRouter's free router with a planted bug (Sprints 8–13 review below); done 2026-11-24 on a real bug (Sprint 13 review below): `larp -p` with DeepSeek V4.1 Flash fixed a real larp bug in 12 turns for $0.0061. CORE-088's box checked: each bug in its list has its named regression test. TUI landed separately (PRs #3, #4; D-071). |
| 14 | 20 | 20 (CORE-089…094) | none | Committed `f0e5068` (2026-11-20). No separate review written. |
| 15 | 19 | 16 (CORE-095, 096, 098, 099) + CORE-097 built | CORE-097's third criterion (run on 5 real sessions), to Sprint 16 | Checked against a real llama-server. No demo on a real session: none exist yet. See the Sprint 15 review. Committed `3620a28`. |
| 16 | 21 | 13 committed (CORE-100, 101, 102); CORE-104 (2) written, not committed | CORE-124 (3): two runs; D-083 built from the first; D-084 chose d1 → stronger tier at a tier floor of 0.9, revised to 0.7 after the CORE-103 gate (`examples/autoperm/`). Not met: the question set isn't from replays. Hosted candidate measured 2026-11-22 (CORE-125, run 3). CORE-103 (3): gate passed 2026-11-22 (0 destructive false allows, 0% needless asks), 8 of 68 external calls allowed at first; D-085 (outside paths external, credentials ask, additional directories) brings it to 3. Shadow run on replays not done. CORE-097's real-session run still open | Bake-off ran 2026-11-21 (`decide/testdata/bakeoff/REPORT.md`). Uncommitted: a CORE-102 cache-key fix and the eval code (`make check` fails on gofumpt until `make fmt`). |
| 17 | 21 | 21 of 21 in code. CORE-109 (3) done 2026-11-24: bug bash (Linux CI job in a container passes; Windows compiles but has not run; the Windows UI hang fixed; `maxOutputTokens` setting; CORE-126 written). Before: CORE-108 (3) done 2026-11-24: routing eval run 1 (`core/internal/routeeval/REPORT.md`): frontier only 11/12 at $0.021, mid only 10/12 at $0.042, mid + escalation 10/12 at $0.041 (0 escalations in 77 checks), full router 11/12 at $0.037 (1 escalation, 2 requests to the small tier); a smoke test of the pipeline, not a measurement. CORE-097 (real sessions) still open. CORE-107 (5) done 2026-11-23: the `route` hook (D-092), shadow by default. CORE-106 (5) done 2026-11-23: the `escalate` hook (D-091, `docs/routing.md`), shadow by default. CORE-125 (3) done 2026-11-22: `type: "gemini"`, live test passing, bake-off run 3 (d1 → Gemini at 0.7: 90.0% tier accuracy, p95 627 ms, ≈ $0.009 per 1,000). CORE-105 (2) done 2026-11-23: `models.tiers`, `--list-tiers`, `--model tier:<name>` (D-090) | none so far | `main` (TUI, `/model`, `/login`) merged 2026-11-23 (D-089). |
| 18 | 19 | 19 of 19. CORE-112 (3) done 2026-11-24: context eval run 1 (`core/internal/routeeval/CONTEXT_REPORT.md`), DeepSeek V4.1 Flash, 5 long tasks × 5 setups at a 12K limit: baseline 5/5 at $0.046, eviction 5/5 at $0.047, decision compaction 4/5 at $0.046 (the failure a duplicate import, not context), both 5/5 at $0.055, eager eviction 5/5 at $0.068 (3 evictions); Haiku 5.5 subset baseline 2/2 at $0.030, both 2/2 at $0.043. Neither hook changed pass rate, context size or cost; both stay shadow (D-099); a first look, not a measurement. Review fixes (D-098): eviction count reset after compaction, compaction abort recorded, mid-run eviction on a steer; eviction checks `minSavedTokens` after `maxItems`; routed cache misses priced from the catalog. CORE-110 (5), CORE-111 (5), CORE-113 (3), CORE-114 (3) done 2026-11-24 | none | The demo (`larp-rpc < long-session.jsonl`) was not run as written; the eval shows the same context size per call. Open, not ticketed: the `compact` hook asks its classifier inside the compaction, so shadow mode adds latency; decision compaction should aim at the recent tail's size (D-099); a measurement needs longer sessions with larger tool output. The eval's session files are kept outside the repo (local paths inside). |
| 19 | 17 | | | |
| 20 | 16 | | | |
| T1 | 17 | 17 (TUI-001…005) | none | TUI on `core/app`; /model, /login, approvals (D-086 to D-088). |
| T2 | 19 | 13 so far (TUI-008…010) | in progress: TUI-007, TUI-011 | Editor, sessions and footer done 2026-11-21 (below). TUI-006 dropped: the Gemini hang was an API key problem. |
| T3 | 16 | | | |

**Backlog (in no sprint):** [CORE-126](tickets/CORE-126.md) (escalate a stuck run, 3), [CORE-127](tickets/CORE-127.md)
(subagents, PLAN S1, 8: built on the `subagents-branch`, ported onto the permission layer and pi's shape in D-100; open:
`larp-rpc`, a TUI view of children) and [CORE-128](tickets/CORE-128.md) (background jobs, 3: done, to be its own PR).
TUI enhancements, added 2026-11-25, **all five done 2026-11-26** (CI still to run): [TUI-028](tickets/TUI-028.md) (`!command`, 2),
[TUI-029](tickets/TUI-029.md) (`/compact [focus]`, 1), [TUI-030](tickets/TUI-030.md) (`/export` to Markdown, 1),
[TUI-031](tickets/TUI-031.md) (`/larp` writes AGENTS.md, 2) and [TUI-032](tickets/TUI-032.md) (`$EDITOR` with ctrl+g, 1).

### Sprint 0 review (2026-10-22)

**Done:** all 9 tickets. 4 packages have tests. Coverage: contract 99.2%, larptest 99.2%, archtest 90.4%,
covercheck 88.9%.

**Pending (not doable from the repo alone):**
- ~~CI has not run on GitHub yet (no remote).~~ Update 2026-11-12: the remote exists (`TangerineGlacier/larp`) and CI
  has run; the failures it found are fixed in CORE-057. The workflow passes actionlint.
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
- ~~**CI has never run** (no remote).~~ Update 2026-11-12: CI ran on 2026-10-23 and 2026-10-26 and failed. Windows
  `TestExecTimeoutKills` and `TestExecAbortKillsWholeTree` (an exit code of 1 for a terminated job, and Git Bash
  PIDs that Windows does not know), `TestDecodeErrors` on newer Go (it pinned `encoding/json` error wording), and
  three `docker-env` tests (root-owned files, and a test that asked the host about `rg`) are fixed in CORE-057;
  a green CI run confirms them.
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
  confirmed. (The remote arrived within days, and the first Windows run found real bugs: see the Sprint 7 update.)

### Sprints 8–13 review (recorded 2026-11-21)

These sprints shipped in PR #1 (`592940a`), with CI fixed in `74cecd9` and the RC tagged as `core/v1.0.0-rc.1`
(`10731da` has its changelog). The rows above come from the tickets' status sections. The open items all need
something this checkout cannot provide: pi itself (CORE-065), recorded real streams (CORE-083, the second halves of
CORE-078 and CORE-081), and the teammates' sign-off on the RC. Since then, the TUI's first cut landed (PR #3 and #4,
D-071), and the Ollama provider and a `-p` argument fix landed (`0f8bf0e`).

**CORE-087, the real task (2026-11-21).** The model was `openrouter/openrouter/free` (OpenRouter's free router), at
$0. The bug was a planted one: `add` returning `a - b`.
- `larp -p` found the bug in one run, with one `read` call.
- In the TUI, a denied edit took 3 turns (8.4k in / 423 out) and the model stopped to ask. The allowed edit took 3
  turns (5.7k in / 332 out) and fixed the file.

**What went wrong:** a `google/gemini-3.5-flash` run printed nothing for 120 s. It turned out to be a problem with
the API key, not with larp, so it has no ticket. A bug in a real repository
is still to be tried.

### Sprint T1 review (2026-11-21)

**Done:** TUI-001 to TUI-005, 17 points.
- `core/app` assembles the agent for print mode and the TUI.
- The TUI is `core/cmd/larp/internal/tui`, and it depends only on `app`, `approval`, `teabridge` and `contract`.
- New: `/model`, `/login`, `/logout`, `/approvals`, `/help`, ⇧tab, and the approval dialog.
- `make check` is clean and `go test -race ./...` passes. Coverage: approval 97.9%, settings 95.7%, tui 86.8%,
  auth 85.2%, app 83.9%, cmd/larp 83.7%, all with new gates in `coverage.json`.

**Decided against:** OAuth logins for Anthropic. Its Claude Code legal page says Free, Pro and Max OAuth is for
Claude Code and Anthropic's own apps, and that third-party developers may not offer Claude.ai login or route requests
through those credentials. Anthropic therefore stays on API keys. `auth.json` keeps `oauth` entries verbatim, so a
provider that officially supports third-party OAuth can be added later. OpenRouter documents a PKCE flow that
returns an API key.

**Found:** engine warnings are written to stderr while the TUI draws on the same terminal (TUI-007). A Gemini run
that hung was an API key problem, not a larp bug.

**Next:** Sprint T2.

### Sprint T2 progress (2026-11-21)

**Done:** TUI-008 (editor: multi-line, history, follow-ups, slash-command completion), TUI-009 (`/resume`, `/new`,
`/fork`, `/name`, with session switching in `app.Runtime`) and TUI-010 (footer: context, cost, cache, thinking;
`/thinking`, ctrl+t; retry and compaction states). 13 of 19 points.

**Dropped:** TUI-006. The Gemini run that hung on 2026-11-21 was an API key problem, not a larp bug.

**Open:** TUI-007 (logs off the screen) and TUI-011 (transcript), then the full working day in the TUI.

### Sprint 13 review: CORE-087, a real task (2026-11-24)

CORE-087, the PLAN M4 check, run late, once an OpenRouter key was available.

- **The bug:** a real one from larp's own history, fixed in `110f53e`. The evict hook checked `minSavedTokens`
  against every old tool result and only then cut the batch to `maxItems`, so it could ask the classifier about a
  batch too small to pass. The run worked in a worktree at `518804a`, the commit before the fix.
- **The prompt** gave the symptom as a user would report it ("the evict decision hook sometimes calls the classifier
  for a batch that can never reach minSavedTokens … with many small old tool results and maxItems set low"), asked for
  a fix and a regression test, and said to run `go test ./decide`. It did not name the cause.
- **The run:** `larp -p --mode json --model openrouter/deepseek/deepseek-v4.1-flash --permission-mode off
  --max-output-tokens 16384`, from the `core` directory. 12 turns, 15 tool calls (bash 9, read 4, edit 2), no tool
  errors, 80 seconds, $0.0061 (larp's estimate: 23.7K input, 163.5K cached, 10.3K output tokens; 87% cache hit).
- **The result:** it read `evict.go` and its tests, found the cause, and made the same fix as `110f53e` (cut to
  `maxItems` before the check), with a regression test. It checked on its own that the test fails without the fix,
  then ran gofmt and `go test ./decide`. `110f53e`'s regression test, which it never saw, passes against its fix.
- **What went wrong:** little. Its test's comment says "four old results" where the conversation it builds has three
  (the two most recent turns are never candidates); the test itself is right. The prompt pointed at the conditions
  that trigger the bug, which narrows the search; a vaguer report would test the harness harder.

### Sprint 15 review (2026-11-21)

**Done:** 16 of 19 points. CORE-095 (5), CORE-096 (3), CORE-098 (5) and CORE-099 (3) are built, tested and
documented. CORE-097 (3) is built, but its third acceptance criterion is carried over (below).
- **Classifier on device (CORE-095):** `type: "llama-server"` in `decide.backends`. Checked against a real server
  (llama.cpp b12110 serving Bonsai-27B Q1_0, a thinking model): `TestLlamaIntegration` passes, and replies recorded
  from it (`testdata/llama/live`) are replayed by `TestLlamaLiveRecordings`, which checks the probabilities against a
  softmax worked out from the recorded log-probabilities.
- **Wiring (CORE-096):** `decide.Load` and `decide.Setup`, the `decision` event, and the test that every hook in shadow
  behaves exactly as with no hooks.
- **Shadow replay (CORE-097):** `larp replay <session> --policy hooks.json` and `scripts/plot-decisions.py`.
- **Approvals (CORE-098, CORE-099):** the `Ask` verdict, the `Approver`, the `approval_request` and `approval_resolved`
  events, and answers from RPC (pi's `extension_ui_request`), `larp -p --approve-tty`, teabridge and the TUI.
- **Gates:** `make check` 0 issues, `make test` (`-race`) green, `make cover` passes at 91.0% overall (`decide` and
  `decisionlog` 100%, `decide/classify` 95%).

**Found and fixed along the way:**
- **A coverage gate that failed.** The new `decide` and `decisionlog` code had no tests (both at 78% against a 90%
  floor). It now has them: `Setup`, `Load`, the default backend opener, the appender, `TopProbability` and the
  decision event.
- **A leak the integration test only showed against a real server.** A server that keeps connections alive leaves one
  idle in the default HTTP client's pool, and `goleak` reported it. The test now closes idle connections; the
  classifier itself was fine.
- **A stale `make cover`.** Go's test cache does not treat `fd` and `rg` on the `PATH` as inputs, so after installing
  them `make cover` replayed an old 85.1% for `tool/builtin` (their tests had skipped) until run with
  `GOFLAGS=-count=1`. If a coverage number does not move after the environment changed, bypass the cache first.
- **Hand-made fixtures differed from real replies in one way:** real log-probability entries carry a `bytes` field.
  It is ignored.

**Changes vs. plan:**
- Decisions D-076 to D-079; contract additions (approvals, the `decision` event) in
  [CONTRACTS_CHANGELOG.md](../../CONTRACTS_CHANGELOG.md), `ContractVersion` still `2.0.0`.
- Two small `ExtensionAPI` additions, `AppendEntry` and `EmitDecision` (D-078): hooks live in extensions, which cannot
  reach the session or the event bus otherwise. `EmitDecision` is narrower than a general `Emit` so an extension
  cannot forge `agent_end` or a tool event.
- A hook enforces shadow mode itself (`Deps.Policy.Acts()`); the shared integration test keeps each hook honest, and
  every hook ticket must pass it.

**Not done:**
- **CORE-097, third criterion: run on at least 5 real sessions. Carried over to Sprint 16.** Two things are missing.
  There are no recorded larp sessions (`~/.larp/sessions` holds only empty directories left by test runs), and no
  decision hook exists yet (`decide.builders` is empty), so a replay produces no decisions. The hook arrives with
  CORE-102. Plan: record about 5 sessions with larp against a llama-server before CORE-102 lands (Ollama also
  counts), replay them once it has, and write the result in the Sprint 16 review. CORE-124 and CORE-103 depend on it.
- **The tickets' definition-of-done boxes** are unticked on all five, as on the Sprint 14 tickets. They need a PR, a
  green CI run on Linux, macOS and Windows, and commits that start with `CORE-0xx:`. (Update 2026-11-21: the
  Sprint 15 work is committed as `3620a28` on `phase-3-decisions`; Phase 3 goes to `main` as one PR at the end.)
- **The demo** (`larp replay ... > decisions.jsonl`) has run only on the recorded session in the tests, not on a
  real session, for the same reason as CORE-097.

**Re-estimates:** none. Sprint 16 stays at 21 points; CORE-097's carry-over adds a run and a write-up, not new build.

**Open question:** test runs create empty directories under the real `~/.larp/sessions` (53 of them, named after test
temp directories). The cause is not investigated; a test is probably not isolating `LARP_HOME`.
(Answered 2026-11-21: all 64 files under `~/.larp/sessions` come from the `"persist"` case of `TestRunTaskFailures`
in `headless/headless_test.go`, which sets `Persist: true` without `t.Setenv("LARP_HOME", …)`.) Fixed 2026-11-22: the test sets `LARP_HOME` to a temp directory.

### CI on `main` (checked 2026-11-21)

The last three runs on `main` failed (2026-11-16 schedule, PR #3 and PR #4 merges); the last green run was
2026-11-16 06:40. None of the failures reproduce locally (macOS, `-race -count=100`).

| Failure | Where | Cause | Kind | Fixed (2026-11-22, `phase-3-decisions`) |
|---|---|---|---|---|
| `govulncheck`: GO-2026-5320 | lint job, since the TUI merges | `github.com/yuin/goldmark` v1.7.8 (indirect, via Glamour); fixed in v1.7.17 | dependency | goldmark v1.7.17; `govulncheck` finds no called vulnerability |
| `TestRetryController` hangs for 10 min | Windows; Linux flake hunt | `bifrostx` sends `StreamRetry` *before* registering its backoff, so an `AbortRetry` right after the event finds nothing waiting and the (1 h test) backoff runs out. Register the abort channel before sending the event | **product race** | `retryWait` registers the abort channel before `StreamRetry` is sent; `backoff` only waits |
| `TestManualCompact`: `TokensAfter >= TokensBefore`, then a nil-`Run` panic | Linux flake hunt | The cut compacted a single message, and the digest (488 tokens) was bigger than what it replaced (477). Compaction should not apply a result that does not shrink the context; the test's follow-up panic is collateral | test | The real cause: the second `Compact` call, meant to hit `ErrBusy`, can run after the first finishes and compact again (one message, so it grows), and the test read the *last* compaction entry. The test now waits for that run and checks the first entry. A product guard (skip a compaction that does not shrink) was tried and dropped: an overflow must compact even when the estimate says it will not shrink |
| `TestSummaryFallbacks/empty` | Windows | The 50 ms summary timeout fired on a slow runner before the "empty" reply arrived | test timing | Only the `timeout` case keeps 50 ms; the others get 30 s |
| `TestBashMillionLines` 8.4 s against a 5 s budget | Linux flake hunt | Shared runner under `-race -count=20` | test budget | 5 s without `-race`, 30 s with it (catches a hang); docs/perf.md's budget is unchanged |

### Sprint 17 bug bash (CORE-109, 2026-11-24)

Phase 3 has not run on CI: `phase-3-decisions` is local until its one PR. Checked locally instead:

- **Linux**: the CI test job in a `golang:1.27.4` container (ripgrep and fd installed, `LARP_CI=1`, `-race`, coverage):
  every package passes, coverage gates met (91.5% overall).
- **macOS**: `make check`, `make test`, `make cover` pass. `govulncheck`: no called vulnerability. pi compatibility
  (`-tags picompat`, pi at `ab74d4624`): passes.
- **Windows**: every package and its tests compile and vet with `GOOS=windows` (the `eval` tag too); not run. The
  permission and bash-analysis tests compare against Unix paths (`/etc/hosts`, `dir(/var/log)`, `/home/dev/.ssh`), which
  have no drive letter on Windows; some of them are expected to fail there. Needs a Windows CI run before the PR.

`main` itself is red since PR #3; the last run (PR #5, 2026-11-21) failed lint, macOS and Windows, passed Linux.

| Bug | Where | Cause | Kind | Fixed (`phase-3-decisions`) |
|---|---|---|---|---|
| Windows test job hangs until cancelled; the log ends in terminal escape codes | `main` CI, PR #5 | `TestFlagErrors`'s "no -p" case expected `larp` without `-p` to fail because there is no terminal. On Linux and macOS the UI fails to start; on Windows Bubble Tea opens the console and waits | **product + test** | `larp` without `-p` refuses when stdout is not a terminal, with a hint to use `-p`, before opening anything (`TestInteractiveNeedsATerminal`). Also better for `larp > file` |
| `TestTUIApprovals`: header lacks "approvals: ask" | `main` CI, PR #5, macOS | the mode came after the working directory in the header and was cut off by long temp paths | product | fixed in the merge (D-089): the mode comes before the directory |
| `govulncheck` | `main` CI, lint | goldmark v1.7.8 | dependency | fixed 2026-11-22 (above) |
| GLM-5.3 ended a run after 5 output tokens with no tool call (`bank`, routing eval run 1) | routing eval | not reproduced: 3 of 3 reruns passed (9 to 12 turns). Whether the reply was empty is unknown, so no engine change | provider, probably | the eval now records each run's final text and stop reason, so a repeat shows what came back |
| Requests asked for the model's whole output limit | routing eval | found in CORE-108 | product | `--max-output-tokens` (CORE-108), and now `maxOutputTokens` in `settings.json` for the TUI and `larp-rpc` (the flag wins) |

Found, not a bug: the escalate hook does not notice a run that is stuck (the mid model's failures in the routing eval
were all out-of-turns runs). Written up as [CORE-126](tickets/CORE-126.md), backlog.

### Sprints T3 and T4 review (2026-11-25)

On the local branch `tui-enhancements`, one commit per ticket. Every ticket's acceptance criteria name their tests.

**Done, T4 (33 points):** TUI-017 diffs, TUI-018 thinking blocks, TUI-019 collapsible output (ctrl+o, /expand),
TUI-020 resume renders like the live run (closes TUI-011), TUI-007 logs to `$LARP_HOME/logs/larp.log`, TUI-015 long
transcripts (176 ms → 1.2 ms a streaming frame at 2,000 messages; bubbles' viewport replaced), TUI-016 light terminals
(Catppuccin Latte), TUI-021 /settings, TUI-022 image paste (ported onto Phase 3's paste routing), TUI-023 subagents and
background jobs (/children, /jobs), TUI-024 the "/" polish and the start screen, TUI-025 the model picker, CORE-129
models.dev at run time (D-101).

**Done, T3 (11 points):** TUI-012 `larp-rpc` on the shared `app.BuildExtensions` (subagents and background jobs over RPC;
the conformance suite gains question lines), TUI-013 narrower "allow always" rules, saved to settings.json, /approvals
(D-102), TUI-014 custom OpenAI-compatible providers.

**Not done:** saving allow rules to a project's `.larp/settings.json` (TUI-013): refused by D-102, a project file can only
deny. The T2 goal (a full working day in the TUI) needs a person. CI has not run on the branch (it is local, and GitHub Actions was blocked by billing on 2026-11-24).

**Live check (TUI-005, re-run 2026-11-25 on the T3/T4 TUI):** `openrouter/openrouter/free`, $0, three runs, all
passed: no model at start, `/login` stores the key and opens the picker, `/model` switches, the dialog shows the real
diff, a denied edit leaves the file unchanged, an allowed one applies. The first run found that a denied call only told
the model "denied": the free model retried the edit about ten times. A deny without a note now also tells it to stop and
ask (TUI-004's "the model is told to wait"); after that the model stopped and asked every time.

**Found and fixed along the way:** `/model` and other commands jumped to the bottom after running (the image port had
moved the jump), an empty-session leak on every launch (fixed earlier on `tui/aesthetics`), larp-rpc's context eval
calibrated to the old tool set (the tools' schemas now take about 2,400 tokens; the eval's window grew to 7,500), and an
`edit(<dir>)` rule that the permission layer would otherwise have read as a rule for the whole tool (TestRulesLimitedToADirectory).

### Sprints 19 and 20 review (2026-11-25)

**Done:** all 33 points, on branch `sprint-19-20-tools-mcp`, one commit per ticket, in dependency order (116, 120, 117,
119, 118, 115, 121, 123, 122). Each ticket was built tests first, and each rule it adds was checked against a
deliberately broken copy of the code (a test must fail). Decisions D-103 to D-109.

| Ticket | Pts | What | Notes |
|---|--:|---|---|
| CORE-116 | 3 | `tool_search` (`core/toolsearch`), pi's BM25 port and tests | Declared only while there are deferred tools. Layer 2, so the tools hook can rank with it. Text without spaces (Chinese, Thai) is split into character pairs: Go has no word segmenter |
| CORE-120 | 5 | MCP client (`core/mcp`, official Go SDK v1.8.0) | Configured in `mcp.json`, not `settings.json` (copyable from pi, Claude Desktop, Cursor). Project servers approved once per file content. Not done: OAuth, resources, `/mcp`, `toolExposure` |
| CORE-117 | 5 | The tools hook (shortlist) | Choice up to 3 candidates, Bool each above; unsure answers go to the `tool_search` ranking. `mcp` moved before the decision layer so the first request sees MCP tools |
| CORE-119 | 3 | The errors hook | Only tools safe to repeat are retried (`ls`, `find`, `grep`, MCP tools marked read-only or idempotent); a timed-out call with side effects may have done its work |
| CORE-118 | 3 | The skills hook | Above 20 skills; the choice is a session entry, so a resume keeps it; `/skill:` adds |
| CORE-115 | 3 | Cache warmer (`cache.Warmer`) | A spend limit and an idle rule instead of pi's cache economics, which larp does not have. The TUI reports typing; `larp-rpc` does not warm yet |
| CORE-121 | 3 | Tool selection eval | Run 1 below |
| CORE-123 | 5 | Bug bash | A Windows safety bug, test portability, an end-to-end MCP run |
| CORE-122 | 3 | Docs and release | Contract `2.1.0`, `docs/decisions.md`, `docs/mcp.md`, plan status, changelogs |

**Tool selection eval, run 1** (`core/mcp/testdata/tooleval/REPORT.md`): 32 tools (16 over MCP), 10 tasks, local
Qwen3 8B as the agent and as the tools hook's backend.

| Setup | Pass rate | Recall | Tools in first request | Input tokens per run |
|---|--:|--:|--:|--:|
| all tools declared | 9/10 | 1.00 | 32 | 3,701 |
| deferred, `tool_search` only | 3/10 | 0.35 | 1 | 733 |
| deferred, tools hook on | 10/10 | 1.00 | 3.7 | 870 |

`tool_search` alone fails a small model three ways: it does not search, it searches with words that match the wrong
tool (BM25 has no notion of meaning), or it stops after the search. The shortlist avoids all three.

**Bug bash (CORE-123).** On Windows, shell paths that start with `/` were cleaned into `\…` paths, so the hard deny rules
for `rm -rf /`, `chmod -R 777 /` and writes to `/dev/sd*` did not match: those commands were asked about, or allowed in
`off` mode, instead of refused (D-109). The existing tests showed it, but only on Windows. Also fixed: four tests that
could not pass on Windows, and two tests CORE-117 broke by making the tools hook real. `go test ./...` now passes on
Windows except `session`'s `TestPerformance` (a timing budget this laptop misses; `core/cmd/larp-bench/README.md`). End
to end, `larp -p` with a stdio MCP server in `mcp.json` and local Qwen3 8B found the tool with `tool_search` and called
it over MCP.

**Not verified here:** `go test -race` (no cgo on the Windows laptop; CI runs it) and CI itself (no `gh` on the laptop).
`govulncheck` finds no called vulnerability; it lists unreachable ones in `golang.org/x/net` v0.61 (fixed in v0.62) and
`golang.org/x/crypto/openpgp`, which were there before.

**For the team:** the tag proposal for Phase 3 (CORE-122's last criterion) needs your agreement; a `core/v1.1.0-rc.1` on
contract `2.1.0` would fit the policy. The MCP SDK is a new dependency (D-104); Bifrost's fork of `mark3labs/mcp-go` stays
unused by larp.
