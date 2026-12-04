# CORE-051: Release candidate core/v1.0.0-rc.1

Labels: `core`, `area:release`, `sprint-7`, `must-have`, `points:2`

## Description

Cut the RC teammates pin to.

## Acceptance criteria

- [ ] `CHANGELOG.md` + `CONTRACTS_CHANGELOG.md` updated; `ContractVersion = "1.0.0"`
- [ ] `go mod tidy` clean; `govulncheck ./...` clean
- [ ] Each teammate confirms their integration builds against the RC
- [ ] Tag `core/v1.0.0-rc.1`

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-047, CORE-048, CORE-050
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-051:`
