# CORE-097: Shadow replay (PLAN D0 done-when)

Labels: `core`, `area:decide`, `sprint-15`, `must-have`, `points:3`

## Description

Replay recorded sessions through the engine over RPC with every decision hook in shadow mode, and produce a decision log you can plot.

## Acceptance criteria

- [x] `larp replay <session.jsonl> --policy hooks.json` drives the user turns of a recorded session through `larp-rpc` with the recorded assistant replies (as a `MockProvider` script), so no model is called
- [x] Writes the decision records to JSONL; `scripts/plot-decisions.py` (or Go) draws probabilities per hook over turns
- [ ] Run on at least 5 real sessions (Ollama is enough) and documented in the Sprint 15 review

## Design notes

- **As built:** `larp replay` (`core/cmd/larp/replay.go`, D-079) and `scripts/plot-decisions.py`. The replay goes through an in-process `rpc.Serve`, not a spawned `larp-rpc`, so it needs no second binary; the protocol path is the same. Tests (`replay_test.go`) cover a recorded two-prompt session with parallel tool calls, the default and an explicit policy, forcing `on` to shadow, an unchanged session file, the recorded tool results reaching the hooks and the classifier, divergence, and the error cases; the plot script is run on the output. **Open: the third criterion.** Nothing could be run on real sessions (no Ollama and no recorded sessions here), and no decision hook is implemented yet, so a replay of a real session today produces no decisions. Do it when the first hook (CORE-102) lands, and record the result in the Sprint 15 review. Checked again on 2026-11-21 with a llama-server running: there are still no recorded larp sessions (`~/.larp/sessions` holds only empty directories left by test runs) and `decide.builders` is still empty, so the criterion stays open. **Carried over to Sprint 16 (2026-11-21)** and recorded in the Sprint 15 review; it needs CORE-102.

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** CORE-103, CORE-108, CORE-124
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, PLAN.md section 7 item 4

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-097:`
