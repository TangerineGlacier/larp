# CORE-061: ModelInfo aligned with pi's Model

Labels: `core`, `area:provider`, `sprint-8`, `must-have`, `points:2`

## Description

Rename and extend `ModelInfo` to pi's `Model` fields so pi's catalog can be embedded (CORE-082).

## Acceptance criteria

- [x] Fields `id, name, api, provider, contextWindow, maxTokens, reasoning, input, cost{input, output, cacheRead, cacheWrite}` (per million tokens)
- [x] Compaction budget and cost computation use the new fields
- [x] Provider registry unchanged

## Status (2026-11-12, uncommitted)

Done. `ModelInfo` encodes as pi's `Model` (`name`, `api`, `provider`, `input` as `["text"]` or `["text","image"]`, `cost`, `reasoning`,
`contextWindow`, `maxTokens`) and reads pi's models, ignoring what the contract does not model (`baseUrl`, `headers`, `compat`, `thinkingLevelMap`,
cost tiers). Go names are unchanged except the new `API`. A nil `Pricing` is written as zeros and read back as nil. Compaction budgets and cost
computation needed no change. `AssistantMessage.API` is now set from `ModelInfo.API` (also on failed and panicked messages). The mock model
reports `api: "mock"`; the event fixtures, `events.md` and `rpc.md` were migrated. `Registry` is unchanged.


- **Sprint:** 8 (Unblock and pi message shapes)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-058
- **Blocks:** CORE-071, CORE-080, CORE-082
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-061:`
