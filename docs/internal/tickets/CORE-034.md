# CORE-034: headless.RunTask

Labels: `core`, `area:headless`, `sprint-4`, `must-have`, `points:3`

## Description

The benchmark API (ARCHITECTURE §3.10): no UI, collects events, returns metrics.

## Acceptance criteria

- [ ] Returns `TaskResult{FinalMessage, Events, Usage, Duration, ToolCallCount, EndReason, Messages}`; no error return
- [ ] `Tools: nil` = all built-ins; `headless.ReadOnlyTools()`
- [ ] `Timeout` → cancel + `EndReason: timeout`
- [ ] `OnEvent` live callback
- [ ] Two concurrent `RunTask` calls in different temp dirs do not interfere (`-race`)
- [ ] Example in `docs/contracts.md` + `ExampleRunTask` test

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-026, CORE-031
- **Blocks:** CORE-035
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-034:`
