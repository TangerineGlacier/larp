# CORE-047: Coverage push: ≥ 90% on tool/..., internal/textedit, agent, event

Labels: `core`, `area:testing`, `sprint-7`, `must-have`, `points:3`

## Description

Close the gaps; add tests rather than exclusions.

## Acceptance criteria

- [ ] `covercheck` thresholds enforced in CI: 90% for the listed packages, 80% overall
- [ ] Every exclusion justified in a comment

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-045
- **Blocks:** CORE-051
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-047:`
