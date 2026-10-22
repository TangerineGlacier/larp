# CORE-050: Docs pass: README, contracts.md, events.md, rpc.md, TSDoc completeness

Labels: `core`, `area:docs`, `sprint-7`, `must-have`, `points:3`

## Description

Make the docs match the code. Add a TSDoc completeness check.

## Acceptance criteria

- [ ] Script `npm run docs:check` fails if any exported symbol lacks TSDoc
- [ ] Every example in docs is executed in a test (doc snippets extracted and type-checked)
- [ ] README: quick start, architecture link, teammate integration guide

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
- [ ] Commit message starts with `CORE-050:`
