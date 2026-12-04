# CORE-111: Decision-model compactor

Labels: `core`, `area:context`, `sprint-18`, `must-have`, `points:5`

## Description

A compactor that fills CORE-070's per-message plan from classifier answers: keep verbatim, summarize or drop each message (D-060).

## Acceptance criteria

- [x] One Choice per message (or per tool group) over `keep`, `summarize`, `drop`, batched; the summary text from the Summary compactor for the summarized runs
- [x] The engine's plan repair (CORE-070) applies; an invalid plan or classifier failure falls back to the digest
- [x] `BeforeCompact` hook form, so it runs before the default compactor and can be switched by policy
- [x] Shadow mode computes the plan and logs it next to what the default compactor did

## Design notes (as built)

- **As built (D-097):** `compaction.Decision` (`compaction/decision.go`), the `compact` hook (`decide/compact.go`),
  `CompactionPrep.Compactor` for the "BeforeCompact form", `Summary.SummarizeRun` for the summaries, and `detail` on
  decision records. Tests: `TestDecisionPlanFollowsTheAnswers`, `TestDecisionKeepsPinnedWithoutAsking`,
  `TestDecisionChunksAndCaps`, `TestDecisionFallsBack`, `TestDecisionSummarizer`, `TestDecisionEdges`,
  `TestCompactHookOn`, `TestCompactHookShadow`, `TestCompactHookClassifierDown`, `TestCompactHookThresholds`,
  `TestBeforeCompactCanReplaceTheCompactor`. `docs/context.md` has the setup.
- "Falls back to the digest": it falls back to the agent's own compactor, which is the digest unless
  `--compactor summary` is set; an unusable plan is replaced by the digest by the engine as before.
- Not measured: whether the plan beats the digest (CORE-112).

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** CORE-112
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-111:`
