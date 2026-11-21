# CORE-097: Sessions: /resume, /new, /fork, names

Labels: `core`, `area:tui`, `sprint-15`, `must-have`, `points:5`

## Description

PLAN M7's session picker, and resume without restarting larp.

## Acceptance criteria

- [x] `app.Runtime` can switch to another session (new, open, fork at an entry) and rebuild the agent; the TUI resubscribes with `SeqStart` so `seq` keeps increasing
- [x] `/resume` lists this directory's sessions (name, first prompt, age, model) with a filter; `/new` starts a fresh one; `/fork` picks a user message to branch from
- [x] `/name <text>` names the session (`session_info`), shown in the header and the picker

## Status (2026-11-21)

Done (2026-11-21). `app.Runtime` gained `Sessions`, `NewSession`, `ResumeSession`, `ForkPoints`, `Fork`,
`SessionName` and `SetSessionName`. A switch builds a new agent from the first session's options: same approval gate
and mode, a new file tracker, and `SeqStart` from the old agent so `seq` keeps increasing. A new session keeps the
current model. A resumed one uses its own model, and falls back to the current one with a notice when that model
cannot be opened.

The TUI re-reads `rt.Agent()` and resubscribes under a new generation, so the old subscription's last messages are
dropped (`subMsg`). Commands:
- `/resume [id]`: a filterable list showing name or first prompt, age, message count, fork marker and short ID. The
  summary has no model, so the picker shows none.
- `/new`.
- `/fork`: the user messages, latest first. The new session holds what came before, and the message comes back in
  the editor, as in pi.
- `/name <text>`: shown in the header and the picker.

All of these are refused while the agent works. Tests: `app` `TestSessionSwitching`,
`TestResumeSessionWithUnknownModel`, `TestSessionCommandsRefusedWhileRunning`; TUI
`TestSessionsNewResumeForkName`, `TestSessionsRefusedWhileRunning`.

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
