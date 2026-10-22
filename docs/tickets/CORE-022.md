# CORE-022: ls tool: directory listing with type and size

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Implements `ls` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] Lists entries with type marker (`/` for dirs, `@` for symlinks) and human size for files
- [ ] Dirs first, then case-insensitive alphabetical; dotfiles hidden unless `all: true`
- [ ] Cap 500 entries with a `[N more entries]` note
- [ ] Missing path / file path → helpful isError
- [ ] `details.entries: {name, type, size}[]`; concurrency `shared`

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-011
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-022:`
