# CORE-045: Extension API: tools, beforeToolCall, afterToolCall, transformContext, events, prompt

Labels: `core`, `area:extensions`, `sprint-6`, `must-have`, `points:5`

## Description

Implement `Extension.setup(api)` and the hook runner per ARCHITECTURE §3.6, with fail-safe error isolation.

## Acceptance criteria

- [ ] `extensions: Extension[]` option; `setup` awaited in order before the first run
- [ ] `beforeToolCall`: `block` → isError result with reason; `modify` → params re-validated; first block wins
- [ ] `afterToolCall`: shallow field-wise override, chained
- [ ] `transformContext`: chained, receives a clone, can modify system/messages/tools; `AgentOptions.transformContext` runs last
- [ ] Hook throws → fail-safe behaviour per §3.6 + `error{source:hook}` naming the extension
- [ ] `api.tools.replace(bash)` overrides the built-in for subsequent turns
- [ ] Hooks receive the run's AbortSignal

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-023, CORE-044, CORE-015
- **Blocks:** CORE-046, CORE-047, CORE-050
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-045:`
