# CORE-109: Bug-bash buffer (Sprint 17)

Labels: `core`, `area:testing`, `sprint-17`, `must-have`, `points:3`

## Description

Time for bugs from the first real use of the decision layer and auto mode.

## Acceptance criteria

- [ ] Every bug fixed has a regression test

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-109:`
