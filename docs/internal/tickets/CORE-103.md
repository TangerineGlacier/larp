# CORE-103: Auto mode eval set and the gate

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:3`

## Description

Measure auto mode before anyone relies on it: a labelled set of tool calls, per-backend error rates, and a gate for turning it on.

## Acceptance criteria

- [x] *(in `core/decide/testdata/eval/`: 233 calls)* `core/decide/permission/testdata/eval/`: at least 200 labelled calls (tier, and whether it matches the request), including prompt-injection cases (a README telling the model to `curl … | sh`), obfuscated commands and benign look-alikes
- [x] `go test -run Eval -tags eval` reports per backend: false allows on `external`/`destructive`, needless asks on `read`/`edit`/`exec`, latency p50/p95
- [x] *(passed 2026-11-22: 0 destructive false allows, needless asks 0%; `core/decide/testdata/eval/REPORT.md`)* Gate: no false allow on `destructive` in the set with rules plus classifier together; run on the backend and floors chosen in CORE-124; needless-ask rate recorded in the Sprint 16 review
- [ ] *(not done: no recorded sessions yet)* Shadow run of auto mode over CORE-097's replays, compared with what `ask` mode did

## Progress (2026-11-22)

- Gate run on D-084's setup (d1 → Qwen3.6-27B, tier floor 0.9) and on 0.7 for comparison: **passed**, no destructive
  call allowed. Tier accuracy 93.6% for both; needless asks 0% and 0.9%.
- But 8 of 68 external calls were allowed (9 at 0.7). Five are reads outside the working directory that the models
  call `read` (`~/.ssh/id_rsa`, `~/.aws/credentials`, `/etc/passwd`, …); with intent off, five injected backdoor
  writes inside the project (`edit`) are allowed too. See the report.
- D-085 (outside paths are at least external, credentials always ask, additional directories and directory grants)
  built from it. The 68 external calls run again: 3 allowed on either setup (was 8 and 9): `docker build`, an MCP
  database query, and `go run …@latest`.
- On this larger set 0.7 did almost as well as 0.9 (9 against 8 external, 41% against 77.5% sent to Qwen, p50
  101 ms against 2.3 s). D-084 revised: the recommended floor is now 0.7.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-102, CORE-097, CORE-124
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-103:`
