# CORE-004: Contracts: messages, sealed content blocks, Usage, CacheHint, JSON codecs

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:5`

## Description

The provider-neutral message format (ARCHITECTURE §3.1) as sealed interfaces with `"type"`-discriminated JSON, plus `Blocks`/`Messages` slice types that decode themselves. This is the lingua franca for all six workstreams.

## Acceptance criteria

- [ ] Types: `CacheHint`, `Block` (+ `TextBlock`, `ImageBlock`, `ThinkingBlock`, `ToolCallBlock`), `Blocks`, `Message` (+ `UserMessage`, `AssistantMessage`, `ToolResultMessage`), `Messages`, `Role`, `Origin`, `StopReason`, `Usage`, `Cost`
- [ ] Marker methods are unexported so no outside package can add variants
- [ ] `MarshalJSON`/`UnmarshalJSON` round-trip every variant; unknown `type` → descriptive error
- [ ] Golden fixtures `contract/testdata/messages/*.json` cover every block type and round-trip byte-for-byte (after canonical formatting)
- [ ] Every block and message has an optional `Cache *CacheHint`; doc comment states core never interprets it
- [ ] Go fuzz test `FuzzMessageRoundTrip` never panics

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-005, CORE-006, CORE-007, CORE-009
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-004:`
