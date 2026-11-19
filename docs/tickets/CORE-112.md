# CORE-112: Context eval

Labels: `core`, `area:context`, `sprint-18`, `must-have`, `points:3`

## Description

Measure what D2 buys on long sessions.

## Acceptance criteria

- [ ] Long-session tasks (at least 5) run with and without eviction and decision compaction
- [ ] Reports context size per turn, cache hit ratio, cost and pass rate; results in the Sprint 18 review

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-110, CORE-111
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-112:`
