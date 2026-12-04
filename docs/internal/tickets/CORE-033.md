# CORE-033: find tool: glob search respecting .gitignore

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

Glob file search via `rg --files --glob` or the Go walker + `doublestar`.

## Acceptance criteria

- [ ] Params `pattern, path?, limit? (1000)`; results relative and sorted
- [ ] `**/*.go`, `src/**`, braces behave identically on both backends (shared suite)
- [ ] Respects `.gitignore`
- [ ] Results use `/` separators on all OSes (D-027)
- [ ] Concurrency `shared`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-032
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-033:`
