# CORE-009: Contract freeze: contracts.md, CONTRACTS_CHANGELOG.md, DECISIONS.md, v0.1.0

Labels: `core`, `area:docs`, `sprint-0`, `must-have`, `points:2`

## Description

Publish the frozen contracts. Write `docs/contracts.md` (one section per interface, with who owns which side), start `CONTRACTS_CHANGELOG.md`, record Sprint 0 decisions, tag `core-v0.1.0`.

## Acceptance criteria

- [ ] `docs/contracts.md` covers every export of `@larp/core/contracts` and links to events.md and rpc.md
- [ ] `CONTRACTS_CHANGELOG.md` has the 0.1.0 entry and the change policy (SPRINT_PLAN §4)
- [ ] `DECISIONS.md` lists every dependency with justification and every Pi deviation
- [ ] Git tag `core-v0.1.0`; announcement posted to the team channel with links

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-004, CORE-005, CORE-006, CORE-007, CORE-008
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-009:`
