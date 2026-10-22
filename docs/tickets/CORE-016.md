# CORE-016: examples/minimal.ts: engine + MockProvider printing events

Labels: `core`, `area:examples`, `sprint-1`, `must-have`, `points:1`

## Description

A tiny runnable example proving the engine works end to end. Not the TUI. Grows each sprint as tools land.

## Acceptance criteria

- [ ] `node examples/minimal.ts` (Node type stripping, no tsx) prints one line per event: `seq type summary`
- [ ] `--json` flag prints raw JSON lines instead
- [ ] Uses a scripted MockProvider and an `echo` demo tool in Sprint 1
- [ ] Smoke-tested in CI (exit code 0, output contains `agent_end`)

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 1 points
- **Priority:** Must-have
- **Depends on:** CORE-015
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-016:`
