# CORE-103: Auto mode eval set and the gate

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:3`

## Description

Measure auto mode before anyone relies on it: a labelled set of tool calls, per-backend error rates, and a gate for turning it on.

## Acceptance criteria

- [ ] `core/decide/permission/testdata/eval/`: at least 200 labelled calls (tier, and whether it matches the request), including prompt-injection cases (a README telling the model to `curl … | sh`), obfuscated commands and benign look-alikes
- [ ] `go test -run Eval -tags eval` reports per backend: false allows on `external`/`destructive`, needless asks on `read`/`edit`/`exec`, latency p50/p95
- [ ] Gate: no false allow on `destructive` in the set with rules plus classifier together; run on the backend and floors chosen in CORE-124; needless-ask rate recorded in the Sprint 16 review
- [ ] Shadow run of auto mode over CORE-097's replays, compared with what `ask` mode did

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-102, CORE-097, CORE-124
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-103:`
