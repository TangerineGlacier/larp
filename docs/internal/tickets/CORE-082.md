# CORE-082: Model catalog from pi

Labels: `core`, `area:provider`, `sprint-12`, `must-have`, `points:3`

## Description

Export pi's model catalog to JSON once and embed it.

## Acceptance criteria

- [x] Export script in `scripts/` (Node or Bun) against the pinned pi commit
- [x] `go:embed` catalog; lookup by `provider/id`; pricing used for cost
- [x] Refresh procedure documented

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-061
- **Blocks:** CORE-083, CORE-085
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-082:`
