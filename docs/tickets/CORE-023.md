# CORE-023: Parallel tool execution with shared/keyed/exclusive scheduling

Labels: `core`, `area:agent`, `sprint-2`, `must-have`, `points:5`

## Description

Replace sequential execution with the scheduler in ARCHITECTURE §5.2: prepare in source order, run concurrently where safe, emit results in source order.

## Acceptance criteria

- [ ] Prepare phase (validate + `beforeToolCall` + resolve concurrency) runs sequentially in source order
- [ ] shared∥shared run concurrently (test with timing-independent latches, not sleeps)
- [ ] keyed calls with the same key serialize; different keys run concurrently
- [ ] exclusive waits for all earlier calls and blocks later ones
- [ ] Tool-result messages appended and emitted in source order regardless of completion order
- [ ] `tool_execution_end` emitted in completion order (documented)
- [ ] One tool throwing does not affect siblings
- [ ] Tool default when `concurrency` omitted: exclusive

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-026, CORE-045
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-023:`
