# CORE-092: Tool-call approvals: gate, dialog and modes

Labels: `core`, `area:approval`, `sprint-14`, `must-have`, `points:5`

## Description

Ask before a tool call changes something, with a per-session mode (D-073).

## Acceptance criteria

- [x] `core/approval`: a `BeforeToolCall` extension; `Classify` rates calls read-only, change, large (≥ 200 lines) or destructive (rm, git reset --hard, force push, `>` redirects, overwriting a file, …)
- [x] Modes `ask` (every change), `risky` (destructive or large only) and `off`; changeable during a run (⇧tab, `/approvals`), `--approve`, `approvalMode` in settings, `/approvals save`
- [x] The dialog shows the call, the reason and a preview (edit as `-`/`+` lines); y allows, a allows the tool for the session, n denies and the model is told to wait
- [x] An abort while a question is open blocks the call quietly; print mode, `larp-rpc` and `RunTask` never ask

## Status (2026-11-21)

Done (2026-11-21). `approval` (97.9%), `tui/approve.go`; tests `TestClassify`, `TestGateCheck`, `TestPrompter`, `TestGateInAgent`, `TestTUIApprovals`, `TestTUIApprovalAlwaysAndModeSwitch`, `TestTUIApprovalCommands`.

## Details

- **Sprint:** 14 (TUI on app.Runtime: models, keys and approvals)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-100, CORE-101
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-092:`
