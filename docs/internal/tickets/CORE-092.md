# CORE-092: decide/classify: tiered classifier, confidence floors and a mock

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:3`

## Description

`Tiered` runs backends in order and escalates a question to the next tier when its answer's confidence is below that tier's floor (PLAN D0). `larptest.MockClassifier` scripts answers for every other ticket's tests.

## Acceptance criteria

- [x] `classify.Tiered{Tiers []contract.Classifier; Floors []float64}`; only the questions below the floor go to the next tier
- [x] A tier that errors is skipped; when every tier fails the error says which and why
- [x] The result records which tier answered each question
- [x] `larptest.MockClassifier`: scripted answers per question name, optional latency and errors, and a record of every request
- [x] Table tests for escalation, partial escalation, failure and cancellation

## Design notes

- **As built:** `classify.Tiered` (`core/decide/classify/tiered.go`): one floor fewer than tiers is fine and the last tier's answers are always kept. When a later tier fails, the best answer so far is kept with its low confidence; `*TiersError` is returned only when a question gets no answer, and names each tier and why. The result's `API` is `"tiered"`, its `Provider` and `Model` are those of the highest tier that answered, and `Sources` has every question. `larptest.MockClassifier` scripts answers with `Choice`, `Score`, `Bool` and `Answer`, and has `WithLatency`, `WithError`, `FailFirst` and `Requests`. See D-073.

## Details

- **Sprint:** 14 (Decision foundation: classifiers, policy, log)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-096, CORE-102
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-092:`
