# CORE-007: Contracts: tools, ExecEnv, extensions, sessions, compaction, headless, RPC

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:5`

## Description

Define the remaining interfaces (ARCHITECTURE §3.4–3.10) as types only: `ToolDefinition`, `ToolResult`, `ToolContext`, `ToolUpdate`, `ToolConcurrency`, `ExecEnv`, `Extension`/`ExtensionApi` and hook signatures, `Session`/`SessionStore`/`SessionEntry`, `Compactor`, `RunTaskOptions`/`TaskResult`, and the RPC line protocol.

## Acceptance criteria

- [ ] All listed types exported from `@larp/core/contracts` with TSDoc on every member
- [ ] `CONTRACT_VERSION = "0.1.0"` exported
- [ ] `docs/rpc.md` drafted with every command/response and an example session transcript
- [ ] Benchmark teammate approved `RunTaskOptions`/`TaskResult`; web-UI teammate approved RPC; caching teammate approved `transformContext` signature + `CacheHint`
- [ ] No runtime code in `src/contracts/` except `CONTRACT_VERSION`

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-004, CORE-005
- **Blocks:** CORE-009, CORE-011, CORE-017, CORE-036
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-007:`
