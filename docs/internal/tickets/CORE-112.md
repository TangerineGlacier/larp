# CORE-112: Context eval

Labels: `core`, `area:context`, `sprint-18`, `must-have`, `points:3`

## Description

Measure what D2 buys on long sessions.

## Acceptance criteria

- [x] Long-session tasks (at least 5) run with and without eviction and decision compaction
- [x] Reports context size per turn, cache hit ratio, cost and pass rate; results in the Sprint 18 review

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-110, CORE-111
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-112:`

## As built

- **Harness:** `core/internal/routeeval` (the routing eval's, CORE-108), extended for sessions: a task's `prompts` go one
  after another to one `larp-rpc`, `hidden` acceptance tests are copied in only for the check, and a setup's own
  settings are merged over the shared ones. `TestContextEval` (`core/cmd/larp-rpc`, build tag `eval`) runs it live;
  `TestContextEvalOverRPC` runs a scripted five-prompt session with a compaction, without a model.
- **Tasks:** five, of five prompts each (`testdata/longtasks`), with reference solutions; `TestLongTaskSet` checks each
  fails as given, passes with its solution, hides its hidden tests and names them `TestAccept…`.
- **Setups:** baseline, evict, compact, both, and "evict eager" (lower eviction counts, since the shipped ones rarely
  fire on small repositories), all at a 12K context limit.
- **Report:** `WriteContextReport`: per setup the pass rate, cost, context per call (mean, max, last), prompt and output
  tokens, cache hit ratio, cache writes and misses, compactions and evictions; per task the context at each prompt's
  first call. Tests: `TestContextReport`, `TestMergeSettings`, `TestContextConfigs`.
- **Results:** `core/internal/routeeval/CONTEXT_REPORT.md` (DeepSeek V4.1 Flash, 25 sessions; Claude Haiku 5.5, 4
  sessions), with the per-session data in `testdata/context-run1-*.jsonl`. Neither hook changed the pass rate, the
  context size or the cost; both stay in shadow mode (D-099).
- **Found on the way:** the eval now writes each result as it comes and resumes from `results.jsonl`, and stops once the
  provider account is out of credits (`TestResultsResumeAndCredits`); `kvstore`'s hidden tests deadlocked a natural
  `Batch` and clashed with the agent's test names, and were fixed.
