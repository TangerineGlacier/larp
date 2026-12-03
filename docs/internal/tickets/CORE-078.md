# CORE-078: Bifrost spike (PLAN M0)

Labels: `core`, `area:provider`, `sprint-12`, `must-have`, `points:3`

## Description

Throwaway program: stream one Anthropic request through Bifrost with thinking and a tool call, replay the signed thinking block on turn two, and cancel mid-stream.

## Acceptance criteria

- [x] All four behaviours work against a fake of Anthropic's Messages API (`spikes/bifrost-m0`)
- [ ] Same run against the real API (`ANTHROPIC_API_KEY=… go run .` in `spikes/bifrost-m0`)
- [x] Binary size and build time measured; Bifrost version pinned
- [x] Findings in `DECISIONS.md` (D-061)

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-079, CORE-080
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-078:`
