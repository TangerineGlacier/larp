# CORE-089: core/app composition root; the TUI in its own package

Labels: `core`, `area:app`, `sprint-14`, `must-have`, `points:5`

## Description

Move the agent setup out of `cmd/larp/main.go` into `core/app` (no UI), and the TUI out of `package main` into `cmd/larp/internal/tui`, which uses only `app.Runtime` (D-074).

## Acceptance criteria

- [x] `app.Open(ctx, app.Config)` builds settings, credentials, session (new, `-c`, `-r`, `--no-session`), tools, prompt cache, compaction, skills and the model
- [x] `cmd/larp` keeps only flags, print and JSON modes, and `tui.Run`; print mode behaves as before
- [x] The TUI imports `app`, `approval`, `teabridge` and `contract` only; archtest ranks `app` 5 and `cmd/larp/internal` 6
- [x] An interactive runtime without a usable model starts with a hint instead of exiting; a session saved without a model picks one when resumed

## Status (2026-11-21)

Done (2026-11-21). `core/app` (`app.go`, `models.go`), `cmd/larp/internal/tui`; tests `app/app_test.go` (`TestOpenWithMock`, `TestOpenErrors`, `TestNoModelThenLoginAndSwitch`, `TestEnvKeyAndResumeAfterNoModel`) and the moved TUI tests. Coverage: app 83.9%, tui 86.8%, cmd/larp 83.7%. `larp-rpc` shares only the credentials so far (its per-session agents come from `rpc.Options`): CORE-100.

## Details

- **Sprint:** 14 (TUI on app.Runtime: models, keys and approvals)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-084, CORE-085
- **Blocks:** CORE-090, CORE-091, CORE-092
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-089:`
