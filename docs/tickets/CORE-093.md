# CORE-093: Live check of the TUI on a real model

Labels: `core`, `area:testing`, `sprint-14`, `must-have`, `points:1`

## Description

Drive the real TUI model against a real provider: login, model switch, deny and allow an edit.

## Acceptance criteria

- [x] Start with no model; `/login` stores a key; `/model` switches; the approval dialog shows the real diff; a denied edit leaves the file unchanged; an allowed one applies

## Status (2026-11-21)

Done (2026-11-21) on `openrouter/openrouter/free` with a throwaway test (not committed: it needs a key). Deny: file unchanged, the model stopped and asked (3 turns, 8.4k in / 423 out). Allow: `calc.go` fixed, the following `read` not asked about (3 turns, 5.7k in / 332 out). Free model, $0. A `google/gemini-3.5-flash` print run hung with no output for 120 s; it was an API key problem, not larp.

## Details

- **Sprint:** 14 (TUI on app.Runtime: models, keys and approvals)
- **Estimate:** 1 points
- **Priority:** Must-have
- **Depends on:** CORE-090, CORE-091, CORE-092
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-093:`
