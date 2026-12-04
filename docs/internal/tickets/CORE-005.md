# CORE-005: Contracts: Provider, ModelInfo, Request, ProviderEvent, provider registry

Labels: `core`, `area:contracts`, `sprint-0`, `must-have`, `points:3`

## Description

The provider interface the model-selector teammate implements (ARCHITECTURE §3.2): channel-based stream, event protocol, error codes, retry events, model metadata (context window, max output, image/thinking support, pricing), and a `database/sql`-style registry.

## Acceptance criteria

- [ ] `Provider`, `ModelInfo`, `ModelPricing`, `ToolSpec`, `SystemPart`, `ThinkingLevel`, `Request`, `ProviderEvent` (+ 10 variants), `ProviderError`, `ErrorCode` exported with doc comments
- [ ] `Stream` doc comment states the contract: exactly one terminal event, then close; honour ctx; never panic for request/model failures; `Index` semantics
- [ ] `RegisterProvider(name, Factory)` / `OpenProvider(name, model)` / `Providers()`; duplicate registration panics (like `sql.Register`)
- [ ] `docs/contracts.md` "Writing a provider" section with an annotated event sequence for text + 2 tool calls
- [ ] Model-selector teammate approved (link to PR review)

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-004
- **Blocks:** CORE-007, CORE-008, CORE-009
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-005:`
