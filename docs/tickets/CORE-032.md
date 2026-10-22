# CORE-032: grep tool: ripgrep backend + JS fallback, .gitignore, result cap

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:5`

## Description

Regex search across files. Uses `rg --json` via `ExecEnv.exec` (argv form) when available; otherwise a JS walker using `ignore` and JS `RegExp`.

## Acceptance criteria

- [ ] Params: `pattern, path?, glob?, ignoreCase?, literal?, context? (0–5), limit? (default 100, max 1000)`
- [ ] Output grouped by file: `path:line: text`; long lines cut at 500 chars
- [ ] Cap reached → note `[limit reached; narrow the pattern or path]`
- [ ] Both backends pass the same shared test suite (run twice, backend forced via option)
- [ ] `.gitignore` (nested, negations), `.ignore`, and hidden-dir exclusion (`.git`) respected by both backends
- [ ] Invalid regex → isError with the engine's message
- [ ] Binary files skipped by both
- [ ] Concurrency `shared`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-024, CORE-019, CORE-011
- **Blocks:** CORE-033
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-032:`
