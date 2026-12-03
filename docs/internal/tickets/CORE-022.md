# CORE-022: ls tool: directory listing with type and size

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Implements `ls` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] Type marker (`/` dir, `@` symlink) and human size
- [ ] Dirs first, then case-insensitive alphabetical; dotfiles hidden unless `all`
- [ ] Cap 500 with `[N more entries]`
- [ ] Missing path / file path → helpful `IsError`
- [ ] `Details.entries`; concurrency `shared`

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-011
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-022:`
