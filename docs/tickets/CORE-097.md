# CORE-097: Shadow replay (PLAN D0 done-when)

Labels: `core`, `area:decide`, `sprint-15`, `must-have`, `points:3`

## Description

Replay recorded sessions through the engine over RPC with every decision hook in shadow mode, and produce a decision log you can plot.

## Acceptance criteria

- [ ] `larp replay <session.jsonl> --policy hooks.json` drives the user turns of a recorded session through `larp-rpc` with the recorded assistant replies (as a `MockProvider` script), so no model is called
- [ ] Writes the decision records to JSONL; `scripts/plot-decisions.py` (or Go) draws probabilities per hook over turns
- [ ] Run on at least 5 real sessions (Ollama is enough) and documented in the Sprint 15 review

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** CORE-103, CORE-108, CORE-124
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, PLAN.md section 7 item 4

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-097:`
