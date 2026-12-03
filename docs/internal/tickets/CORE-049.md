# CORE-049: Performance pass: large files, huge outputs, event throughput

Labels: `core`, `area:perf`, `sprint-7`, `should-have`, `points:3`

## Description

Go benchmarks + pprof; record results in `docs/perf.md`.

## Acceptance criteria

- [ ] `read` near the end of a 100 MB file < 1 s without loading it whole
- [ ] ≥ 50k events/s through the Bus to 3 subscribers (`BenchmarkBus`)
- [ ] Memory < 200 MB during the 1M-line bash test
- [ ] `docs/perf.md` with numbers and `go test -bench` commands

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-040
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-049:`
