# CORE-055: CLAUDE.md fallback for context files

Labels: `core`, `area:context`, `sprint-7`, `nice-to-have`, `points:1`

## Description

Load `CLAUDE.md` where no `AGENTS.md` exists in a directory, for repos that only have that file.

## Acceptance criteria

- [ ] Option `contextFileNames` default `["AGENTS.md", "CLAUDE.md"]`, first match per directory wins

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 1 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-044
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-055:`
