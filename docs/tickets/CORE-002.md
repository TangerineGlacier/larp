# CORE-002: Tooling: Biome, Vitest, coverage thresholds, `npm run check`

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:2`

## Description

Add Biome for lint + format, Vitest with v8 coverage, and the scripts every later ticket relies on. Add a Biome rule set that bans `any` and enforces the layering rule (no `node:fs`/`node:child_process` under `src/tools/`, nothing imported into `src/contracts/`).

## Acceptance criteria

- [ ] `npm run check` runs `biome check` + `tsc --noEmit` across the workspace and fails on any error
- [ ] `npm test` runs Vitest; `npm run test:coverage` enforces thresholds (90% lines/branches for `src/tools/**` and `src/agent/**`, 80% global); thresholds start disabled per-dir until code exists, tracked in config comments
- [ ] `noExplicitAny` is an error; a test file with `any` fails `npm run check`
- [ ] Restricted-import rule: importing `node:fs` from `src/tools/x.ts` fails lint (verified by a fixture)
- [ ] README section "Developing" lists the scripts

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-003
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-002:`
