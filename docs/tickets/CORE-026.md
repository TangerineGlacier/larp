# CORE-026: Abort semantics across the whole loop

Labels: `core`, `area:agent`, `sprint-3`, `must-have`, `points:5`

## Description

Implement the abort table in ARCHITECTURE §5.3: one AbortController per run, external `signal` support, synthetic results for orphaned tool calls, agent reusable afterwards.

## Acceptance criteria

- [ ] `agent.abort()` and `prompt(content, {signal})` both abort
- [ ] Abort while streaming keeps partial text, drops incomplete tool calls, synthesizes `Aborted by user` results for complete ones
- [ ] Abort during tools: running tools get the signal; unstarted ones get `Aborted before execution`; results in source order
- [ ] `assertConsistent(messages)` helper (exported from `./testing`) passes after every abort
- [ ] `agent_end{reason:aborted}` always emitted exactly once; `done` resolves (not rejects)
- [ ] After abort, `prompt()` works and the provider receives a valid context
- [ ] Abort while idle is a no-op

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-023, CORE-025
- **Blocks:** CORE-027, CORE-028, CORE-034, CORE-038
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-026:`
