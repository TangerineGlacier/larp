# CORE-013: Stream assembler: ProviderEvents → AssistantMessage + delta events + usage/cost

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:5`

## Description

Consume the provider channel with `select` on ctx, build the assistant message, and emit `MessageStart`, `TextDelta`, `ThinkingDelta`, `ToolCallStart`, `ToolCallArgsDelta`, `ToolCallEnd`, `MessageEnd`, `ProviderRetry`, `UsageReport`. Compute cost from pricing when the provider omits it.

## Acceptance criteria

- [ ] Interleaved indices handled; blocks ordered by index
- [ ] Tool args parsed at `BlockEnd`; invalid JSON → `Args: {}` + `ArgsError`
- [ ] Defensive: channel closed without a terminal event, events after terminal, unknown index → `StopReason: error` + `ErrorEvent`, never a panic
- [ ] Usage events merge (last value per field wins); cost per field = tokens × price / 1e6
- [ ] Cancel mid-stream: stop selecting, drain the channel in a goroutine, keep partial text, drop incomplete tool calls, `StopReason: aborted`; goleak clean
- [ ] Golden sequences: text only, thinking + text, text + 2 tool calls, retry then success

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-008, CORE-010
- **Blocks:** CORE-014
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-013:`
