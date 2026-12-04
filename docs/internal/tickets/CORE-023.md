# CORE-023: Parallel tool scheduler: shared / keyed / exclusive

Labels: `core`, `area:agent`, `sprint-2`, `must-have`, `points:5`

## Description

Replace sequential execution with the scheduler in ARCHITECTURE §5.2: prepare in source order, run goroutines where safe, emit results in source order.

## Acceptance criteria

- [ ] Prepare phase (validate + BeforeToolCall + Concurrency) sequential in source order
- [ ] shared∥shared concurrent (latch-based test, no sleeps)
- [ ] keyed: same key serialized, different keys concurrent
- [ ] exclusive is a barrier
- [ ] Tool-result messages in source order; `ToolExecutionEnd` in completion order (documented)
- [ ] One tool panicking does not affect siblings
- [ ] Default for tools without a declared mode: exclusive
- [ ] `go test -race -count=50` clean on the scheduler package

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-026, CORE-045
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-023:`
