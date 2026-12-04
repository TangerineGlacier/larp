# CORE-089: Classifier types in the contract

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:3`

## Description

Port pi's classifier types (`ClassifierQuestion`, `ClassifierAnswer`, `ClassifierContext`, `ClassifierResult`) into `contract`, with pi's JSON, and the `Classifier` interface every backend implements. This is the first entry of contract 2.1.0 (additive).

## Acceptance criteria

- [x] `contract.Question` is a sealed union of `ChoiceQuestion` (criteria: option to description), `ScoreQuestion` (ordered levels) and `BoolQuestion` (`true`/`false` descriptions); `Answer` likewise (`choice`+`probabilities`+`confidence`, `score`+`confidence`, `probability`); JSON matches pi's `ai/src/types.ts` field for field
- [x] `contract.Classifier` interface: `Classify(ctx, ClassifyRequest{State json.RawMessage, Questions map[string]Question}) (ClassifyResult, error)`; `ClassifyResult` carries backend, model, answers, usage and latency, and for each answer the tier that gave it (CORE-092) and whether its probabilities are calibrated (`Calibrated`: false for the chat-model fallback, CORE-091, so policy can apply a stricter floor)
- [x] `Answer.Confidence()` helper gives one number for every answer type (for bool: `max(p, 1-p)`), used by confidence floors
- [x] Codec round-trip tests on fixtures copied from pi's tests; `CONTRACTS_CHANGELOG.md` opens a 2.1.0 section
- [x] `internal/archtest` layers set for the new `decide/...` packages (see the design note)

## Design notes

- Layers (a package may import only lower layers):
  - layer 1: `decide/policy`, and `internal/bashparse` (CORE-100) under `internal`
  - layer 2: `decide/classify`, `decide/decisionlog`
  - layer 3: the hook packages (`decide/permission`, `decide/route`, `decide/context`, `decide/tools`), next to `extension` and `session`, so they import neither. They register through `contract.ExtensionAPI` like any extension and reach the session through `contract` interfaces, so the engine does not import them
  - layer 4: `decide` itself (`decide.Setup`, CORE-096), which imports the hook packages, next to `settings`
- Nothing under `decide/` imports `settings`. `cmd/larp` and `cmd/larp-rpc` resolve the backends (CORE-090) and model tiers (CORE-105) from settings and pass them to `decide.Setup` as plain values.

- **As built:** `Classify(ctx, *ClassifyRequest) (*ClassifyResult, error)` takes and returns pointers, like `Provider.Stream`. The confidence helper is the function `contract.Confidence(a)`, because Go cannot have a field and a method both named `Confidence` on `ChoiceAnswer`. The calibration flag is `Uncalibrated` (on the result, and per question in `Sources` for a tiered result), so the zero value is the common, calibrated case; `ClassifyResult.Calibrated(q)` reads it. `ClassifyRequest.CheckAnswers` checks answers against the questions, for every backend to use. `ContractVersion` stays 2.0.0 until CORE-122.

## Details

- **Sprint:** 14 (Decision foundation: classifiers, policy, log)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-069
- **Blocks:** CORE-090, CORE-091, CORE-092, CORE-093, CORE-094, CORE-095
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/ai/src/types.ts` (lines ~680-750), `pi/packages/ai/src/api/classifier-shared.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-089:`
