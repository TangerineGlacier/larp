# CORE-051: Release candidate 1.0.0-rc.1

Labels: `core`, `area:release`, `sprint-7`, `must-have`, `points:2`

## Description

Cut the RC that teammates pin to.

## Acceptance criteria

- [ ] `npm pack` contents reviewed (no tests/fixtures shipped except `./testing`)
- [ ] `CHANGELOG.md` + `CONTRACTS_CHANGELOG.md` updated; `CONTRACT_VERSION` = 1.0.0
- [ ] Each teammate confirms their integration runs against the RC
- [ ] Tag `core-v1.0.0-rc.1`

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-047, CORE-048, CORE-050
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-051:`
