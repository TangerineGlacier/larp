# CORE-081: bifrostx: errors, retries and caching

Labels: `core`, `area:provider`, `sprint-12`, `must-have`, `points:3`

## Description

Complete the provider contract on top of CORE-080.

## Acceptance criteria

- [x] Overflow errors mapped to `context_overflow` for each supported provider
- [x] Bifrost retries reported as `StreamRetry`; cancellation honoured
- [x] `cacheHint` mapped to Bifrost cache control
- [ ] Conformance tests against recorded streams (provider recorder, CORE-054): needs a real API key; done together with CORE-083

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-080
- **Blocks:** CORE-083
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-081:`
