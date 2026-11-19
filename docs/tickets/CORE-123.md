# CORE-123: Bug-bash buffer (Sprint 20)

Labels: `core`, `area:testing`, `sprint-20`, `must-have`, `points:5`

## Description

Time for integration bugs from teammates and real use.

## Acceptance criteria

- [ ] Every bug fixed has a regression test

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-123:`
