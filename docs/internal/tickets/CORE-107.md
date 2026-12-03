# CORE-107: Request router (PrepareRequest)

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:5`

## Description

PLAN D1 then: a `PrepareRequest` router modelled on pi's `virtual-models.ts`, choosing tier and thinking level per request.

## Acceptance criteria

- [x] Route reason from the request: `user` (new prompt), `continuation` (after tool results), `retry`, `direct` (user picked a model; never routed)
- [x] A Score question for step difficulty sets tier and thinking level by policy thresholds
- [x] Respects stickiness from CORE-106 and prefers staying on the current model within a run, to protect the cache
- [x] Uses `RequestState.Route`; routes recorded as `model_change` (D-065)
- [x] Tests for each route reason and for the direct-model bypass

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096, CORE-105
- **Blocks:** CORE-108
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/virtual-models.ts`

## Tests

In `core/decide/router_test.go`, plus `route.Set.Locate` in `core/decide/route/route_test.go` (`TestLocate`):

- Route reasons `user`, `continuation`, `retry` and `direct` (the direct-model bypass): `TestRouteReasons`
- The difficulty Score sets tier and thinking level by the thresholds: `TestRouteTiersAndThresholds`, `TestRouteState`
- Stickiness from CORE-106, and staying on the run's model: `TestRouteRespectsEscalation`, `TestRouteStaysWithinARun`, `TestRouterAndEscalationTogether`
- `RequestState.Route`, recorded as `model_change`: `TestRouterInAnAgent`
- Shadow mode and failures: `TestRouteShadowAndFailures`, `TestRouteWithoutAnAnswer`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-107:`
