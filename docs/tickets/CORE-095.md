# CORE-095: Keep logs off the screen while the TUI runs

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:1`

## Description

In interactive mode the logger writes warnings to stderr, the same terminal Bubble Tea draws on, which garbles the view.

## Acceptance criteria

- [ ] While the TUI runs, logs go to `$LARP_HOME/logs/larp.log` (rotated) and warnings also show once in the status bar
- [ ] `-v` still logs debug output to the file; print mode keeps logging to stderr

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 1 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-095:`
