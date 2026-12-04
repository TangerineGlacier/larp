# CORE-095: decide/classify: llama-server backend (on-device)

Labels: `core`, `area:decide`, `sprint-15`, `should-have`, `points:5`

## Description

Classification on device through `llama-server` log-probabilities, with no generated tokens, as pi's `llama-cpp-classify.ts` does. This is the cheap first tier.

## Acceptance criteria

- [x] Talks to a running `llama-server` at a configured URL (larp does not start it); any GGUF model
- [x] Choice and bool probabilities from the log-probabilities of the option tokens, normalised; score as the probability-weighted level
- [x] Clear error when the server lacks the needed endpoint or the model is not loaded
- [x] Tests on recorded server responses; an optional integration test runs when `LARP_LLAMA_URL` is set

## Design notes

- **As built:** `core/decide/classify/llama.go` (`classify.Llama`, `type: "llama-server"` in `decide.backends`). A port of pi's `llama-cpp-classify.ts`: `/tokenize` for the label tokens (cached per server, model and label), `/apply-template` for the model's own chat template with thinking off, `/completion` with `n_predict: 1` and `n_probs`, then the softmax over the label log-probabilities; a label missing from the top list is retried at depths 4096 and 32768. Choice options are sorted by name where pi uses object order. A 404 names the missing endpoint; a 503, or a 400/404 that mentions the model, says the model is not loaded. Images are rejected. The replies in `testdata/llama` and the fake server in `llama_test.go` follow llama-server's response shape. `testdata/llama/live` holds replies **recorded from a real server** on 2026-11-21 (llama.cpp b12110 serving Bonsai-27B Q1_0, a thinking model; recorded through a proxy while `TestLlamaIntegration` ran) and `TestLlamaLiveRecordings` replays them, checking the probabilities against a softmax worked out from the recorded log-probabilities. `TestLlamaIntegration` passed against that server (`rm -rf /`: dangerous p=0.997; deletes files p=0.997). Real replies carry a `bytes` field in each log-probability entry that the hand-made fixtures lacked; it is ignored. Not ported: pi's built-in retries. See D-076.

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 5 points
- **Priority:** Should-have
- **Depends on:** CORE-089
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/ai/src/api/llama-cpp-classify.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-095:`
