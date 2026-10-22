# CORE-010: EventBus: subscribe/unsubscribe + async iterators, seq/ts stamping

Labels: `core`, `area:events`, `sprint-1`, `must-have`, `points:3`

## Description

The single emitter behind all event consumption. Stamps `seq`, `ts`, `runId`. Provides callback subscription and async iterators (global and per-run) with unbounded per-consumer buffers.

## Acceptance criteria

- [ ] `subscribe(fn)` returns an idempotent unsubscribe; listeners are called synchronously in subscription order
- [ ] A throwing listener does not stop delivery to others; it is reported once per listener as an `error` event (`source: engine`, non-fatal) without recursion
- [ ] `events()` iterator yields all events emitted after creation; `return()` detaches it; ends on `dispose()`
- [ ] `runEvents(runId)` iterator ends after that run's `agent_end`
- [ ] `seq` strictly increasing across runs; `ts` from an injectable clock (for deterministic golden tests)
- [ ] Dev-mode assertion (`LARP_DEV=1`): every emitted event JSON round-trips unchanged

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-006
- **Blocks:** CORE-013
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-010:`
