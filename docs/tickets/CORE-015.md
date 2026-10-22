# CORE-015: Agent public API: prompt/continue, state snapshot, transformContext option

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:3`

## Description

The `Agent` class surface used by every consumer: `prompt()`, `continue()`, `abort()` (basic), `subscribe()`, `events()`, `state`, `setProvider()`, `dispose()`, and the single-function `transformContext` option so caching can start early.

## Acceptance criteria

- [ ] `prompt(content)` returns `AgentRun { runId, events, done: Promise<RunResult> }`; `done` never rejects for agent-level failures
- [ ] `prompt()` while running throws `AgentBusyError`
- [ ] `state` returns a deep-frozen snapshot: messages, isRunning, pendingToolCallIds, cumulative usage, model info
- [ ] `transformContext(request, info, signal)` called before each provider call; receives a clone; output sent to provider; agent state unchanged (verified via `mock.requests`)
- [ ] `cacheHint` on messages/blocks/system parts/tool specs reaches the provider untouched (test)
- [ ] `setProvider()` between runs changes the model; emits nothing until the next run's `agent_start`
- [ ] Every public member has TSDoc

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-016, CORE-045
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-015:`
