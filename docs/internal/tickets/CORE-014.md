# CORE-014: Agent loop: multi-turn tool execution, error→tool result, max turns

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:5`

## Description

The loop (ARCHITECTURE §5.1, §5.5) with sequential tool execution.

## Acceptance criteria

- [ ] Per-turn event order matches ARCHITECTURE §3.3 rule 2 (golden test)
- [ ] Unknown tool, invalid args, tool returns error, tool panics, `IsError` result → model sees an `IsError` tool result; run continues
- [ ] Panics recovered; stack in `Details`, not in model content
- [ ] `MaxTurns` reached → last turn's tool calls still get results → `AgentEnd{max_turns}`
- [ ] Provider error → assistant message `StopReason: error`, fatal `ErrorEvent`, `AgentEnd{error}`
- [ ] `max_tokens` with an incomplete tool call → explanatory error result
- [ ] `AgentEnd.FinalMessage` = last assistant message; `Usage` cumulative

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-012, CORE-013
- **Blocks:** CORE-015, CORE-023, CORE-041
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-014:`
