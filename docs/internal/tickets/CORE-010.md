# CORE-010: event.Bus: Subscribe, Events (iter.Seq), Chan; seq/ts stamping

Labels: `core`, `area:events`, `sprint-1`, `must-have`, `points:3`

## Description

The single emitter behind all event consumption: synchronous callbacks, range-over-func iterators and channels, each consumer with its own unbounded buffer.

## Acceptance criteria

- [ ] `Subscribe(fn) (unsubscribe func())`; unsubscribe idempotent; callbacks in subscription order
- [ ] A panicking callback is recovered, reported once as a non-fatal `ErrorEvent{Source: engine}`, and does not affect others
- [ ] `Events(ctx) iter.Seq[contract.Event]` and `Chan(ctx) <-chan contract.Event` deliver every event after creation; stop on ctx cancel or `Close()`; breaking out of a range loop detaches
- [ ] `RunEvents(runID)` ends after that run's `AgentEnd`
- [ ] `Seq` strictly increasing; clock injectable for golden tests
- [ ] `go test -race` clean; goleak clean after `Close()`
- [ ] `LARP_DEV=1` asserts every event JSON round-trips

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-006
- **Blocks:** CORE-013, CORE-056
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-010:`
