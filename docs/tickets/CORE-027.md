# CORE-027: Abort test matrix at every loop stage

Labels: `core`, `area:testing`, `sprint-3`, `must-have`, `points:3`

## Description

Data-driven test that aborts at each labelled point using `MockProvider.pauseAt` and tool latches.

## Acceptance criteria

- [ ] Stages covered: before first provider call, during transformContext, after `start`, mid text, mid thinking, mid tool-call args, after `done` before tools, during prepare/beforeToolCall, during shared tools, during bash (with grandchild), during afterToolCall, between turns, during steering injection
- [ ] Each case asserts: consistency invariant, single `agent_end{aborted}`, no unhandled rejections, no live child processes, agent reusable
- [ ] Runs on all 3 OSes in CI with no flakes over 20 repeated runs (`--repeat` job weekly)

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-027:`
