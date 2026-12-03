# CORE-032: grep tool: ripgrep backend + Go fallback, .gitignore, result cap

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:5`

## Description

Regex search across files. `rg --json` via `ExecEnv.Exec` (argv) when available; otherwise a Go walker with a gitignore matcher (spike: pick the library; record in DECISIONS) and RE2.

## Acceptance criteria

- [ ] Params `pattern, path?, glob?, ignoreCase?, literal?, context? (0–5), limit? (100, max 1000)`
- [ ] Output grouped by file, `path:line: text`; long lines cut at 500 runes
- [ ] Cap → `[limit reached; narrow the pattern or path]`
- [ ] One shared test suite run against both backends
- [ ] Nested `.gitignore` + negation, `.ignore`, `.git` excluded — both backends
- [ ] Invalid regex → `IsError`; binary files skipped
- [ ] Concurrency `shared`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-024, CORE-019, CORE-011
- **Blocks:** CORE-033
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-032:`
