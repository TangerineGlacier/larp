# CORE-004: Contracts: JSON types, messages, content blocks, Usage, CacheHint

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:3`

## Description

Define the provider-neutral message format in `src/contracts/json.ts` and `messages.ts` exactly as in ARCHITECTURE §3.1, with TSDoc on every field. This is the lingua franca for all six workstreams.

## Acceptance criteria

- [ ] `JsonValue`, `JsonObject`, `CacheHint`, `TextBlock`, `ImageBlock`, `ThinkingBlock`, `ToolCallBlock`, `UserMessage`, `AssistantMessage`, `ToolResultMessage`, `Message`, `StopReason`, `Usage`, `Cost` exported
- [ ] Every block and message accepts optional `cacheHint`; TSDoc states core never interprets it
- [ ] Type test: each message type is assignable to `JsonValue` (compile-time JSON-safety check)
- [ ] Fixture `test/fixtures/messages/*.json` covers every block type and round-trips through `JSON.parse(JSON.stringify())` unchanged
- [ ] `src/contracts/**` imports nothing outside `src/contracts/` (enforced by CORE-002 rule)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-005, CORE-006, CORE-007, CORE-009
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-004:`
