# CORE-124: Decision backend bake-off

Labels: `core`, `area:decide`, `sprint-16`, `must-have`, `points:3`

## Description

Choose the decision backends and models for each hook by measuring them, not by guessing (PLAN §9: "Which decision models for the first bake-off"). Run every available backend over the same labelled questions and compare accuracy, calibration, latency and cost. The result sets the default tiers and floors in the shipped `hooks.json`.

## Acceptance criteria

- [x] *(partly: no hosted decision model yet; System One through d1 on llama-server, GGUF models on `llama-server`, the chat fallback through `type: chat`. The hosted candidate waits on CORE-125 and a key)* Candidates, at least one of each that is available: a System One model through CORE-090 (TypeSafe, or OpenRouter's `/api/v1/systemone`, if a key is available), a GGUF model on `llama-server` (CORE-095, if done), and a chat model through the fallback (CORE-091; Ollama is enough). The PR lists the shortlist and why each model was picked (PLAN §9 points to `decision-native-harness.md`)
- [ ] *(not met: 68 hand-written, hand-labelled permission calls, not CORE-097 replays, since no recorded sessions exist yet; rerun on replays when they do)* Question set: decision questions taken from CORE-097's shadow replays and labelled by hand, at least 50 per hook family that exists by then (permission tier and intent from CORE-102; others as they land), in `core/decide/testdata/bakeoff/`
- [x] `go test -run BakeOff -tags eval` reports per backend and per hook family: accuracy against the labels, calibration (a reliability table and expected calibration error), the share of answers below each candidate floor, latency p50/p95, and cost per 1,000 decisions
- [x] Tiered combinations measured too (for example `llama-server` first, then the chat model on low confidence), with the share of questions escalated and the combined accuracy and cost
- [x] *(as an example, not built-in defaults: backends are the user's, D-084)* The chosen tiers and floors become the defaults in the shipped `hooks.json`; the choice and the numbers behind it go in `DECISIONS.md` (new D-0xx) and the Sprint 16 review, and PLAN §9's question is closed
- [x] Reproducible: the report records model IDs and versions and the question set's commit, and one command reruns it when a candidate is added

## Progress (2026-11-21)

- Run 1: tier and intent together on every call. No candidate chosen: the safe ones sent 71–100% of calls to a 27B
  model. It led to D-083 (floors per question, intent asked only when it can matter, off by default).
- Run 2, after D-083: nine candidates (`core/decide/testdata/bakeoff/REPORT.md`). `qwen-chat` alone was stopped at 40
  of 68 calls, at about 84 s a call; the other eight are complete.
- Chosen (D-084): d1 first at a tier floor of 0.9 (revised to 0.7 on 2026-11-22 after the CORE-103 gate), then a stronger backend, with intent off. It got 96.1% tier
  accuracy, let no external or destructive call through, and sent 71% of calls to the second tier. It ships as
  `core/examples/autoperm/` (`settings.json`, `hooks.json`), and `TestExampleLoads` checks that it loads and says
  that. `docs/permissions.md` has the numbers. PLAN §9 is closed.
- Left: the question set from CORE-097 replays (none exist yet).
- Hosted candidate measured 2026-11-22 (CORE-125, bake-off run 3): d1 → Gemini at 0.7 matches d1 → local Qwen at 0.7
  (90.0% tier accuracy) at a p95 of 627 ms and about $0.009 per 1,000 decisions.

## Design notes

- Routing, context and tool-selection hooks land after Sprint 16. Their eval tickets (CORE-108, CORE-112, CORE-121) reuse this harness with their own questions instead of building a new one.
- Without a System One key the bake-off still runs on `llama-server` and Ollama; the report names the missing candidate, and the run is repeated when a key arrives.
- Chat-model answers are uncalibrated (CORE-091), so compare them with the stricter floor policy applies to them, not the raw numbers.
- CORE-103's gate then runs on the backend chosen here. Keep CORE-103's permission eval set separate from this question set, so the gate is not measured on the data used to choose.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-090, CORE-091, CORE-097, CORE-102
- **Blocks:** CORE-103
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0, §9), `DECISIONS.md` (D-060 to D-071), `pi/` at `ab74d4624`, `pi/packages/ai/src/api/system-one-shared.ts`, `pi/packages/ai/src/providers/typesafe.ts`, `pi/packages/ai/src/providers/openrouter.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-124:`
