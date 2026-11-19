# CORE-106: Verify-then-escalate (FinishTurn)

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:5`

## Description

PLAN D1 start: run on the mid tier; after each turn with edits, Bool questions check the work, and any flag above threshold switches the session to the frontier tier (sticky, to keep the prompt cache).

## Acceptance criteria

- [ ] Bool questions over the turn's tool calls and results: "tests or builds failing and ignored?", "files changed that the request did not ask for?", "the model claims success the tool output contradicts?"
- [ ] A flag above its threshold returns `TurnDecision.SwitchModel` to the frontier tier, with `Continue` and an injected note when the run would otherwise end
- [ ] The switch is recorded as `model_change` plus a decision record giving the reason; never switches back by itself
- [ ] Shadow by default; MockProvider/MockClassifier tests for each question and for stickiness

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096, CORE-105
- **Blocks:** CORE-108
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/examples/extensions/jev-router.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-106:`
