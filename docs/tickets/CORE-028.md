# CORE-028: Steering queue (and follow-up queue)

Labels: `core`, `area:agent`, `sprint-3`, `must-have`, `points:3`

## Description

`agent.steer()` injects a user message at the next turn boundary; `agent.followUp()` runs after the agent would stop. Follow-up is should-have and can be cut.

## Acceptance criteria

- [ ] Steer during streaming → injected after current tool batch, before next provider call; current tool calls not skipped
- [ ] Multiple steers injected in order in one boundary (mode `all`); `queue_update` emitted on enqueue and drain
- [ ] Steer while idle starts a run
- [ ] Injected messages have `origin: steer` and normal message events; persisted like other messages
- [ ] Abort clears neither queue; `clearQueues()` exists (documented)
- [ ] (Should) `followUp()` processed only when no tool calls and no steering remain

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026
- **Blocks:** CORE-039
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-028:`
