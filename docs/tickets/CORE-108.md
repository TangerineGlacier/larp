# CORE-108: Routing eval

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:3`

## Description

Compare routed runs with single-model runs on a task set, over RPC.

## Acceptance criteria

- [ ] A task set of at least 10 small repo tasks with checks (tests that must pass), run headless
- [ ] Reports pass rate, cost, tokens and turns for: frontier only, mid only, mid with escalation, full router
- [ ] Runs on Ollama tiers without a key; with keys when available. Results in the Sprint 17 review

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-106, CORE-107, CORE-097
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-108:`
