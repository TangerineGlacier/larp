# CORE-096: Prompt editor: multi-line, history, follow-up

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:5`

## Description

Replace the one-line input with `bubbles/textarea` (PLAN M7: prompt editor).

## Acceptance criteria

- [x] shift+enter (and alt+enter) inserts a newline; the editor grows to a limit, then scrolls; pasted text keeps its lines
- [x] up/down at the first/last line walk through the prompts of this session
- [x] While the agent works, enter steers and alt+enter queues a follow-up; the queue (`QueueUpdate`) is shown above the editor
- [x] Slash commands complete with tab from a popup listing `/help`'s commands and `/skill:<name>`

## Status (2026-11-21)

Done (2026-11-21). `tui/editor.go`: a `bubbles/v2` textarea that grows to 8 rows, then scrolls. Behaviour:
- A new line is shift+enter. ctrl+j works where the terminal cannot tell shift+enter from enter, and alt+enter
  works when idle. Pasted text keeps its lines, because pastes go to the textarea.
- ↑ on the first line and ↓ on the last walk this session's prompts, and come back to the draft.
- alt+enter while the agent works calls `FollowUp`. The queue is shown above the editor from `QueueUpdate`.
- Typing `/` opens a menu of the commands and `/skill:<name>`. tab or enter accepts the selection. A command with
  only optional arguments runs at once; one with a required argument waits for it.

Tests: `TestEditorMultilineAndHistory`, `TestEditorCompletion`, `TestEditorFollowUp`.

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
