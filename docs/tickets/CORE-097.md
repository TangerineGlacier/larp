# CORE-097: Sessions: /resume, /new, /fork, names

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:5`

## Description

PLAN M7's session picker, and resume without restarting larp.

## Acceptance criteria

- [ ] `app.Runtime` can switch to another session (new, open, fork at an entry) and rebuild the agent; the TUI resubscribes with `SeqStart` so `seq` keeps increasing
- [ ] `/resume` lists this directory's sessions (name, first prompt, age, model) with a filter; `/new` starts a fresh one; `/fork` picks a user message to branch from
- [ ] `/name <text>` names the session (`session_info`), shown in the header and the picker

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-097:`
