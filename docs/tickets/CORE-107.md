# CORE-107: Request router (PrepareRequest)

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:5`

## Description

PLAN D1 then: a `PrepareRequest` router modelled on pi's `virtual-models.ts`, choosing tier and thinking level per request.

## Acceptance criteria

- [ ] Route reason from the request: `user` (new prompt), `continuation` (after tool results), `retry`, `direct` (user picked a model; never routed)
- [ ] A Score question for step difficulty sets tier and thinking level by policy thresholds
- [ ] Respects stickiness from CORE-106 and prefers staying on the current model within a run, to protect the cache
- [ ] Uses `RequestState.Route`; routes recorded as `model_change` (D-065)
- [ ] Tests for each route reason and for the direct-model bypass

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096, CORE-105
- **Blocks:** CORE-108
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/virtual-models.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-107:`
