# CORE-052: Bug-bash buffer

Labels: `core`, `area:release`, `sprint-7`, `must-have`, `points:5`

## Description

Reserved capacity for issues raised by teammates during integration. Unused points go to nice-to-haves.

## Acceptance criteria

- [ ] All bugs labelled `integration` triaged; P0/P1 fixed or explicitly deferred with teammate sign-off

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-052:`
