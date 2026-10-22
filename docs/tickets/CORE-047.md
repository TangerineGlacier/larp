# CORE-047: Coverage push: ≥90% on tools/ and agent/

Labels: `core`, `area:testing`, `sprint-7`, `must-have`, `points:3`

## Description

Close coverage gaps found by the report; add tests for uncovered branches rather than excluding them.

## Acceptance criteria

- [ ] Coverage thresholds enforced in CI: 90% lines and branches for `src/tools/**`, `src/agent/**`; 80% global
- [ ] Any `/* v8 ignore */` has a comment justifying it; fewer than 10 in total

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-045
- **Blocks:** CORE-051
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-047:`
