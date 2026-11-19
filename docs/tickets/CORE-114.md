# CORE-114: Cache stats

Labels: `core`, `area:caching`, `sprint-18`, `should-have`, `points:3`

## Description

Port pi's `cache-stats.ts`: make cache hits visible and measurable.

## Acceptance criteria

- [ ] Per-turn and per-session cache read/write tokens and hit ratio in `usage` events and RPC `get_session_stats`
- [ ] `larp -p --mode json` reports them at the end
- [ ] Tests on scripted usage

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/cache-stats.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-114:`
