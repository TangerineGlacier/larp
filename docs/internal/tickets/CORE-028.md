# CORE-028: Steering queue (and follow-up queue)

Labels: `core`, `area:agent`, `sprint-3`, `must-have`, `points:3`

## Description

`Agent.Steer` injects a user message at the next turn boundary; `Agent.FollowUp` runs after the agent would stop. Follow-up is should-have.

## Acceptance criteria

- [ ] Steer during streaming → injected after the current tool batch, before the next provider call; current calls not skipped
- [ ] Multiple steers injected in order; `QueueUpdate` on enqueue and drain
- [ ] Steer while idle starts a run
- [ ] Injected messages have `Origin: steer`, normal message events, and are persisted
- [ ] `ClearQueues()`; abort keeps queues
- [ ] (Should) `FollowUp` processed only when no tool calls and no steering remain

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026
- **Blocks:** CORE-039
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-028:`
