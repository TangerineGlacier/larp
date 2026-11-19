# CORE-122: Phase 3 docs and release

Labels: `core`, `area:docs`, `sprint-20`, `must-have`, `points:3`

## Description

Close Phase 3: docs, contract 2.1.0 notes, and a release candidate.

## Acceptance criteria

- [ ] ARCHITECTURE.md (decide packages and layers), `docs/decisions.md` for policy authors, PLAN.md status
- [ ] `CONTRACTS_CHANGELOG.md` 2.1.0 complete; `CHANGELOG.md` entry
- [ ] `make check`, `make cover`, `make vulncheck` green; tag proposal agreed with teammates

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-104, CORE-121
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-122:`
