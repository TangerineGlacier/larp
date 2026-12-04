# CORE-079: Go 1.27.3 workspace bump

Labels: `core`, `area:tooling`, `sprint-12`, `must-have`, `points:1`

## Description

Bifrost requires Go 1.27.3 (D-061).

## Acceptance criteria

- [x] `core/go.mod` and `go.work` (via `go work use`) at 1.27.3
- [x] CI Docker image no longer `golang:1.26`
- [x] README, D-025, `CHANGELOG.md` and risk R12 updated

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 1 points
- **Priority:** Must-have
- **Depends on:** CORE-078
- **Blocks:** CORE-080
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-079:`
