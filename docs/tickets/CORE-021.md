# CORE-021: write tool: atomic create/overwrite with parent dirs

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Implements `write` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] Creates parent directories; atomic write via ExecEnv
- [ ] Returns `Wrote N bytes (L lines) to path`
- [ ] Existing file changed since last read → isError (stale)
- [ ] Existing file never read → isError asking to read first (option `requireReadBeforeOverwrite`, default true)
- [ ] Path outside cwd refused unless `allowWritesOutsideCwd`; symlink escape refused
- [ ] `details`: `{path, bytes, lines, created: boolean, diff?}` (diff when overwriting, via CORE-031 helper once available; until then omitted)
- [ ] Concurrency: `keyed` on realpath

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-018, CORE-011
- **Blocks:** CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-021:`
