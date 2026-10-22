# CORE-034: runTask headless API

Labels: `core`, `area:headless`, `sprint-4`, `must-have`, `points:3`

## Description

Implements `runTask` (ARCHITECTURE §3.10) for the benchmark teammate: no UI, collects events, returns metrics.

## Acceptance criteria

- [ ] Returns `{finalMessage, events, usage, durationMs, toolCallCount, endReason, messages}`; never rejects for agent failures
- [ ] `tools`: `"default"`, `"read-only"` (read/grep/find/ls), or explicit list
- [ ] `timeoutMs` → abort + `endReason: timeout`
- [ ] `onEvent` called live in addition to collection
- [ ] Two concurrent `runTask` calls in different temp dirs do not interfere (separate trackers, envs)
- [ ] Example in `docs/contracts.md` and a test using MockProvider

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026, CORE-031
- **Blocks:** CORE-035
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-034:`
