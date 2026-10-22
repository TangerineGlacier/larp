# CORE-005: Contracts: ModelProvider, ModelInfo, ProviderRequest, ProviderEvent

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:3`

## Description

Define the provider interface the model-selector teammate implements (ARCHITECTURE §3.2), including the stream event protocol, error codes, retry events and model metadata (context window, max output, image/thinking support, pricing).

## Acceptance criteria

- [ ] `ModelProvider`, `ModelInfo`, `ModelPricing`, `ToolSpec`, `SystemPromptPart`, `ThinkingLevel`, `ProviderRequest`, `ProviderEvent`, `ProviderError`, `ModelResolver` exported with TSDoc
- [ ] TSDoc on `stream()` states the contract: never throw, exactly one terminal `done`|`error`, honour `signal`, `index` semantics
- [ ] `docs/contracts.md` has a "Writing a provider" section with an annotated event sequence for text + 2 tool calls
- [ ] Model-selector teammate has reviewed and approved the shape (link to review comment in PR)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-004
- **Blocks:** CORE-007, CORE-008, CORE-009
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-005:`
