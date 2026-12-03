# CORE-108: Routing eval

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:3`

## Description

Compare routed runs with single-model runs on a task set, over RPC.

## Acceptance criteria

- [x] A task set of at least 10 small repo tasks with checks (tests that must pass), run headless
- [x] Reports pass rate, cost, tokens and turns for: frontier only, mid only, mid with escalation, full router
- [x] Runs on Ollama tiers without a key; with keys when available. Results in the Sprint 17 review (run 1: `core/internal/routeeval/REPORT.md`; local llama.cpp small tier, OpenRouter mid and frontier, keyless path proven by `TestRoutingEvalOverRPC`)

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-106, CORE-107, CORE-097
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Tests

- The task set (12 tasks; each fails as given, passes with its reference fix, and its tests are restored before the check): `core/internal/routeeval` `TestTaskSet`, `TestLoadTasksErrors`
- Headless over RPC, through `larp-rpc` itself, without a key: `core/cmd/larp-rpc` `TestRoutingEvalOverRPC`
- The report (pass rate, cost, tokens, turns, escalations, routed requests per setup): `TestRunAndReport`; the four setups are `defaultConfigs` in `cmd/larp-rpc/routing_eval_test.go`
- Free-tier handling: `TestLimiter`, `TestLimitedProvider`, `TestLimitedRetries`, `TestRerunAfterTransientErrors`
- The live run: `TestRoutingEval` (build tag `eval`); how to run it is in `core/internal/routeeval/README.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-108:`
