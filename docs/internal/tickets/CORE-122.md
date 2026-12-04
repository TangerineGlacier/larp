# CORE-122: Phase 3 docs and release

Labels: `core`, `area:docs`, `sprint-20`, `must-have`, `points:3`

## Description

Close Phase 3: docs, contract 2.1.0 notes, and a release candidate.

## Acceptance criteria

- [x] ARCHITECTURE.md (decide packages and layers), `docs/decisions.md` for policy authors, PLAN.md status
- [x] `CONTRACTS_CHANGELOG.md` 2.1.0 complete; `CHANGELOG.md` entry
- [ ] `make check`, `make cover`, `make vulncheck` green; tag proposal agreed with teammates

  2026-11-25, on the Windows laptop: format, vet and build are clean; lint finds one misspell false positive in
  `tool/builtin/files_windows_test.go` (a Windows-only file CI's Linux lint does not see). Coverage: every package this
  phase touched meets its gate and the total is 90.7%; `execenv`, `internal/toolbin` and `tool/builtin` fall below theirs
  only because their Linux-only code does not run on Windows (CI checks coverage on Linux). `govulncheck`: no called
  vulnerability. Still open: CI on Linux, macOS and Windows with `-race`, and the tag proposal (a `core/v1.1.0-rc.1` on
  contract 2.1.0 is suggested in the Sprints 19 and 20 review), which needs the teammates.

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-104, CORE-121
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-122:`
