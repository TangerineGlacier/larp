# CORE-099: Transcript: thinking, diffs and collapsible tool output

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:5`

## Description

Show what the agent did, compactly (PLAN M7: thinking, tool calls, bash output, diffs).

## Acceptance criteria

- [ ] Thinking appears as a dim, collapsed block while streaming and after
- [ ] edit and write results render their `Details` diff with added and removed lines coloured
- [ ] bash output shows the last lines while running and collapses to a summary; ctrl+o expands the latest tool output, `/expand` all
- [ ] Resuming a session renders the same as the live run did (seedHistory uses the same renderers)

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-099:`
