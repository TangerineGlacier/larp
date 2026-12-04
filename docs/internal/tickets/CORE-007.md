# CORE-007: Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:5`

## Description

Remaining interfaces (ARCHITECTURE §3.4–3.10), types only: `Tool`, `ToolSpec`, `ToolResult`, `ToolContext`, `ToolUpdate`, `Concurrency`, `FileTracker`, `ExecEnv`, `Extension`/`ExtensionAPI` and hook func types, `Session`/`SessionStore`/`SessionEntry` variants, `Compactor`, `TaskOptions`/`TaskResult`, RPC line types.

## Acceptance criteria

- [ ] All types exported from `contract` with doc comments
- [ ] `SessionEntry` sealed union incl. `UnknownEntry` that preserves raw JSON
- [ ] `docs/rpc.md` drafted with every command/response and an example transcript
- [ ] Benchmark teammate approved `TaskOptions`/`TaskResult`; web-UI teammate approved RPC; caching teammate approved `TransformContextHook` + `CacheHint`
- [ ] `contract` still imports only the standard library (archtest)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-004, CORE-005
- **Blocks:** CORE-009, CORE-011, CORE-017, CORE-036
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-007:`
