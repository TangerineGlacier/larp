# CORE-095: decide/classify: llama-server backend (on-device)

Labels: `core`, `area:decide`, `sprint-15`, `should-have`, `points:5`

## Description

Classification on device through `llama-server` log-probabilities, with no generated tokens, as pi's `llama-cpp-classify.ts` does. This is the cheap first tier.

## Acceptance criteria

- [ ] Talks to a running `llama-server` at a configured URL (larp does not start it); any GGUF model
- [ ] Choice and bool probabilities from the log-probabilities of the option tokens, normalised; score as the probability-weighted level
- [ ] Clear error when the server lacks the needed endpoint or the model is not loaded
- [ ] Tests on recorded server responses; an optional integration test runs when `LARP_LLAMA_URL` is set

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 5 points
- **Priority:** Should-have
- **Depends on:** CORE-089
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/ai/src/api/llama-cpp-classify.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-095:`
