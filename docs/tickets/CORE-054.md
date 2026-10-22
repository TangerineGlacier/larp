# CORE-054: Provider recorder: capture real provider streams into MockProvider scripts

Labels: `core`, `area:testing`, `sprint-7`, `nice-to-have`, `points:2`

## Description

A wrapper `ModelProvider` that records events to a JSON script, so bugs found with real models become deterministic tests.

## Acceptance criteria

- [ ] `recordProvider(inner, path)` writes a script `MockProvider.fromFile` can replay
- [ ] Secrets (API keys in metadata) never written

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 2 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-008
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-054:`
