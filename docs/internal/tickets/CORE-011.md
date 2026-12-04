# CORE-011: tool.Registry: Add, Replace, Remove, List, Specs

Labels: `core`, `area:tools`, `sprint-1`, `must-have`, `points:2`

## Description

The pluggable registry from ARCHITECTURE §3.4. Built-ins register through the same API.

## Acceptance criteria

- [ ] `Add` returns `ErrDuplicateTool`; `Replace` overrides (incl. built-ins) and keeps position; `Remove` reports whether it existed
- [ ] Name validated against `^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`; schema must be a JSON object schema
- [ ] `Specs()` stable registration order (caching-friendly)
- [ ] `OnChange` callback; safe for concurrent use (`-race` test)

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-007
- **Blocks:** CORE-012, CORE-020, CORE-021, CORE-022, CORE-025, CORE-032, CORE-044
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-011:`
