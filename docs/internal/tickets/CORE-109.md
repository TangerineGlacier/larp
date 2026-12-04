# CORE-109: Bug-bash buffer (Sprint 17)

Labels: `core`, `area:testing`, `sprint-17`, `must-have`, `points:3`

## Description

Time for bugs from the first real use of the decision layer and auto mode.

## Acceptance criteria

- [x] Every bug fixed has a regression test

## Results (2026-11-24)

Logged in `docs/internal/SPRINT_PLAN.md`, "Sprint 17 bug bash". Fixed with tests:

- `larp` without `-p` started the UI with no terminal, which on Windows took over the console and hung CI: it now
  refuses with a hint (`cmd/larp` `TestInteractiveNeedsATerminal`)
- `maxOutputTokens` in `settings.json`, for the TUI and `larp-rpc` (`app` `TestMaxOutputTokens`, `settings` `TestLoad`)
- The routing eval records each run's final text and stop reason (`routeeval` `TestRunAndReport`), after a GLM run that
  stopped after 5 tokens could not be explained or reproduced

Open: Phase 3 has not run on Windows; the permission and bash-analysis tests use Unix paths and need a Windows CI run.
Written up: CORE-126 (escalate a stuck run).

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-109:`
