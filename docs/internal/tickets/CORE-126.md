# CORE-126: Escalate a run that is stuck

Labels: `core`, `area:routing`, `backlog`, `should-have`, `points:3`

## Description

The routing eval's first run (CORE-108, `core/internal/routeeval/REPORT.md`) found that the mid model fails by running out
of turns: it keeps editing and testing without converging. The escalate hook (CORE-106) never notices, because its three
questions ask about ignored failures, unrequested changes and false claims of success, none of which happen. It answered
"no problem" on 141 of 142 checks, and every mid-model failure in the run was a run that used all 20 turns.

Add a "stuck" trigger to the escalate hook, so a run that is going nowhere moves to the frontier tier while there are turns
left to use it.

## Acceptance criteria

- [ ] Counted signals, no classifier needed: the same check (the same test or build command) failing on N consecutive
      runs of it (default 3), and the run passing a share of its turn budget (default 60% of `--max-turns`, when a limit is
      set) with the last check still failing. Thresholds in `hooks.escalate.thresholds` (`stuck_repeats`,
      `stuck_budget`); each can be turned off
- [ ] Optionally a fourth Bool question, `stuck` ("is the assistant repeating attempts that fail the same way?"), off by
      default until the routing eval shows a backend answers it well
- [ ] A stuck run escalates like a flagged one: `SwitchModel` to the frontier tier, recorded as `model_change` plus a
      decision record whose reason names the signal ("go test failed 3 times in a row")
- [ ] The counted signals work without a decision backend (the hook currently needs one to run at all)
- [ ] Tests for each signal and threshold, and the routing eval rerun with the trigger on: the report shows whether the
      mid model's out-of-turns failures now escalate, and what that costs

## Details

- **Sprint:** backlog (found in Sprint 17's bug bash, CORE-109)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-106, CORE-108
- **Blocks:** none
- **References:** `core/internal/routeeval/REPORT.md` (run 1), `DECISIONS.md` (D-091, D-093)

## Notes

- "The same check" needs a definition that survives small differences: the bash command with arguments normalized, or the
  test names in the failure output. Start with the exact command and measure.
- The hook needs to know the turn budget. `TurnOutcome` has the turn number but not the limit; either add the limit to
  the outcome (a contract addition) or pass it in `decide.Options`.

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-126:`
