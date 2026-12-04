# CORE-091: decide/classify: chat-model fallback backend

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:3`

## Description

A classifier that asks any registered chat model (through `contract.OpenProvider`) to answer the questions as JSON. It works with no decision-model server (Ollama, Anthropic), and it is the last tier when a decision model's confidence is low.

## Acceptance criteria

- [x] One request per `Classify` call answers every question; the prompt states each question's criteria and the exact JSON to return
- [x] Answers are validated against the questions; a malformed reply is retried once, then returned as an error
- [x] Probabilities for choice and bool come from the model's stated values, marked `calibrated: false` in the result so policy can apply a stricter floor
- [x] Usage and cost are reported like any provider call
- [x] Tests on `MockProvider` scripts, including malformed replies

## Design notes

- **As built:** `classify.Chat` (`core/decide/classify/chat.go`) takes any `contract.Provider`; `classify.OpenChat(provider, model)` opens one from the registry. The flag is `Uncalibrated: true` on the result, as decided in CORE-089, not `calibrated: false`. A reply may carry prose or a code fence around the JSON object; a missing probabilities map is filled from the confidence. The retry shows the model its own reply and what was wrong with it, and both requests' usage is summed. See D-073.

## Details

- **Sprint:** 14 (Decision foundation: classifiers, policy, log)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-124
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/ai/src/api/openai-decisions.ts` (prompt shape)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-091:`
