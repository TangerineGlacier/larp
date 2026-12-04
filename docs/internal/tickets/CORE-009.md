# CORE-009: Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, tag core/v0.1.0

Labels: `core`, `area:docs`, `sprint-0`, `must-have`, `points:2`

## Description

Publish the frozen contracts so teammates can depend on a tagged module version.

## Acceptance criteria

- [ ] `docs/contracts.md` covers every exported identifier in `contract` and says which side each teammate implements
- [ ] `CONTRACTS_CHANGELOG.md` 0.1.0 entry + the change policy (SPRINT_PLAN §4)
- [ ] `ContractVersion = "0.1.0"`
- [ ] Git tag `core/v0.1.0` (Go submodule tag format) and `go get github.com/sreevatsansridhar/larp/core@v0.1.0` works from a scratch module
- [ ] Announcement posted with links

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-004, CORE-005, CORE-006, CORE-007, CORE-008
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-009:`
