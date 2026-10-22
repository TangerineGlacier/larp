# CORE-013: Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:5`

## Description

Consume a provider stream and build the assistant message incrementally, emitting `message_start`, `text_delta`, `thinking_delta`, `tool_call_start`, `tool_call_args_delta`, `tool_call_end`, `message_end`, `provider_retry` and `usage`. Compute cost from `ModelInfo.pricing` when the provider omits it.

## Acceptance criteria

- [ ] Interleaved block indices handled; blocks ordered by index in the final message
- [ ] Tool-call args parsed at `block_end`; invalid JSON → `args: {}` + `argsError`
- [ ] Defensive: provider throws, ends without terminal event, sends unknown index, or sends deltas after `done` → message ends with `stopReason: error` and an `error` event; never an unhandled rejection
- [ ] `usage` events merge (last value per field wins); cost computed per field from pricing per million tokens
- [ ] Abort mid-stream: iterator `return()` called, partial text kept, incomplete tool calls dropped, `stopReason: aborted`
- [ ] Golden test of the exact event sequence for: text only, thinking + text, text + 2 tool calls, retry then success

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-008, CORE-010
- **Blocks:** CORE-014
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-013:`
