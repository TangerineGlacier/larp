# CORE-014: Agent loop: multi-turn tool execution, error→tool result, max turns

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:5`

## Description

The core loop (ARCHITECTURE §5.1, §5.5) with sequential tool execution: send context, stream, run tool calls, append results, repeat until no tool calls or `maxTurns`.

## Acceptance criteria

- [ ] Event order per turn matches ARCHITECTURE §3.3 rule 2 (golden test)
- [ ] Unknown tool, invalid args, tool throws, tool returns `isError` → model sees an `isError` tool result; run continues
- [ ] Thrown tool errors: message to model, stack in `details.stack`
- [ ] `maxTurns` reached → pending tool calls of last turn still get results, then `agent_end{reason:max_turns}`
- [ ] Provider `error` → assistant message with `stopReason: error` appended, `error` event (fatal), `agent_end{reason:error}`
- [ ] `max_tokens` with an incomplete tool call → error result explaining truncation
- [ ] `agent_end.finalMessage` is the last assistant message; `usage` is cumulative

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-012, CORE-013
- **Blocks:** CORE-015, CORE-023, CORE-041
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-014:`
