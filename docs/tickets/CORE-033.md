# CORE-033: find tool: glob search respecting .gitignore

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

Glob file search via `rg --files --glob` or the JS walker + `picomatch`.

## Acceptance criteria

- [ ] Params: `pattern, path?, limit? (default 1000)`; results relative to search root, sorted
- [ ] `**/*.ts`, `src/**`, brace and negation globs behave identically on both backends (shared suite)
- [ ] Respects `.gitignore`; does not descend into `.git` or `node_modules` when ignored
- [ ] Windows: results use `/` separators for model consistency (decision recorded)
- [ ] Concurrency `shared`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-032
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-033:`
