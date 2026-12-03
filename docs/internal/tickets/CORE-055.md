# CORE-055: CLAUDE.md fallback for context files

Labels: `core`, `area:context`, `sprint-7`, `nice-to-have`, `points:1`

## Description

Load `CLAUDE.md` where a directory has no `AGENTS.md`.

## Acceptance criteria

- [ ] `Options.ContextFileNames` default `["AGENTS.md", "CLAUDE.md"]`; first match per directory wins

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 1 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-044
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-055:`
