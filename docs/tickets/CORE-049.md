# CORE-049: Performance pass: large files, huge outputs, event throughput

Labels: `core`, `area:perf`, `sprint-7`, `should-have`, `points:3`

## Description

Measure and fix hot spots. Record results in `docs/perf.md`.

## Acceptance criteria

- [ ] read of a 100 MB file with offset near the end streams lines (no full-file string) and completes < 1 s
- [ ] 50k events/s through EventBus to 3 subscribers on CI hardware
- [ ] Memory stays < 200 MB during the 1 M-line bash test
- [ ] `docs/perf.md` with numbers and the scripts to reproduce

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-040
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-049:`
