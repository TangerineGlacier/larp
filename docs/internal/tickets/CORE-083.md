# CORE-083: Real-model smoke tests

Labels: `core`, `area:testing`, `sprint-12`, `should-have`, `points:2`

## Description

Opt-in tests against real APIs.

## Acceptance criteria

- [ ] Run only when API keys are set; never in default CI
- [ ] Cover text, thinking and parallel tool calls; recordings replayable in CI

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 2 points
- **Priority:** Should-have
- **Depends on:** CORE-081, CORE-082
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-083:`
