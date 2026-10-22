# CORE-008: MockProvider: scripted responses, tool calls, errors, delays, abort

Labels: `core`, `area:testing`, `sprint-0`, `must-have`, `points:5`

## Description

A `ModelProvider` that replays scripted turns. Used by every engine test and by teammates building UIs without API keys. Builders keep scripts short: `mock.turn().text("hi").toolCall("read", {path})`.

## Acceptance criteria

- [ ] `new MockProvider({ info?, script })` where script is an array of turns or a function `(request, callIndex) => turn`
- [ ] Text is chunked into configurable delta sizes; tool-call args streamed as JSON fragments; thinking blocks with signature supported
- [ ] Can emit `usage`, `retry`, `error` (any code), `max_tokens` stop, malformed args JSON, and a provider that throws (to test core's defensiveness)
- [ ] `delayMs` per event and `pauseAt(eventType, n)` returning a promise resolved when reached (for abort tests)
- [ ] Honours `signal`: stops emitting promptly and ends without `done`
- [ ] `mock.requests` records every `ProviderRequest` received (deep-cloned) so tests can assert on cache hints and context
- [ ] Scripts load from JSON (`MockProvider.fromFile`) for the `larp-rpc --mock` mode
- [ ] 100% line coverage on MockProvider itself

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-005
- **Blocks:** CORE-009, CORE-013, CORE-054
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-008:`
