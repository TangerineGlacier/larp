# CORE-096: Prompt editor: multi-line, history, follow-up

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:5`

## Description

Replace the one-line input with `bubbles/textarea` (PLAN M7: prompt editor).

## Acceptance criteria

- [ ] shift+enter (and alt+enter) inserts a newline; the editor grows to a limit, then scrolls; pasted text keeps its lines
- [ ] up/down at the first/last line walk through the prompts of this session
- [ ] While the agent works, enter steers and alt+enter queues a follow-up; the queue (`QueueUpdate`) is shown above the editor
- [ ] Slash commands complete with tab from a popup listing `/help`'s commands and `/skill:<name>`

## Details

- **Sprint:** 15 (TUI as a daily driver)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-099
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-096:`
