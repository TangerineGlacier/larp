# CORE-021: write tool: atomic create/overwrite with parent dirs

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Implements `write` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] Creates parents; atomic via ExecEnv
- [ ] Returns `Wrote N bytes (L lines) to path`
- [ ] Stale → `IsError`; existing-but-never-read → `IsError` (option `RequireReadBeforeOverwrite`, default true)
- [ ] Outside CWD refused unless `AllowWritesOutsideCWD`; symlink escape refused
- [ ] `Details`: `{path,bytes,lines,created,diff?}` (diff back-filled in CORE-031); concurrency `keyed` on realpath

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-018, CORE-011
- **Blocks:** CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-021:`
