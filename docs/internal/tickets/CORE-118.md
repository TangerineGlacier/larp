# CORE-118: Skill selection

Labels: `core`, `area:tools`, `sprint-19`, `should-have`, `points:3`

## Description

PLAN D3: decide which skill descriptions go in the system prompt when there are many.

## Acceptance criteria

- [x] Above a configurable count, a Bool per skill decides inclusion for the session's first request; later changes only add
- [x] `/skill:<name>` still works for any skill
- [x] Tests with 50 synthetic skills

## Details

- **Sprint:** 19 (Caching and tool selection (PLAN D2, D3))
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-096
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-118:`
