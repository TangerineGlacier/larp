# CORE-048: Cross-platform hardening

Labels: `core`, `area:exec`, `sprint-7`, `must-have`, `points:3`

## Description

Fix platform issues found during the sprints and add regression tests.

## Acceptance criteria

- [ ] Windows: long paths, UNC paths refused or handled, case-insensitive realpath comparison in tracker and outside-cwd checks
- [ ] macOS: `/private/var` vs `/var` temp-dir realpath handled
- [ ] No test skipped on any OS without a linked issue

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-040
- **Blocks:** CORE-051
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-048:`
